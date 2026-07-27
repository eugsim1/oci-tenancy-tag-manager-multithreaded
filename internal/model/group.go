package model

import (
	"fmt"
	"strings"
	"time"
)

const GroupVersion = 1

type InstanceRef struct {
	OCID                string `yaml:"ocid" json:"ocid"`
	Region              string `yaml:"region" json:"region"`
	ExpectedDisplayName string `yaml:"expected_display_name,omitempty" json:"expected_display_name,omitempty"`
}

type DefinedTagRef struct {
	Namespace string `yaml:"namespace" json:"namespace"`
	Key       string `yaml:"key" json:"key"`
}

type TagSet struct {
	Defined  map[string]map[string]string `yaml:"defined,omitempty" json:"defined,omitempty"`
	Freeform map[string]string            `yaml:"freeform,omitempty" json:"freeform,omitempty"`
}

type TagRemove struct {
	Defined  []DefinedTagRef `yaml:"defined,omitempty" json:"defined,omitempty"`
	Freeform []string        `yaml:"freeform,omitempty" json:"freeform,omitempty"`
}

type Group struct {
	Version     int           `yaml:"version" json:"version"`
	Name        string        `yaml:"name" json:"name"`
	Description string        `yaml:"description,omitempty" json:"description,omitempty"`
	Instances   []InstanceRef `yaml:"instances" json:"instances"`
	Set         TagSet        `yaml:"set,omitempty" json:"set,omitempty"`
	Remove      TagRemove     `yaml:"remove,omitempty" json:"remove,omitempty"`
	Source      string        `yaml:"-" json:"source,omitempty"`
}

func (g Group) Validate(config Config) error {
	if g.Version != GroupVersion {
		return fmt.Errorf("%s: unsupported group version %d", g.Source, g.Version)
	}
	if strings.TrimSpace(g.Name) == "" {
		return fmt.Errorf("%s: group name is required", g.Source)
	}
	if len(g.Instances) == 0 {
		return fmt.Errorf("%s: group %q has no instances", g.Source, g.Name)
	}
	seenInstances := map[string]struct{}{}
	for _, instance := range g.Instances {
		if !strings.HasPrefix(instance.OCID, "ocid1.instance.") {
			return fmt.Errorf("%s: %q is not an instance OCID", g.Source, instance.OCID)
		}
		if strings.TrimSpace(instance.Region) == "" {
			return fmt.Errorf("%s: instance %s is missing region", g.Source, instance.OCID)
		}
		if _, found := seenInstances[instance.OCID]; found {
			return fmt.Errorf("%s: instance %s appears more than once", g.Source, instance.OCID)
		}
		seenInstances[instance.OCID] = struct{}{}
	}

	for namespace, tags := range g.Set.Defined {
		for key, value := range tags {
			if !config.AllowedDefinedValue(namespace, key, value) {
				return fmt.Errorf("%s: %s.%s value %q is not declared in config", g.Source, namespace, key, value)
			}
		}
	}
	for _, tag := range g.Remove.Defined {
		if _, found := g.Set.Defined[tag.Namespace][tag.Key]; found {
			return fmt.Errorf("%s: %s.%s cannot be both set and removed", g.Source, tag.Namespace, tag.Key)
		}
	}
	for _, key := range g.Remove.Freeform {
		if _, found := g.Set.Freeform[key]; found {
			return fmt.Errorf("%s: free-form tag %q cannot be both set and removed", g.Source, key)
		}
	}
	return nil
}

type Inventory struct {
	Version     int                 `yaml:"version" json:"version"`
	GeneratedAt time.Time           `yaml:"generated_at" json:"generated_at"`
	Query       string              `yaml:"query" json:"query"`
	Regions     []string            `yaml:"regions" json:"regions"`
	Instances   []InventoryInstance `yaml:"instances" json:"instances"`
}

type InventoryInstance struct {
	OCID               string                            `yaml:"ocid" json:"ocid"`
	Region             string                            `yaml:"region" json:"region"`
	DisplayName        string                            `yaml:"display_name,omitempty" json:"display_name,omitempty"`
	CompartmentOCID    string                            `yaml:"compartment_ocid" json:"compartment_ocid"`
	AvailabilityDomain string                            `yaml:"availability_domain,omitempty" json:"availability_domain,omitempty"`
	LifecycleState     string                            `yaml:"lifecycle_state,omitempty" json:"lifecycle_state,omitempty"`
	DefinedTags        map[string]map[string]interface{} `yaml:"defined_tags,omitempty" json:"defined_tags,omitempty"`
	FreeformTags       map[string]string                 `yaml:"freeform_tags,omitempty" json:"freeform_tags,omitempty"`
}

type InstanceState struct {
	OCID           string
	Region         string
	DisplayName    string
	LifecycleState string
	ETag           string
	DefinedTags    map[string]map[string]interface{}
	FreeformTags   map[string]string
}

type Change struct {
	Group          string                            `json:"group"`
	OCID           string                            `json:"ocid"`
	Region         string                            `json:"region"`
	DisplayName    string                            `json:"display_name,omitempty"`
	Status         string                            `json:"status"`
	Error          string                            `json:"error,omitempty"`
	BeforeDefined  map[string]map[string]interface{} `json:"before_defined,omitempty"`
	AfterDefined   map[string]map[string]interface{} `json:"after_defined,omitempty"`
	BeforeFreeform map[string]string                 `json:"before_freeform,omitempty"`
	AfterFreeform  map[string]string                 `json:"after_freeform,omitempty"`
}

type ChangeReport struct {
	GeneratedAt time.Time `json:"generated_at"`
	Execute     bool      `json:"execute"`
	Changes     []Change  `json:"changes"`
}
