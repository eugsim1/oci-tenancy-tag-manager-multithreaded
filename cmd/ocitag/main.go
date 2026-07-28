package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"example.com/oci-tenancy-tag-manager/internal/files"
	"example.com/oci-tenancy-tag-manager/internal/model"
	ocisdk "example.com/oci-tenancy-tag-manager/internal/oci"
	"example.com/oci-tenancy-tag-manager/internal/service"
)

const version = "0.2.0"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stdout)
		return nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		printUsage(stdout)
		return nil
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "namespaces":
		return runNamespaces(ctx, args[1:], stdout, stderr)
	case "discover":
		return runDiscover(ctx, args[1:], stdout, stderr)
	case "plan":
		return runChange(ctx, args[1:], stdout, stderr, false)
	case "apply":
		return runChange(ctx, args[1:], stdout, stderr, true)
	case "remove":
		return runRemove(ctx, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q; run ocitag help", args[0])
	}
}

func runValidate(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "config/tagging.yaml", "configuration YAML")
	var groupPatterns stringList
	flags.Var(&groupPatterns, "groups", "group YAML glob; repeatable")
	if err := flags.Parse(args); err != nil {
		return err
	}
	config, err := files.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if len(groupPatterns) > 0 {
		groups, err := files.LoadGroups(groupPatterns, config)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "configuration valid; %d group file(s) valid\n", len(groups))
		return nil
	}
	fmt.Fprintln(stdout, "configuration valid")
	return nil
}

func runNamespaces(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("namespaces", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "config/tagging.yaml", "configuration YAML")
	execute := flags.Bool("execute", false, "create or update resources; otherwise plan only")
	confirmation := flags.String("confirm-tenancy", "", "exact tenancy OCID required with --execute")
	if err := flags.Parse(args); err != nil {
		return err
	}
	config, runtime, err := loadRuntime(ctx, *configPath)
	if err != nil {
		return err
	}
	if *execute {
		if err := confirmTenancy(runtime.TenancyOCID(), *confirmation); err != nil {
			return err
		}
	}
	actions, err := service.EnsureNamespacesWithParallelism(
		ctx,
		runtime,
		runtime.TenancyOCID(),
		config.Namespaces,
		*execute,
		config.Safety.Parallelism,
	)
	for _, action := range actions {
		fmt.Fprintf(stdout, "%-14s %s\n", action.Action, action.Resource)
	}
	return err
}

func runDiscover(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("discover", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "config/tagging.yaml", "configuration YAML")
	outputPath := flags.String("out", "inventory/instances.yaml", "inventory YAML output")
	groupsDirectory := flags.String("groups-dir", "", "optional directory for per-region review templates")
	if err := flags.Parse(args); err != nil {
		return err
	}
	config, runtime, err := loadRuntime(ctx, *configPath)
	if err != nil {
		return err
	}
	inventory, err := service.DiscoverWithParallelism(ctx, runtime, runtime, config.Discovery, config.Safety.Parallelism)
	if err != nil {
		return err
	}
	if len(inventory.Instances) > config.Safety.MaxInstances {
		return fmt.Errorf(
			"discovered %d instances, above safety.max_instances %d; review and raise the limit intentionally",
			len(inventory.Instances),
			config.Safety.MaxInstances,
		)
	}
	if err := files.WriteYAML(*outputPath, inventory); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %d instance(s) from %d region(s) to %s\n", len(inventory.Instances), len(inventory.Regions), *outputPath)
	if *groupsDirectory != "" {
		for _, group := range service.GroupTemplates(inventory) {
			path := filepath.Join(*groupsDirectory, group.Name+".yaml")
			if err := files.WriteYAML(path, group); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "wrote review template %s\n", path)
		}
	}
	return nil
}

func runChange(ctx context.Context, args []string, stdout, stderr io.Writer, execute bool) error {
	command := "plan"
	if execute {
		command = "apply"
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "config/tagging.yaml", "configuration YAML")
	reportPath := flags.String("report", "reports/tag-change-report.json", "JSON report output")
	confirmation := flags.String("confirm-tenancy", "", "exact tenancy OCID required by apply")
	executeFlag := flags.Bool("execute", false, "required by apply as an explicit mutation acknowledgement")
	var groupPatterns stringList
	flags.Var(&groupPatterns, "groups", "group YAML glob; repeatable")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if len(groupPatterns) == 0 {
		return fmt.Errorf("at least one --groups glob is required")
	}
	if execute && !*executeFlag {
		return fmt.Errorf("apply requires --execute")
	}
	config, runtime, err := loadRuntime(ctx, *configPath)
	if err != nil {
		return err
	}
	if execute {
		if err := confirmTenancy(runtime.TenancyOCID(), *confirmation); err != nil {
			return err
		}
	}
	groups, err := files.LoadGroups(groupPatterns, config)
	if err != nil {
		return err
	}
	report, operationErr := service.ApplyGroups(ctx, runtime, groups, applyOptions(config, execute))
	if err := files.WriteJSON(*reportPath, report); err != nil {
		return errors.Join(operationErr, err)
	}
	printChangeSummary(stdout, report, *reportPath)
	return operationErr
}

