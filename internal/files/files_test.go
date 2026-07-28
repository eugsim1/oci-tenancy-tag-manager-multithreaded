package files

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLoadProjectExamples(t *testing.T) {
	config, err := LoadConfig(filepath.Join("..", "..", "config", "tagging.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	groups, err := LoadGroups([]string{filepath.Join("..", "..", "groups", "*.example.yaml")}, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want 2", len(groups))
	}
}

func TestAgentOpenAPIFilesAreValidYAML(t *testing.T) {
	for _, name := range []string{"openapi-read-only.yaml", "openapi-privileged.yaml"} {
		path := filepath.Join("..", "..", "deploy", "agent", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var document yaml.Node
		if err := yaml.Unmarshal(data, &document); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(document.Content) == 0 {
			t.Fatalf("%s is empty", path)
		}
	}
}

func TestLoadConfigRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	data := []byte(`version: 1
unknown: true
auth: {mode: config_file}
tag_namespaces: []
discovery: {}
safety: {}
`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestLoadConfigLoadsSeparateNamespaceDefinitions(t *testing.T) {
	directory := t.TempDir()
	definitionsPath := filepath.Join(directory, "namespaces.yaml")
	if err := os.WriteFile(definitionsPath, []byte(`version: 1
tag_namespaces:
  - name: Governance
    description: test definitions
    tags:
      - name: Environment
        description: environment
        enum_values: [Production, Shared]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(directory, "tagging.yaml")
	if err := os.WriteFile(configPath, []byte(`version: 1
auth: {mode: config_file}
tag_namespaces_file: namespaces.yaml
discovery: {}
safety: {}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Namespaces) != 1 || config.Namespaces[0].Name != "Governance" {
		t.Fatalf("unexpected namespace definitions: %#v", config.Namespaces)
	}
}

func TestLoadConfigRejectsInlineAndSeparateNamespaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tagging.yaml")
	data := []byte(`version: 1
auth: {mode: config_file}
tag_namespaces_file: namespaces.yaml
tag_namespaces:
  - name: Inline
    description: inline definition
    tags:
      - name: Key
        description: key
        enum_values: [value]
discovery: {}
safety: {}
`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected inline/file conflict error")
	}
}

func TestWriteJSONCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.json")
	if err := WriteJSON(path, map[string]string{"ok": "yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
