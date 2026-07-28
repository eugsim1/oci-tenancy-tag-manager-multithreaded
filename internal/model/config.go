package model

import (
	"fmt"
	"strings"
)

const ConfigVersion = 1

type Config struct {
	Version        int             `yaml:"version" json:"version"`
	TenancyOCID    string          `yaml:"tenancy_ocid,omitempty" json:"tenancy_ocid,omitempty"`
	Auth           AuthConfig      `yaml:"auth" json:"auth"`
	Namespaces     []NamespaceSpec `yaml:"tag_namespaces" json:"tag_namespaces"`
	NamespacesFile string          `yaml:"tag_namespaces_file,omitempty" json:"tag_namespaces_file,omitempty"`
	Discovery      DiscoveryConfig `yaml:"discovery" json:"discovery"`
	Safety         SafetyConfig    `yaml:"safety" json:"safety"`
}

type AuthConfig struct {
	Mode       string `yaml:"mode" json:"mode"`
	ConfigFile string `yaml:"config_file,omitempty" json:"config_file,omitempty"`
	Profile    string `yaml:"profile,omitempty" json:"profile,omitempty"`
	Region     string `yaml:"region,omitempty" json:"region,omitempty"`
}

type NamespaceSpec struct {
	Name            string    `yaml:"name" json:"name"`
	Description     string    `yaml:"description" json:"description"`
	CompartmentOCID string    `yaml:"compartment_ocid,omitempty" json:"compartment_ocid,omitempty"`
	Tags            []TagSpec `yaml:"tags" json:"tags"`
}

type TagSpec struct {
	Name           string   `yaml:"name" json:"name"`
	Description    string   `yaml:"description" json:"description"`
	EnumValues     []string `yaml:"enum_values" json:"enum_values"`
	IsCostTracking bool     `yaml:"is_cost_tracking,omitempty" json:"is_cost_tracking,omitempty"`
}

type DiscoveryConfig struct {
	Query          string   `yaml:"query" json:"query"`
	IncludeRegions []string `yaml:"include_regions,omitempty" json:"include_regions,omitempty"`
	ExcludeRegions []string `yaml:"exclude_regions,omitempty" json:"exclude_regions,omitempty"`
	PageSize       int      `yaml:"page_size" json:"page_size"`
}

type SafetyConfig struct {
	Parallelism     int `yaml:"parallelism" json:"parallelism"`
	MaxInstances    int `yaml:"max_instances" json:"max_instances"`
	ConflictRetries int `yaml:"conflict_retries" json:"conflict_retries"`
}

func (c *Config) SetDefaults() {
	if c.Version == 0 {
		c.Version = ConfigVersion
	}
	if c.Auth.Mode == "" {
		c.Auth.Mode = "config_file"
	}
	if c.Auth.Profile == "" {
		c.Auth.Profile = "DEFAULT"
	}
	if c.Discovery.Query == "" {
		c.Discovery.Query = "query instance resources where lifecycleState != 'TERMINATED'"
	}
	if c.Discovery.PageSize == 0 {
		c.Discovery.PageSize = 1000
	}
	if c.Safety.Parallelism == 0 {
		c.Safety.Parallelism = 4
	}
	if c.Safety.MaxInstances == 0 {
		c.Safety.MaxInstances = 1000
	}
	if c.Safety.ConflictRetries == 0 {
		c.Safety.ConflictRetries = 3
	}
}

