package tags

import (
	"reflect"
	"testing"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

func TestReconcilePreservesUpdatesAndRemoves(t *testing.T) {
	currentDefined := map[string]map[string]interface{}{
		"Existing":         {"owner": "platform"},
		"ServerGovernance": {"working_env": "test", "days_keep": "90"},
	}
	currentFreeform := map[string]string{"preserve": "yes", "remove-me": "old"}
	defined, freeform, changed := Reconcile(
		currentDefined,
		currentFreeform,
		model.TagSet{
			Defined: map[string]map[string]string{
				"ServerGovernance": {"working_env": "prod"},
			},
			Freeform: map[string]string{"added": "new"},
		},
		model.TagRemove{
			Defined:  []model.DefinedTagRef{{Namespace: "ServerGovernance", Key: "days_keep"}},
			Freeform: []string{"remove-me"},
		},
	)
	if !changed {
		t.Fatal("expected a change")
	}
	wantDefined := map[string]map[string]interface{}{
		"Existing":         {"owner": "platform"},
		"ServerGovernance": {"working_env": "prod"},
	}
	wantFreeform := map[string]string{"preserve": "yes", "added": "new"}
	if !reflect.DeepEqual(defined, wantDefined) {
		t.Fatalf("defined tags mismatch:\n got: %#v\nwant: %#v", defined, wantDefined)
	}
	if !reflect.DeepEqual(freeform, wantFreeform) {
		t.Fatalf("free-form tags mismatch:\n got: %#v\nwant: %#v", freeform, wantFreeform)
	}
	if currentDefined["ServerGovernance"]["working_env"] != "test" || currentFreeform["remove-me"] != "old" {
		t.Fatal("reconcile mutated its inputs")
	}
}

func TestReconcileNoChangeNormalizesNilMaps(t *testing.T) {
	defined, freeform, changed := Reconcile(nil, nil, model.TagSet{}, model.TagRemove{})
	if changed {
		t.Fatal("nil and empty maps should be equivalent")
	}
	if defined == nil || freeform == nil {
		t.Fatal("result maps should be non-nil for SDK serialization")
	}
}

func TestReconcileDropsEmptyNamespaceAfterRemoval(t *testing.T) {
	defined, _, changed := Reconcile(
		map[string]map[string]interface{}{"N": {"K": "V"}},
		nil,
		model.TagSet{},
		model.TagRemove{Defined: []model.DefinedTagRef{{Namespace: "N", Key: "K"}}},
	)
	if !changed || len(defined) != 0 {
		t.Fatalf("expected empty defined tag map, got %#v", defined)
	}
}
