package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

type Region struct {
	Name   string
	Home   bool
	Status string
}

type SearchPage struct {
	Instances []model.InventoryInstance
	NextPage  string
}

type RegionLister interface {
	ListRegions(context.Context) ([]Region, error)
}

type Searcher interface {
	SearchInstances(ctx context.Context, region, query, page string, limit int) (SearchPage, error)
}

func Discover(
	ctx context.Context,
	regionsAPI RegionLister,
	searchAPI Searcher,
	config model.DiscoveryConfig,
) (model.Inventory, error) {
	return DiscoverWithParallelism(ctx, regionsAPI, searchAPI, config, 1)
}

// DiscoverWithParallelism searches selected regions concurrently. Pagination
// remains serial within a region because OCI page tokens are ordered.
func DiscoverWithParallelism(
	ctx context.Context,
	regionsAPI RegionLister,
	searchAPI Searcher,
	config model.DiscoveryConfig,
	parallelism int,
) (model.Inventory, error) {
	subscriptions, err := regionsAPI.ListRegions(ctx)
	if err != nil {
		return model.Inventory{}, fmt.Errorf("list subscribed regions: %w", err)
	}
	regions, err := selectRegions(subscriptions, config.IncludeRegions, config.ExcludeRegions)
	if err != nil {
		return model.Inventory{}, err
	}

	if parallelism < 1 {
		parallelism = 1
	}
	if parallelism > len(regions) {
		parallelism = len(regions)
	}
	type regionResult struct {
		region    string
		instances []model.InventoryInstance
		err       error
	}
	jobs := make(chan string)
	results := make(chan regionResult, len(regions))
	var workers sync.WaitGroup
	for range parallelism {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for region := range jobs {
				instances, err := discoverRegion(ctx, searchAPI, region, config)
				results <- regionResult{region: region, instances: instances, err: err}
			}
		}()
	}
	for _, region := range regions {
		jobs <- region
	}
	close(jobs)
	workers.Wait()
	close(results)

	seen := map[string]struct{}{}
	instances := make([]model.InventoryInstance, 0)
	for result := range results {
		if result.err != nil {
			return model.Inventory{}, fmt.Errorf("search region %s: %w", result.region, result.err)
		}
		for _, instance := range result.instances {
			if _, found := seen[instance.OCID]; found {
				continue
			}
			seen[instance.OCID] = struct{}{}
			instances = append(instances, instance)
		}
	}

	sort.Slice(instances, func(i, j int) bool {
		if instances[i].Region != instances[j].Region {
			return instances[i].Region < instances[j].Region
		}
		if instances[i].DisplayName != instances[j].DisplayName {
			return instances[i].DisplayName < instances[j].DisplayName
		}
		return instances[i].OCID < instances[j].OCID
	})
	return model.Inventory{
		Version:     1,
		GeneratedAt: time.Now().UTC(),
		Query:       config.Query,
		Regions:     regions,
		Instances:   instances,
	}, nil
}

func discoverRegion(
	ctx context.Context,
	searchAPI Searcher,
	region string,
	config model.DiscoveryConfig,
) ([]model.InventoryInstance, error) {
	instances := make([]model.InventoryInstance, 0)
	page := ""
	for {
		result, err := searchAPI.SearchInstances(ctx, region, config.Query, page, config.PageSize)
		if err != nil {
			return nil, err
		}
		for _, instance := range result.Instances {
			if instance.OCID == "" {
				continue
			}
			instance.Region = region
			instances = append(instances, instance)
		}
		if result.NextPage == "" {
			break
		}
		page = result.NextPage
	}
	return instances, nil
}

func GroupTemplates(inventory model.Inventory) []model.Group {
	byRegion := map[string][]model.InstanceRef{}
	for _, instance := range inventory.Instances {
		byRegion[instance.Region] = append(byRegion[instance.Region], model.InstanceRef{
			OCID:                instance.OCID,
			Region:              instance.Region,
			ExpectedDisplayName: instance.DisplayName,
		})
	}
	regions := make([]string, 0, len(byRegion))
	for region := range byRegion {
		regions = append(regions, region)
	}
	sort.Strings(regions)

	result := make([]model.Group, 0, len(regions))
	for _, region := range regions {
		result = append(result, model.Group{
			Version:     model.GroupVersion,
			Name:        "review-" + region,
			Description: "Generated review template; remove instances that do not belong in this group and add desired tags.",
			Instances:   byRegion[region],
			Set: model.TagSet{
				Defined:  map[string]map[string]string{},
				Freeform: map[string]string{},
			},
		})
	}
	return result
}

func selectRegions(subscriptions []Region, include, exclude []string) ([]string, error) {
	available := map[string]Region{}
	for _, subscription := range subscriptions {
		if strings.EqualFold(subscription.Status, "READY") {
			available[strings.ToLower(subscription.Name)] = subscription
		}
	}
	excluded := map[string]struct{}{}
	for _, region := range exclude {
		excluded[strings.ToLower(region)] = struct{}{}
	}

	var result []string
	if len(include) > 0 {
		for _, requested := range include {
			key := strings.ToLower(requested)
			subscription, found := available[key]
			if !found {
				return nil, fmt.Errorf("included region %q is not a READY tenancy subscription", requested)
			}
			if _, blocked := excluded[key]; !blocked {
				result = append(result, subscription.Name)
			}
		}
	} else {
		for key, subscription := range available {
			if _, blocked := excluded[key]; !blocked {
				result = append(result, subscription.Name)
			}
		}
	}
	sort.Strings(result)
	if len(result) == 0 {
		return nil, fmt.Errorf("no READY regions selected")
	}
	return result, nil
}
