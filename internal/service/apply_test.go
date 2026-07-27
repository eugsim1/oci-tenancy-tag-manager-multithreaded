package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

type fakeInstances struct {
	mu                 sync.Mutex
	states             map[string]model.InstanceState
	updates            int
	conflictsLeft      int
	externalOnConflict bool
}

func (f *fakeInstances) GetInstance(
	_ context.Context,
	_, ocid string,
) (model.InstanceState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state, found := f.states[ocid]
	if !found {
		return model.InstanceState{}, errors.New("not found")
	}
	return cloneState(state), nil
}

func (f *fakeInstances) UpdateInstance(
	_ context.Context,
	state model.InstanceState,
	defined map[string]map[string]interface{},
	freeform map[string]string,
) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conflictsLeft > 0 {
		f.conflictsLeft--
		if f.externalOnConflict {
			current := f.states[state.OCID]
			if current.FreeformTags == nil {
				current.FreeformTags = map[string]string{}
			}
			current.FreeformTags["external"] = "preserved"
			current.ETag = "etag-2"
			f.states[state.OCID] = current
		}
		return ErrConflict
	}
	current := f.states[state.OCID]
	current.DefinedTags = defined
	current.FreeformTags = freeform
	f.states[state.OCID] = current
	f.updates++
	return nil
}

func TestApplyGroupsPreservesUnrelatedTags(t *testing.T) {
	api := &fakeInstances{states: map[string]model.InstanceState{
		"ocid1.instance.a": {
			OCID:           "ocid1.instance.a",
			Region:         "eu-paris-1",
			DisplayName:    "server-a",
			LifecycleState: "RUNNING",
			ETag:           "etag-1",
			DefinedTags: map[string]map[string]interface{}{
				"Existing": {"owner": "platform"},
			},
			FreeformTags: map[string]string{"keep": "yes"},
		},
	}}
	report, err := ApplyGroups(context.Background(), api, []model.Group{testGroup()}, ApplyOptions{
		Execute:         true,
		Parallelism:     2,
		MaxInstances:    10,
		ConflictRetries: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Changes[0].Status != "updated" || api.updates != 1 {
		t.Fatalf("unexpected report: %#v", report)
	}
	state := api.states["ocid1.instance.a"]
	if state.DefinedTags["Existing"]["owner"] != "platform" ||
		state.DefinedTags["ServerGovernance"]["working_env"] != "dev" ||
		state.FreeformTags["keep"] != "yes" {
		t.Fatalf("tags were not reconciled safely: %#v %#v", state.DefinedTags, state.FreeformTags)
	}
}

func TestApplyGroupsRetriesConflictAndPreservesConcurrentTag(t *testing.T) {
	api := &fakeInstances{
		states: map[string]model.InstanceState{
			"ocid1.instance.a": {
				OCID: "ocid1.instance.a", Region: "eu-paris-1", DisplayName: "server-a",
				LifecycleState: "RUNNING", ETag: "etag-1",
				DefinedTags: map[string]map[string]interface{}{}, FreeformTags: map[string]string{},
			},
		},
		conflictsLeft:      1,
		externalOnConflict: true,
	}
	_, err := ApplyGroups(context.Background(), api, []model.Group{testGroup()}, ApplyOptions{
		Execute: true, Parallelism: 1, MaxInstances: 10, ConflictRetries: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if api.states["ocid1.instance.a"].FreeformTags["external"] != "preserved" {
		t.Fatal("concurrent tag was lost")
	}
}

func TestApplyGroupsDryRunDoesNotUpdate(t *testing.T) {
	api := &fakeInstances{states: map[string]model.InstanceState{
		"ocid1.instance.a": {
			OCID: "ocid1.instance.a", Region: "eu-paris-1", DisplayName: "server-a",
			LifecycleState: "RUNNING",
		},
	}}
	report, err := ApplyGroups(context.Background(), api, []model.Group{testGroup()}, ApplyOptions{
		Execute: false, Parallelism: 1, MaxInstances: 10, ConflictRetries: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Changes[0].Status != "planned" || api.updates != 0 {
		t.Fatalf("unexpected dry run: %#v", report)
	}
}

func TestApplyGroupsRejectsDisplayNameMismatchAndLimit(t *testing.T) {
	api := &fakeInstances{states: map[string]model.InstanceState{
		"ocid1.instance.a": {
			OCID: "ocid1.instance.a", Region: "eu-paris-1", DisplayName: "renamed",
			LifecycleState: "RUNNING",
		},
	}}
	report, err := ApplyGroups(context.Background(), api, []model.Group{testGroup()}, ApplyOptions{
		Execute: true, Parallelism: 1, MaxInstances: 10, ConflictRetries: 1,
	})
	if err == nil || report.Changes[0].Status != "failed" {
		t.Fatal("expected display-name failure")
	}
	if _, err := ApplyGroups(context.Background(), api, []model.Group{testGroup()}, ApplyOptions{
		Parallelism: 1, MaxInstances: 0, ConflictRetries: 1,
	}); err == nil {
		t.Fatal("expected max instance limit failure")
	}
}

func testGroup() model.Group {
	return model.Group{
		Version: model.GroupVersion,
		Name:    "dev",
		Instances: []model.InstanceRef{{
			OCID: "ocid1.instance.a", Region: "eu-paris-1", ExpectedDisplayName: "server-a",
		}},
		Set: model.TagSet{Defined: map[string]map[string]string{
			"ServerGovernance": {"working_env": "dev"},
		}},
	}
}

func cloneState(state model.InstanceState) model.InstanceState {
	defined := map[string]map[string]interface{}{}
	for namespace, values := range state.DefinedTags {
		defined[namespace] = map[string]interface{}{}
		for key, value := range values {
			defined[namespace][key] = value
		}
	}
	freeform := map[string]string{}
	for key, value := range state.FreeformTags {
		freeform[key] = value
	}
	state.DefinedTags = defined
	state.FreeformTags = freeform
	return state
}