func runRemove(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("remove", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "config/tagging.yaml", "configuration YAML")
	reportPath := flags.String("report", "reports/tag-remove-report.json", "JSON report output")
	confirmation := flags.String("confirm-tenancy", "", "exact tenancy OCID required")
	execute := flags.Bool("execute", false, "required as an explicit mutation acknowledgement")
	var groupPatterns, defined, freeform stringList
	flags.Var(&groupPatterns, "groups", "group YAML glob; repeatable")
	flags.Var(&defined, "defined", "defined tag as Namespace.key; repeatable")
	flags.Var(&freeform, "freeform", "free-form tag key; repeatable")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !*execute {
		return fmt.Errorf("remove requires --execute; use plan with group remove entries for a dry run")
	}
	if len(groupPatterns) == 0 || (len(defined) == 0 && len(freeform) == 0) {
		return fmt.Errorf("remove requires --groups and at least one --defined or --freeform")
	}
	config, runtime, err := loadRuntime(ctx, *configPath)
	if err != nil {
		return err
	}
	if err := confirmTenancy(runtime.TenancyOCID(), *confirmation); err != nil {
		return err
	}
	groups, err := files.LoadGroups(groupPatterns, config)
	if err != nil {
		return err
	}
	removals, err := parseRemovals(defined, freeform)
	if err != nil {
		return err
	}
	for i := range groups {
		groups[i].Set = model.TagSet{}
		groups[i].Remove = removals
	}
	report, operationErr := service.ApplyGroups(ctx, runtime, groups, applyOptions(config, true))
	if err := files.WriteJSON(*reportPath, report); err != nil {
		return errors.Join(operationErr, err)
	}
	printChangeSummary(stdout, report, *reportPath)
	return operationErr
}

func loadRuntime(
	ctx context.Context,
	configPath string,
) (model.Config, *ocisdk.Runtime, error) {
	config, err := files.LoadConfig(configPath)
	if err != nil {
		return config, nil, err
	}
	runtime, err := ocisdk.NewRuntime(ctx, config)
	return config, runtime, err
}

func applyOptions(config model.Config, execute bool) service.ApplyOptions {
	return service.ApplyOptions{
		Execute:         execute,
		Parallelism:     config.Safety.Parallelism,
		MaxInstances:    config.Safety.MaxInstances,
		ConflictRetries: config.Safety.ConflictRetries,
	}
}

func confirmTenancy(actual, confirmation string) error {
	if confirmation == "" || confirmation != actual {
		return fmt.Errorf("--confirm-tenancy must exactly equal the authenticated tenancy OCID %q", actual)
	}
	return nil
}

func parseRemovals(defined, freeform []string) (model.TagRemove, error) {
	result := model.TagRemove{Freeform: append([]string(nil), freeform...)}
	for _, value := range defined {
		index := strings.LastIndex(value, ".")
		if index < 1 || index == len(value)-1 {
			return result, fmt.Errorf("invalid defined tag %q; expected Namespace.key", value)
		}
		result.Defined = append(result.Defined, model.DefinedTagRef{
			Namespace: value[:index],
			Key:       value[index+1:],
		})
	}
	return result, nil
}

func printChangeSummary(stdout io.Writer, report model.ChangeReport, path string) {
	counts := map[string]int{}
	for _, change := range report.Changes {
		counts[change.Status]++
	}
	statuses := make([]string, 0, len(counts))
	for status := range counts {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	for _, status := range statuses {
		fmt.Fprintf(stdout, "%s=%d ", status, counts[status])
	}
	fmt.Fprintf(stdout, "\nreport=%s\n", path)
}

func printUsage(output io.Writer) {
	fmt.Fprintln(output, `ocitag - tenancy-wide OCI Compute tag governance

Commands:
  validate     Validate configuration and optional group files offline
  namespaces   Plan or ensure defined-tag namespaces and enum tag keys
  discover     Discover Compute instances with OCI Search in all selected regions
  plan         Read each current instance and write a dry-run change report
  apply        Apply group tag changes; requires --execute and --confirm-tenancy
  remove       Remove selected tag keys; requires --execute and --confirm-tenancy
  version      Print the version

Run "ocitag <command> -h" for command flags.`)
}

type stringList []string

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}
