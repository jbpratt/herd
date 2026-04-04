package manifest

import (
	"fmt"
	"io/fs"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Herd represents a single herd manifest declaring a named bundle of quadlet files.
type Herd struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Name       string   `yaml:"name"`
	Quadlets   []string `yaml:"quadlets"`
}

// Load reads all herd manifests from a herds/ directory within the given filesystem
// and returns only those matching the requested herd names.
func Load(root fs.FS, herds []string) ([]Herd, error) {
	want := make(map[string]struct{}, len(herds))
	for _, h := range herds {
		want[h] = struct{}{}
	}

	var matched []Herd
	herdsDir := "herds"

	entries, err := fs.ReadDir(root, herdsDir)
	if err != nil {
		return nil, fmt.Errorf("reading herds directory: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := filepath.Ext(entry.Name())
		if ext != ".yaml" && ext != ".yml" {
			continue
		}

		data, err := fs.ReadFile(root, filepath.Join(herdsDir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", entry.Name(), err)
		}

		var h Herd
		if err := yaml.Unmarshal(data, &h); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", entry.Name(), err)
		}

		if h.Kind != "Herd" {
			return nil, fmt.Errorf("%s: expected kind Herd, got %q", entry.Name(), h.Kind)
		}

		if _, ok := want[h.Name]; ok {
			matched = append(matched, h)
		}
	}

	// Check for herds that were requested but not found.
	found := make(map[string]struct{}, len(matched))
	for _, h := range matched {
		found[h.Name] = struct{}{}
	}
	for _, h := range herds {
		if _, ok := found[h]; !ok {
			return nil, fmt.Errorf("herd %q not found in manifests", h)
		}
	}

	return matched, nil
}

// CollectQuadlets returns the deduplicated union of quadlet file paths
// across all provided herds, keyed by herd name for subdirectory placement.
func CollectQuadlets(herds []Herd) map[string][]string {
	result := make(map[string][]string, len(herds))
	for _, h := range herds {
		result[h.Name] = h.Quadlets
	}
	return result
}