func (c Config) Validate() error {
	if c.Version != ConfigVersion {
		return fmt.Errorf("unsupported config version %d; expected %d", c.Version, ConfigVersion)
	}
	switch c.Auth.Mode {
	case "config_file", "instance_principal":
	default:
		return fmt.Errorf("auth.mode must be config_file or instance_principal")
	}
	if c.Discovery.PageSize < 1 || c.Discovery.PageSize > 1000 {
		return fmt.Errorf("discovery.page_size must be between 1 and 1000")
	}
	query := strings.ToLower(strings.Join(strings.Fields(c.Discovery.Query), " "))
	if !strings.HasPrefix(query, "query instance resources") {
		return fmt.Errorf("discovery.query must target OCI instance resources")
	}
	if c.Safety.Parallelism < 1 || c.Safety.Parallelism > 32 {
		return fmt.Errorf("safety.parallelism must be between 1 and 32")
	}
	if c.Safety.MaxInstances < 1 {
		return fmt.Errorf("safety.max_instances must be positive")
	}
	if c.Safety.ConflictRetries < 1 || c.Safety.ConflictRetries > 10 {
		return fmt.Errorf("safety.conflict_retries must be between 1 and 10")
	}
	if len(c.Namespaces) == 0 {
		return fmt.Errorf("at least one tag namespace is required")
	}

	namespaceNames := map[string]struct{}{}
	for ni, namespace := range c.Namespaces {
		if strings.TrimSpace(namespace.Name) == "" {
			return fmt.Errorf("tag_namespaces[%d].name is required", ni)
		}
		nsKey := strings.ToLower(namespace.Name)
		if _, found := namespaceNames[nsKey]; found {
			return fmt.Errorf("duplicate tag namespace %q", namespace.Name)
		}
		namespaceNames[nsKey] = struct{}{}
		if strings.TrimSpace(namespace.Description) == "" {
			return fmt.Errorf("tag namespace %q requires a description", namespace.Name)
		}
		if len(namespace.Tags) == 0 {
			return fmt.Errorf("tag namespace %q must contain at least one tag key", namespace.Name)
		}

		tagNames := map[string]struct{}{}
		for ti, tag := range namespace.Tags {
			if strings.TrimSpace(tag.Name) == "" {
				return fmt.Errorf("tag_namespaces[%d].tags[%d].name is required", ni, ti)
			}
			tagKey := strings.ToLower(tag.Name)
			if _, found := tagNames[tagKey]; found {
				return fmt.Errorf("duplicate tag key %q in namespace %q", tag.Name, namespace.Name)
			}
			tagNames[tagKey] = struct{}{}
			if strings.TrimSpace(tag.Description) == "" {
				return fmt.Errorf("tag %s.%s requires a description", namespace.Name, tag.Name)
			}
			if len(tag.EnumValues) == 0 {
				return fmt.Errorf("tag %s.%s requires at least one enum value", namespace.Name, tag.Name)
			}
			values := map[string]struct{}{}
			for _, value := range tag.EnumValues {
				if strings.TrimSpace(value) == "" {
					return fmt.Errorf("tag %s.%s contains a blank enum value", namespace.Name, tag.Name)
				}
				if _, found := values[value]; found {
					return fmt.Errorf("tag %s.%s contains duplicate enum value %q", namespace.Name, tag.Name, value)
				}
				values[value] = struct{}{}
			}
		}
	}
	return validateRegionLists(c.Discovery.IncludeRegions, c.Discovery.ExcludeRegions)
}

func validateRegionLists(include, exclude []string) error {
	included := map[string]struct{}{}
	for _, region := range include {
		region = strings.TrimSpace(strings.ToLower(region))
		if region == "" {
			return fmt.Errorf("discovery.include_regions contains a blank region")
		}
		included[region] = struct{}{}
	}
	for _, region := range exclude {
		region = strings.TrimSpace(strings.ToLower(region))
		if region == "" {
			return fmt.Errorf("discovery.exclude_regions contains a blank region")
		}
		if _, found := included[region]; found {
			return fmt.Errorf("region %q appears in both include_regions and exclude_regions", region)
		}
	}
	return nil
}

func (c Config) AllowedDefinedValue(namespace, tag, value string) bool {
	for _, ns := range c.Namespaces {
		if !strings.EqualFold(ns.Name, namespace) {
			continue
		}
		for _, definition := range ns.Tags {
			if !strings.EqualFold(definition.Name, tag) {
				continue
			}
			for _, allowed := range definition.EnumValues {
				if allowed == value {
					return true
				}
			}
		}
	}
	return false
}
