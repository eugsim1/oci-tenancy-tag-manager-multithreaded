package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"example.com/oci-tenancy-tag-manager/internal/agentapi"
	"example.com/oci-tenancy-tag-manager/internal/files"
	"example.com/oci-tenancy-tag-manager/internal/model"
	ocisdk "example.com/oci-tenancy-tag-manager/internal/oci"
	"example.com/oci-tenancy-tag-manager/internal/service"
)

func main() {
	var (
		configPath    = flag.String("config", "config/tagging.yaml", "configuration YAML")
		groupsDir     = flag.String("groups-dir", "groups", "directory containing approved group YAML files")
		listen        = flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
		allowMutation = flag.Bool("allow-mutation", false, "allow authenticated mutation endpoints")
	)
	flag.Parse()
	if err := serve(context.Background(), *configPath, *groupsDir, *listen, *allowMutation); err != nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context, configPath, groupsDir, listen string, allowMutation bool) error {
	config, err := files.LoadConfig(configPath)
	if err != nil {
		return err
	}
	runtime, err := ocisdk.NewRuntime(ctx, config)
	if err != nil {
		return err
	}
	backend := &backend{config: config, runtime: runtime, groupsDir: groupsDir}
	api, err := agentapi.New(backend, allowMutation, os.Getenv("OCITAG_APPROVAL_TOKEN"))
	if err != nil {
		return err
	}
	server := http.Server{
		Addr:              listen,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("ocitag-api listening on %s (mutation=%t)", listen, allowMutation)
	return server.ListenAndServe()
}

type backend struct {
	config    model.Config
	runtime   *ocisdk.Runtime
	groupsDir string
}

func (b *backend) TenancyOCID() string {
	return b.runtime.TenancyOCID()
}

func (b *backend) Namespaces(
	ctx context.Context,
	execute bool,
) ([]service.NamespaceAction, error) {
	return service.EnsureNamespacesWithParallelism(
		ctx,
		b.runtime,
		b.runtime.TenancyOCID(),
		b.config.Namespaces,
		execute,
		b.config.Safety.Parallelism,
	)
}

func (b *backend) Discover(ctx context.Context) (model.Inventory, error) {
	return service.DiscoverWithParallelism(ctx, b.runtime, b.runtime, b.config.Discovery, b.config.Safety.Parallelism)
}

func (b *backend) Change(
	ctx context.Context,
	groupNames []string,
	execute bool,
	remove *model.TagRemove,
) (model.ChangeReport, error) {
	patterns := make([]string, 0, len(groupNames))
	for _, name := range groupNames {
		if name == "" || filepath.Base(name) != name ||
			strings.ContainsAny(name, `/\`) {
			return model.ChangeReport{}, fmt.Errorf("invalid group name %q", name)
		}
		patterns = append(patterns, filepath.Join(b.groupsDir, name+".yaml"))
	}
	groups, err := files.LoadGroups(patterns, b.config)
	if err != nil {
		return model.ChangeReport{}, err
	}
	if remove != nil {
		for index := range groups {
			groups[index].Set = model.TagSet{}
			groups[index].Remove = *remove
		}
	}
	return service.ApplyGroups(ctx, b.runtime, groups, service.ApplyOptions{
		Execute:         execute,
		Parallelism:     b.config.Safety.Parallelism,
		MaxInstances:    b.config.Safety.MaxInstances,
		ConflictRetries: b.config.Safety.ConflictRetries,
	})
}
