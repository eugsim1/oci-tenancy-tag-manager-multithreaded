package model

import "testing"

func TestConfigValidate(t *testing.T) {
	config := validTestConfig()
	if err := config.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestConfigValidateRejectsUnsafeOrAmbiguousInput(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"wrong resource query", func(c *Config) { c.Discovery.Query = "query volume resources" }},
		{"duplicate namespace case insensitive", func(c *Config) { c.Namespaces = append(c.Namespaces, c.Namespaces[0]) }},
		{"duplicate enum value", func(c *Config) {
			c.Namespaces[0].Tags[0].EnumValues = []string{"dev", "dev"}
		}},
		{"blank enum value", func(c *Config) { c.Namespaces[0].Tags[0].EnumValues = []string{""} }},
		{"excessive parallelism", func(c *Config) { c.Safety.Parallelism = 33 }},
		{"overlapping regions", func(c *Config) {
			c.Discovery.IncludeRegions = []string{"eu-paris-1"}
			c.Discovery.ExcludeRegions = []string{"EU-PARIS-1"}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := validTestConfig()
			test.mutate(&config)
			if err := config.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestAllowedDefinedValue(t *testing.T) {
	config := validTestConfig()
	if !config.AllowedDefinedValue("servergovernance", "WORKING_ENV", "dev") {
		t.Fatal("expected namespace and key matching to be case insensitive")
	}
	if config.AllowedDefinedValue("ServerGovernance", "working_env", "DEV") {
		t.Fatal("enum values must remain case sensitive")
	}
}

func validTestConfig() Config {
	return Config{
		Version: ConfigVersion,
		Auth:    AuthConfig{Mode: "config_file", Profile: "DEFAULT"},
		Namespaces: []NamespaceSpec{{
			Name:        "ServerGovernance",
			Description: "test",
			Tags: []TagSpec{{
				Name:        "working_env",
				Description: "environment",
				EnumValues:  []string{"dev", "prod"},
			}},
		}},
		Discovery: DiscoveryConfig{
			Query:    "query instance resources where lifecycleState != 'TERMINATED'",
			PageSize: 1000,
		},
		Safety: SafetyConfig{
			Parallelism:     4,
			MaxInstances:    100,
			ConflictRetries: 3,
		},
	}
}
