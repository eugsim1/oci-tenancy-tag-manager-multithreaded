package service

import (
	"context"
	"testing"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

type fakeNamespaceAPI struct {
	namespaces       []ExistingNamespace
	tags             map[string][]ExistingTag
	createNamespaces int
	updateNamespaces int
	createTags       int
	updateTags       int
}

func (f *fakeNamespaceAPI) ListNamespaces(context.Context, string) ([]ExistingNamespace, error) {
	return append([]ExistingNamespace(nil), f.namespaces...), nil
}

func (f *fakeNamespaceAPI) CreateNamespace(
	_ context.Context,
	_ string,
	spec model.NamespaceSpec,
) (ExistingNamespace, error) {
	f.createNamespaces++
	namespace := ExistingNamespace{ID: "namespace-id", Name: spec.Name, Description: spec.Description}
	f.namespaces = append(f.namespaces, namespace)
	return namespace, nil
}

func (f *fakeNamespaceAPI) UpdateNamespace(
	_ context.Context,
	_ ExistingNamespace,
	_ model.NamespaceSpec,
) error {
	f.updateNamespaces++
	return nil
}

func (f *fakeNamespaceAPI) ListTags(_ context.Context, namespaceID string) ([]ExistingTag, error) {
	return append([]ExistingTag(nil), f.tags[namespaceID]...), nil
}

func (f *fakeNamespaceAPI) CreateTag(
	_ context.Context,
	namespaceID string,
	spec model.TagSpec,
) error {
	f.createTags++
	f.tags[namespaceID] = append(f.tags[namespaceID], ExistingTag{
		Name: spec.Name, Description: spec.Description, EnumValues: spec.EnumValues,
	})
	return nil
}

func (f *fakeNamespaceAPI) UpdateTag(
	_ context.Context,
	_ string,
	_ ExistingTag,
	_ model.TagSpec,
) error {
	f.updateTags++
	return nil
}

func TestEnsureNamespacesDryRunPlansWithoutMutation(t *testing.T) {
	api := &fakeNamespaceAPI{tags: map[string][]ExistingTag{}}
	actions, err := EnsureNamespaces(
		context.Background(),
		api,
		"ocid1.tenancy.test",
		testNamespaceSpecs(),
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) != 3 || actions[0].Action != "plan-create" {
		t.Fatalf("unexpected actions: %#v", actions)
	}
	if api.createNamespaces != 0 || api.createTags != 0 {
		t.Fatal("dry run mutated namespace state")
	}
}

func TestEnsureNamespacesCreatesNamespaceAndTags(t *testing.T) {
	api := &fakeNamespaceAPI{tags: map[string][]ExistingTag{}}
	_, err := EnsureNamespaces(
		context.Background(),
		api,
		"ocid1.tenancy.test",
		testNamespaceSpecs(),
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if api.createNamespaces != 1 || api.createTags != 2 {
		t.Fatalf("got namespace creates=%d tag creates=%d", api.createNamespaces, api.createTags)
	}
}

func TestEnsureNamespacesUpdatesDriftAndLeavesMatchingTag(t *testing.T) {
	api := &fakeNamespaceAPI{
		namespaces: []ExistingNamespace{{
			ID: "namespace-id", Name: "servergovernance", Description: "old", IsRetired: true,
		}},
		tags: map[string][]ExistingTag{
			"namespace-id": {
				{Name: "working_env", Description: "environment", EnumValues: []string{"prod", "dev"}},
				{Name: "days_keep", Description: "old", EnumValues: []string{"10"}, IsRetired: true},
			},
		},
	}
	actions, err := EnsureNamespaces(
		context.Background(),
		api,
		"ocid1.tenancy.test",
		testNamespaceSpecs(),
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if api.updateNamespaces != 1 || api.updateTags != 1 {
		t.Fatalf("unexpected updates: namespace=%d tags=%d actions=%#v", api.updateNamespaces, api.updateTags, actions)
	}
}

func testNamespaceSpecs() []model.NamespaceSpec {
	return []model.NamespaceSpec{{
		Name: "ServerGovernance", Description: "governance",
		Tags: []model.TagSpec{
			{Name: "working_env", Description: "environment", EnumValues: []string{"dev", "prod"}},
			{Name: "days_keep", Description: "retention", EnumValues: []string{"10", "90"}},
		},
	}}
}
