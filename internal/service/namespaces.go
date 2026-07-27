package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

type ExistingNamespace struct {
	ID          string
	Name        string
	Description string
	IsRetired   bool
}

type ExistingTag struct {
	Name           string
	Description    string
	EnumValues     []string
	IsRetired      bool
	IsCostTracking bool
}

type NamespaceAPI interface {
	ListNamespaces(ctx context.Context, compartmentOCID string) ([]ExistingNamespace, error)
	CreateNamespace(ctx context.Context, compartmentOCID string, spec model.NamespaceSpec) (ExistingNamespace, error)
	UpdateNamespace(ctx context.Context, namespace ExistingNamespace, spec model.NamespaceSpec) error
	ListTags(ctx context.Context, namespaceID string) ([]ExistingTag, error)
	CreateTag(ctx context.Context, namespaceID string, spec model.TagSpec) error
	UpdateTag(ctx context.Context, namespaceID string, current ExistingTag, spec model.TagSpec) error
}

type NamespaceAction struct {
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

func EnsureNamespaces(
	ctx context.Context,
	api NamespaceAPI,
	tenancyOCID string,
	specs []model.NamespaceSpec,
	execute bool,
) ([]NamespaceAction, error) {
	return EnsureNamespacesWithParallelism(ctx, api, tenancyOCID, specs, execute, 1)
}

// EnsureNamespacesWithParallelism reconciles independent namespace definitions
// concurrently. Work inside a namespace remains ordered where OCI requires it:
// a namespace is created before its tags are created.
func EnsureNamespacesWithParallelism(
	ctx context.Context,
	api NamespaceAPI,
	tenancyOCID string,
	specs []model.NamespaceSpec,
	execute bool,
	parallelism int,
) ([]NamespaceAction, error) {
	if parallelism < 1 {
		parallelism = 1
	}
	if parallelism > len(specs) {
		parallelism = len(specs)
	}
	type result struct {
		index   int
		actions []NamespaceAction
		err     error
	}
	jobs := make(chan int)
	results := make(chan result, len(specs))
	var workers sync.WaitGroup
	for range parallelism {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				actions, err := ensureNamespace(ctx, api, tenancyOCID, specs[index], execute)
				results <- result{index: index, actions: actions, err: err}
			}
		}()
	}
	for index := range specs {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	close(results)

	ordered := make([][]NamespaceAction, len(specs))
	var firstErr error
	for result := range results {
		ordered[result.index] = result.actions
		if firstErr == nil && result.err != nil {
			firstErr = result.err
		}
	}
	var actions []NamespaceAction
	for _, namespaceActions := range ordered {
		actions = append(actions, namespaceActions...)
	}
	return actions, firstErr
}

func ensureNamespace(
	ctx context.Context,
	api NamespaceAPI,
	tenancyOCID string,
	spec model.NamespaceSpec,
	execute bool,
) ([]NamespaceAction, error) {
	var actions []NamespaceAction
	compartment := spec.CompartmentOCID
	if compartment == "" {
		compartment = tenancyOCID
	}
	namespaces, err := api.ListNamespaces(ctx, compartment)
	if err != nil {
		return nil, fmt.Errorf("list tag namespaces in %s: %w", compartment, err)
	}
	current, found := findNamespace(namespaces, spec.Name)
	if !found {
		actions = append(actions, NamespaceAction{Resource: spec.Name, Action: plannedAction(execute, "create")})
		for _, tag := range spec.Tags {
			actions = append(actions, NamespaceAction{Resource: spec.Name + "." + tag.Name, Action: plannedAction(execute, "create")})
		}
		if !execute {
			return actions, nil
		}
		current, err = api.CreateNamespace(ctx, compartment, spec)
		if err != nil {
			return actions, fmt.Errorf("create namespace %s: %w", spec.Name, err)
		}
		for _, tag := range spec.Tags {
			if err := api.CreateTag(ctx, current.ID, tag); err != nil {
				return actions, fmt.Errorf("create tag %s.%s: %w", spec.Name, tag.Name, err)
			}
		}
		return actions, nil
	}

	if current.Description != spec.Description || current.IsRetired {
		actions = append(actions, NamespaceAction{Resource: spec.Name, Action: plannedAction(execute, "update")})
		if execute {
			if err := api.UpdateNamespace(ctx, current, spec); err != nil {
				return actions, fmt.Errorf("update namespace %s: %w", spec.Name, err)
			}
		}
	} else {
		actions = append(actions, NamespaceAction{Resource: spec.Name, Action: "unchanged"})
	}

	tags, err := api.ListTags(ctx, current.ID)
	if err != nil {
		return actions, fmt.Errorf("list tags for namespace %s: %w", spec.Name, err)
	}
	for _, desired := range spec.Tags {
		existing, exists := findTag(tags, desired.Name)
		resource := spec.Name + "." + desired.Name
		if !exists {
			actions = append(actions, NamespaceAction{Resource: resource, Action: plannedAction(execute, "create")})
			if execute {
				if err := api.CreateTag(ctx, current.ID, desired); err != nil {
					return actions, fmt.Errorf("create tag %s: %w", resource, err)
				}
			}
			continue
		}
		if tagNeedsUpdate(existing, desired) {
			actions = append(actions, NamespaceAction{Resource: resource, Action: plannedAction(execute, "update")})
			if execute {
				if err := api.UpdateTag(ctx, current.ID, existing, desired); err != nil {
					return actions, fmt.Errorf("update tag %s: %w", resource, err)
				}
			}
		} else {
			actions = append(actions, NamespaceAction{Resource: resource, Action: "unchanged"})
		}
	}
	return actions, nil
}

func findNamespace(items []ExistingNamespace, name string) (ExistingNamespace, bool) {
	for _, item := range items {
		if strings.EqualFold(item.Name, name) {
			return item, true
		}
	}
	return ExistingNamespace{}, false
}

func findTag(items []ExistingTag, name string) (ExistingTag, bool) {
	for _, item := range items {
		if strings.EqualFold(item.Name, name) {
			return item, true
		}
	}
	return ExistingTag{}, false
}

func tagNeedsUpdate(current ExistingTag, desired model.TagSpec) bool {
	if current.Description != desired.Description ||
		current.IsRetired ||
		current.IsCostTracking != desired.IsCostTracking {
		return true
	}
	currentValues := append([]string(nil), current.EnumValues...)
	desiredValues := append([]string(nil), desired.EnumValues...)
	sort.Strings(currentValues)
	sort.Strings(desiredValues)
	return strings.Join(currentValues, "\x00") != strings.Join(desiredValues, "\x00")
}

func plannedAction(execute bool, action string) string {
	if execute {
		return action + "d"
	}
	return "plan-" + action
}
