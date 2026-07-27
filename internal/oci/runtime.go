package oci

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"example.com/oci-tenancy-tag-manager/internal/model"
	"example.com/oci-tenancy-tag-manager/internal/service"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/common/auth"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/identity"
	"github.com/oracle/oci-go-sdk/v65/resourcesearch"
)

type Runtime struct {
	provider common.ConfigurationProvider
	tenancy  string
	identity identity.IdentityClient
	regions  []service.Region

	mu      sync.Mutex
	search  map[string]*resourcesearch.ResourceSearchClient
	compute map[string]*core.ComputeClient
}

func NewRuntime(ctx context.Context, config model.Config) (*Runtime, error) {
	var provider common.ConfigurationProvider
	var err error
	switch config.Auth.Mode {
	case "instance_principal":
		provider, err = auth.InstancePrincipalConfigurationProvider()
		if err != nil {
			return nil, fmt.Errorf("create instance principal provider: %w", err)
		}
	default:
		provider = common.CustomProfileConfigProvider(config.Auth.ConfigFile, config.Auth.Profile)
	}

	tenancy := config.TenancyOCID
	if tenancy == "" {
		tenancy, err = provider.TenancyOCID()
		if err != nil {
			return nil, fmt.Errorf("resolve tenancy OCID: %w", err)
		}
	}
	identityClient, err := identity.NewIdentityClientWithConfigurationProvider(provider)
	if err != nil {
		return nil, fmt.Errorf("create Identity client: %w", err)
	}
	if config.Auth.Region != "" {
		identityClient.SetRegion(config.Auth.Region)
	}

	response, err := identityClient.ListRegionSubscriptions(ctx, identity.ListRegionSubscriptionsRequest{
		TenancyId: common.String(tenancy),
	})
	if err != nil {
		return nil, fmt.Errorf("list region subscriptions: %w", err)
	}
	regions := make([]service.Region, 0, len(response.Items))
	homeRegion := ""
	for _, item := range response.Items {
		region := service.Region{
			Name:   stringValue(item.RegionName),
			Home:   boolValue(item.IsHomeRegion),
			Status: string(item.Status),
		}
		regions = append(regions, region)
		if region.Home {
			homeRegion = region.Name
		}
	}
	if homeRegion != "" {
		identityClient.SetRegion(homeRegion)
	}

	return &Runtime{
		provider: provider,
		tenancy:  tenancy,
		identity: identityClient,
		regions:  regions,
		search:   map[string]*resourcesearch.ResourceSearchClient{},
		compute:  map[string]*core.ComputeClient{},
	}, nil
}

func (r *Runtime) TenancyOCID() string {
	return r.tenancy
}

func (r *Runtime) ListRegions(context.Context) ([]service.Region, error) {
	result := make([]service.Region, len(r.regions))
	copy(result, r.regions)
	return result, nil
}

func (r *Runtime) SearchInstances(
	ctx context.Context,
	region, query, page string,
	limit int,
) (service.SearchPage, error) {
	client, err := r.searchClient(region)
	if err != nil {
		return service.SearchPage{}, err
	}
	request := resourcesearch.SearchResourcesRequest{
		SearchDetails: resourcesearch.StructuredSearchDetails{
			Query: common.String(query),
		},
		TenantId: common.String(r.tenancy),
		Limit:    common.Int(limit),
	}
	if page != "" {
		request.Page = common.String(page)
	}
	response, err := client.SearchResources(ctx, request)
	if err != nil {
		return service.SearchPage{}, err
	}
	result := service.SearchPage{NextPage: stringValue(response.OpcNextPage)}
	for _, item := range response.Items {
		if !strings.EqualFold(stringValue(item.ResourceType), "instance") {
			continue
		}
		result.Instances = append(result.Instances, model.InventoryInstance{
			OCID:               stringValue(item.Identifier),
			Region:             region,
			DisplayName:        stringValue(item.DisplayName),
			CompartmentOCID:    stringValue(item.CompartmentId),
			AvailabilityDomain: stringValue(item.AvailabilityDomain),
			LifecycleState:     stringValue(item.LifecycleState),
			DefinedTags:        item.DefinedTags,
			FreeformTags:       item.FreeformTags,
		})
	}
	return result, nil
}

func (r *Runtime) GetInstance(
	ctx context.Context,
	region, ocid string,
) (model.InstanceState, error) {
	client, err := r.computeClient(region)
	if err != nil {
		return model.InstanceState{}, err
	}
	response, err := client.GetInstance(ctx, core.GetInstanceRequest{
		InstanceId: common.String(ocid),
	})
	if err != nil {
		return model.InstanceState{}, err
	}
	return model.InstanceState{
		OCID:           ocid,
		Region:         region,
		DisplayName:    stringValue(response.DisplayName),
		LifecycleState: string(response.LifecycleState),
		ETag:           stringValue(response.Etag),
		DefinedTags:    response.DefinedTags,
		FreeformTags:   response.FreeformTags,
	}, nil
}

func (r *Runtime) UpdateInstance(
	ctx context.Context,
	state model.InstanceState,
	defined map[string]map[string]interface{},
	freeform map[string]string,
) error {
	client, err := r.computeClient(state.Region)
	if err != nil {
		return err
	}
	request := core.UpdateInstanceRequest{
		InstanceId: common.String(state.OCID),
		UpdateInstanceDetails: core.UpdateInstanceDetails{
			DefinedTags:  defined,
			FreeformTags: freeform,
		},
	}
	if state.ETag != "" {
		request.IfMatch = common.String(state.ETag)
	}
	_, err = client.UpdateInstance(ctx, request)
	if err != nil {
		if serviceError, ok := common.IsServiceError(err); ok && serviceError.GetHTTPStatusCode() == 412 {
			return fmt.Errorf("%w: %v", service.ErrConflict, err)
		}
		return err
	}
	return nil
}

func (r *Runtime) searchClient(region string) (*resourcesearch.ResourceSearchClient, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if client := r.search[region]; client != nil {
		return client, nil
	}
	client, err := resourcesearch.NewResourceSearchClientWithConfigurationProvider(r.provider)
	if err != nil {
		return nil, fmt.Errorf("create Search client for %s: %w", region, err)
	}
	client.SetRegion(region)
	r.search[region] = &client
	return &client, nil
}

func (r *Runtime) computeClient(region string) (*core.ComputeClient, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if client := r.compute[region]; client != nil {
		return client, nil
	}
	client, err := core.NewComputeClientWithConfigurationProvider(r.provider)
	if err != nil {
		return nil, fmt.Errorf("create Compute client for %s: %w", region, err)
	}
	client.SetRegion(region)
	r.compute[region] = &client
	return &client, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func boolValue(value *bool) bool {
	return value != nil && *value
}
