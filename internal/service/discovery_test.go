package service

import (
	"context"
	"fmt"
	"testing"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

type fakeRegions struct {
	items []Region
	err   error
}

func (f fakeRegions) ListRegions(context.Context) ([]Region, error) {
	return f.items, f.err
}

type fakeSearch struct {
	pages map[string]map[string]SearchPage
	calls []string
}

func (f *fakeSearch) SearchInstances(
	_ context.Context,
	region, _ string,
	page string,
	_ int,
) (SearchPage, error) {
	f.calls = append(f.calls, region+":"+page)
	result, found := f.pages[region][page]
	if !found {
		return SearchPage{}, fmt.Errorf("unexpected page")
	}
	return result, nil
}

func TestDiscoverAllReadyRegionsWithPaginationAndDeduplication(t *testing.T) {
	search := &fakeSearch{pages: map[string]map[string]SearchPage{
		"eu-frankfurt-1": {
			"": {
				Instances: []model.InventoryInstance{{OCID: "ocid1.instance.duplicate", DisplayName: "b"}},
			},
		},
		"eu-paris-1": {
			"": {
				Instances: []model.InventoryInstance{{OCID: "ocid1.instance.a", DisplayName: "a"}},
				NextPage:  "page-2",
			},
			"page-2": {
				Instances: []model.InventoryInstance{
					{OCID: "ocid1.instance.duplicate", DisplayName: "b"},
					{OCID: "ocid1.instance.c", DisplayName: "c"},
				},
			},
		},
	}}
	inventory, err := Discover(
		context.Background(),
		fakeRegions{items: []Region{
			{Name: "eu-paris-1", Status: "READY"},
			{Name: "eu-frankfurt-1", Status: "READY"},
			{Name: "us-phoenix-1", Status: "IN_PROGRESS"},
		}},
		search,
		model.DiscoveryConfig{
			Query:    "query instance resources",
			PageSize: 1000,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Regions) != 2 || inventory.Regions[0] != "eu-frankfurt-1" {
		t.Fatalf("unexpected regions: %#v", inventory.Regions)
	}
	if len(inventory.Instances) != 3 {
		t.Fatalf("got %d unique instances, want 3", len(inventory.Instances))
	}
}

func TestDiscoverHonorsIncludeAndExclude(t *testing.T) {
	search := &fakeSearch{pages: map[string]map[string]SearchPage{
		"eu-paris-1": {"": {}},
	}}
	inventory, err := Discover(
		context.Background(),
		fakeRegions{items: []Region{
			{Name: "eu-paris-1", Status: "READY"},
			{Name: "eu-frankfurt-1", Status: "READY"},
		}},
		search,
		model.DiscoveryConfig{
			Query:          "query instance resources",
			IncludeRegions: []string{"eu-paris-1"},
			PageSize:       100,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Regions) != 1 || inventory.Regions[0] != "eu-paris-1" {
		t.Fatalf("unexpected regions: %#v", inventory.Regions)
	}
}

func TestDiscoverRejectsUnavailableIncludedRegion(t *testing.T) {
	_, err := Discover(
		context.Background(),
		fakeRegions{items: []Region{{Name: "eu-paris-1", Status: "READY"}}},
		&fakeSearch{},
		model.DiscoveryConfig{
			Query:          "query instance resources",
			IncludeRegions: []string{"us-phoenix-1"},
			PageSize:       100,
		},
	)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestGroupTemplatesKeepRegionAndExpectedName(t *testing.T) {
	groups := GroupTemplates(model.Inventory{Instances: []model.InventoryInstance{{
		OCID:        "ocid1.instance.x",
		Region:      "eu-paris-1",
		DisplayName: "server-a",
	}}})
	if len(groups) != 1 || groups[0].Instances[0].ExpectedDisplayName != "server-a" {
		t.Fatalf("unexpected groups: %#v", groups)
	}
}
