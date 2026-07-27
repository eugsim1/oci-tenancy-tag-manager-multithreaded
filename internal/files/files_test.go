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

func TestWriteJSONCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.json")
	if err := WriteJSON(path, map[string]string{"ok": "yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
