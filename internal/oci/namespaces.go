package oci

import (
	"context"
	"fmt"

	"example.com/oci-tenancy-tag-manager/internal/model"
	"example.com/oci-tenancy-tag-manager/internal/service"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/identity"
)

func (r *Runtime) ListNamespaces(
	ctx context.Context,
	compartmentOCID string,
) ([]service.ExistingNamespace, error) {
	var result []service.ExistingNamespace
	page := ""
	for {
		request := identity.ListTagNamespacesRequest{
			CompartmentId: common.String(compartmentOCID),
			Limit:         common.Int(1000),
		}
		if page != "" {
			request.Page = common.String(page)
		}
		response, err := r.identity.ListTagNamespaces(ctx, request)
		if err != nil {
			return nil, err
		}
		for _, item := range response.Items {
			result = append(result, service.ExistingNamespace{
				ID:          stringValue(item.Id),
				Name:        stringValue(item.Name),
				Description: stringValue(item.Description),
				IsRetired:   boolValue(item.IsRetired),
			})
		}
		page = stringValue(response.OpcNextPage)
		if page == "" {
			return result, nil
		}
	}
}

func (r *Runtime) CreateNamespace(
	ctx context.Context,
	compartmentOCID string,
	spec model.NamespaceSpec,
) (service.ExistingNamespace, error) {
	response, err := r.identity.CreateTagNamespace(ctx, identity.CreateTagNamespaceRequest{
		CreateTagNamespaceDetails: identity.CreateTagNamespaceDetails{
			CompartmentId: common.String(compartmentOCID),
			Name:          common.String(spec.Name),
			Description:   common.String(spec.Description),
		},
	})
	if err != nil {
		return service.ExistingNamespace{}, err
	}
	return service.ExistingNamespace{
		ID:          stringValue(response.Id),
		Name:        stringValue(response.Name),
		Description: stringValue(response.Description),
		IsRetired:   boolValue(response.IsRetired),
	}, nil
}

func (r *Runtime) UpdateNamespace(
	ctx context.Context,
	namespace service.ExistingNamespace,
	spec model.NamespaceSpec,
) error {
	_, err := r.identity.UpdateTagNamespace(ctx, identity.UpdateTagNamespaceRequest{
		TagNamespaceId: common.String(namespace.ID),
		UpdateTagNamespaceDetails: identity.UpdateTagNamespaceDetails{
			Description: common.String(spec.Description),
			IsRetired:   common.Bool(false),
		},
	})
	return err
}

func (r *Runtime) ListTags(ctx context.Context, namespaceID string) ([]service.ExistingTag, error) {
	var summaries []identity.TagSummary
	page := ""
	for {
		request := identity.ListTagsRequest{
			TagNamespaceId: common.String(namespaceID),
			Limit:          common.Int(1000),
		}
		if page != "" {
			request.Page = common.String(page)
		}
		response, err := r.identity.ListTags(ctx, request)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, response.Items...)
		page = stringValue(response.OpcNextPage)
		if page == "" {
			break
		}
	}

	result := make([]service.ExistingTag, 0, len(summaries))
	for _, summary := range summaries {
		name := stringValue(summary.Name)
		response, err := r.identity.GetTag(ctx, identity.GetTagRequest{
			TagNamespaceId: common.String(namespaceID),
			TagName:        common.String(name),
		})
		if err != nil {
			return nil, fmt.Errorf("get tag %s: %w", name, err)
		}
		result = append(result, service.ExistingTag{
			Name:           name,
			Description:    stringValue(response.Description),
			EnumValues:     enumValues(response.Validator),
			IsRetired:      boolValue(response.IsRetired),
			IsCostTracking: boolValue(response.IsCostTracking),
		})
	}
	return result, nil
}

func (r *Runtime) CreateTag(ctx context.Context, namespaceID string, spec model.TagSpec) error {
	_, err := r.identity.CreateTag(ctx, identity.CreateTagRequest{
		TagNamespaceId: common.String(namespaceID),
		CreateTagDetails: identity.CreateTagDetails{
			Name:           common.String(spec.Name),
			Description:    common.String(spec.Description),
			IsCostTracking: common.Bool(spec.IsCostTracking),
			Validator: identity.EnumTagDefinitionValidator{
				Values: append([]string(nil), spec.EnumValues...),
			},
		},
	})
	return err
}

func (r *Runtime) UpdateTag(
	ctx context.Context,
	namespaceID string,
	current service.ExistingTag,
	spec model.TagSpec,
) error {
	_, err := r.identity.UpdateTag(ctx, identity.UpdateTagRequest{
		TagNamespaceId: common.String(namespaceID),
		TagName:        common.String(current.Name),
		UpdateTagDetails: identity.UpdateTagDetails{
			Description:    common.String(spec.Description),
			IsRetired:      common.Bool(false),
			IsCostTracking: common.Bool(spec.IsCostTracking),
			Validator: identity.EnumTagDefinitionValidator{
				Values: append([]string(nil), spec.EnumValues...),
			},
		},
	})
	return err
}

func enumValues(validator identity.BaseTagDefinitionValidator) []string {
	switch value := validator.(type) {
	case identity.EnumTagDefinitionValidator:
		return append([]string(nil), value.Values...)
	case *identity.EnumTagDefinitionValidator:
		return append([]string(nil), value.Values...)
	default:
		return nil
	}
}
