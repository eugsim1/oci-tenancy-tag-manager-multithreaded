package files

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"example.com/oci-tenancy-tag-manager/internal/model"
	"gopkg.in/yaml.v3"
)

func LoadConfig(path string) (model.Config, error) {
	var config model.Config
	if err := decodeYAML(path, &config); err != nil {
		return config, err
	}
	if config.NamespacesFile != "" {
		if len(config.Namespaces) != 0 {
			return config, fmt.Errorf("%s: use either tag_namespaces or tag_namespaces_file, not both", path)
		}
		namespacePath := config.NamespacesFile
		if !filepath.IsAbs(namespacePath) {
			namespacePath = filepath.Join(filepath.Dir(path), namespacePath)
		}
		var definitions struct {
			Version    int                   `yaml:"version"`
			Namespaces []model.NamespaceSpec `yaml:"tag_namespaces"`
		}
		if err := decodeYAML(namespacePath, &definitions); err != nil {
			return config, err
		}
		if definitions.Version != 1 {
			return config, fmt.Errorf("%s: unsupported namespace definitions version %d; expected 1", namespacePath, definitions.Version)
		}
		config.Namespaces = definitions.Namespaces
	}
	config.SetDefaults()
	if err := config.Validate(); err != nil {
		return config, fmt.Errorf("%s: %w", path, err)
	}
	return config, nil
}

func LoadGroups(patterns []string, config model.Config) ([]model.Group, error) {
	pathSet := map[string]struct{}{}
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid group glob %q: %w", pattern, err)
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("group glob %q matched no files", pattern)
		}
		for _, match := range matches {
			pathSet[match] = struct{}{}
		}
	}

	paths := make([]string, 0, len(pathSet))
	for path := range pathSet {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	groups := make([]model.Group, 0, len(paths))
	seenInstances := map[string]string{}
	for _, path := range paths {
		var group model.Group
		if err := decodeYAML(path, &group); err != nil {
			return nil, err
		}
		group.Source = path
		if err := group.Validate(config); err != nil {
			return nil, err
		}
		for _, instance := range group.Instances {
			if previous, found := seenInstances[instance.OCID]; found {
				return nil, fmt.Errorf("instance %s appears in both %s and %s", instance.OCID, previous, path)
			}
			seenInstances[instance.OCID] = path
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func WriteYAML(path string, value any) error {
	data, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal YAML: %w", err)
	}
	return writeAtomic(path, data)
}

func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal JSON: %w", err)
	}
	data = append(data, '\n')
	return writeAtomic(path, data)
}

func decodeYAML(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return fmt.Errorf("create directory %s: %w", directory, err)
	}
	temp, err := os.CreateTemp(directory, ".ocitag-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("set temporary file permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
