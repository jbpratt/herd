package quadlet

import (
	"bytes"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// Plan describes what changes need to be made to sync desired state.
type Plan struct {
	Add    []FileOp // files to create or update
	Remove []string // absolute paths to remove
	// HerdDirs lists herd subdirectories that should be removed entirely
	// (when a host unsubscribes from a herd).
	RemoveDirs []string
}

// FileOp represents a file to be written.
type FileOp struct {
	Path    string // absolute destination path
	Content []byte
}

// Changed returns true if the plan has any operations.
func (p *Plan) Changed() bool {
	return len(p.Add) > 0 || len(p.Remove) > 0 || len(p.RemoveDirs) > 0
}

// ChangedUnits returns the systemd unit names affected by this plan.
func (p *Plan) ChangedUnits() []string {
	seen := make(map[string]struct{})
	var units []string

	for _, op := range p.Add {
		unit := unitName(op.Path)
		if unit != "" {
			if _, ok := seen[unit]; !ok {
				seen[unit] = struct{}{}
				units = append(units, unit)
			}
		}
	}
	return units
}

// RemovedUnits returns the systemd unit names that will be removed,
// including units from directories being removed.
func (p *Plan) RemovedUnits() []string {
	seen := make(map[string]struct{})
	var units []string

	for _, path := range p.Remove {
		unit := unitName(path)
		if unit != "" {
			if _, ok := seen[unit]; !ok {
				seen[unit] = struct{}{}
				units = append(units, unit)
			}
		}
	}

	// Walk directories being removed to find quadlet files inside them.
	for _, dir := range p.RemoveDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			unit := unitName(entry.Name())
			if unit != "" {
				if _, ok := seen[unit]; !ok {
					seen[unit] = struct{}{}
					units = append(units, unit)
				}
			}
		}
	}

	return units
}

// unitName converts a quadlet file path to its generated systemd unit name.
// e.g., nginx.container -> nginx.service
func unitName(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := base[:len(base)-len(ext)]

	switch ext {
	case ".container":
		return name + ".service"
	case ".volume":
		return name + "-volume.service"
	case ".network":
		return name + "-network.service"
	case ".pod":
		return name + "-pod.service"
	default:
		return ""
	}
}

// Diff computes the plan to reconcile desired quadlet files (keyed by herd name)
// against what currently exists in quadletDir.
// repoFS is the git repo filesystem, used to read quadlet file contents.
func Diff(repoFS fs.FS, desired map[string][]string, quadletDir string) (*Plan, error) {
	var plan Plan

	// Track which herd subdirectories are desired.
	desiredHerds := make(map[string]struct{}, len(desired))

	for herdName, quadlets := range desired {
		desiredHerds[herdName] = struct{}{}
		herdDir := filepath.Join(quadletDir, herdName)

		// Track desired files in this herd dir.
		desiredFiles := make(map[string]struct{}, len(quadlets))

		for _, q := range quadlets {
			destPath := filepath.Join(herdDir, filepath.Base(q))
			desiredFiles[filepath.Base(q)] = struct{}{}

			content, err := fs.ReadFile(repoFS, q)
			if err != nil {
				return nil, fmt.Errorf("reading quadlet %s: %w", q, err)
			}

			existing, err := os.ReadFile(destPath)
			if err != nil {
				if os.IsNotExist(err) {
					plan.Add = append(plan.Add, FileOp{Path: destPath, Content: content})
					continue
				}
				return nil, fmt.Errorf("reading existing %s: %w", destPath, err)
			}

			if !bytes.Equal(existing, content) {
				plan.Add = append(plan.Add, FileOp{Path: destPath, Content: content})
			}
		}

		// Remove files in this herd dir that aren't in the desired set.
		entries, err := os.ReadDir(herdDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("reading herd dir %s: %w", herdDir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if _, ok := desiredFiles[entry.Name()]; !ok {
				plan.Remove = append(plan.Remove, filepath.Join(herdDir, entry.Name()))
			}
		}
	}

	// Find herd subdirectories that exist but are no longer desired.
	entries, err := os.ReadDir(quadletDir)
	if err != nil {
		if os.IsNotExist(err) {
			return &plan, nil
		}
		return nil, fmt.Errorf("reading quadlet dir %s: %w", quadletDir, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, ok := desiredHerds[entry.Name()]; !ok {
			// Only remove dirs that look like herd dirs (contain quadlet files).
			// Don't remove arbitrary directories we didn't create.
			if looksLikeHerdDir(filepath.Join(quadletDir, entry.Name())) {
				plan.RemoveDirs = append(plan.RemoveDirs, filepath.Join(quadletDir, entry.Name()))
			}
		}
	}

	return &plan, nil
}

// looksLikeHerdDir returns true if the directory contains quadlet files.
func looksLikeHerdDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		switch ext {
		case ".container", ".volume", ".network", ".pod", ".kube", ".image", ".build":
			return true
		}
	}
	return false
}

// Apply executes a plan, writing and removing files.
func Apply(plan *Plan) error {
	// Create directories and write files.
	for _, op := range plan.Add {
		dir := filepath.Dir(op.Path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating directory %s: %w", dir, err)
		}

		// Atomic write: tmp file + rename.
		tmp := op.Path + ".herd.tmp"
		if err := os.WriteFile(tmp, op.Content, 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", tmp, err)
		}
		if err := os.Rename(tmp, op.Path); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("renaming %s to %s: %w", tmp, op.Path, err)
		}
		slog.Info("wrote", "path", op.Path)
	}

	// Remove individual files.
	for _, path := range plan.Remove {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("removing %s: %w", path, err)
		}
		slog.Info("removed", "path", path)
	}

	// Remove herd directories.
	for _, dir := range plan.RemoveDirs {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("removing directory %s: %w", dir, err)
		}
		slog.Info("removed directory", "path", dir)
	}

	return nil
}
