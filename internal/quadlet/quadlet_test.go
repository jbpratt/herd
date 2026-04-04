package quadlet

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestDiff(t *testing.T) {
	repoFS := fstest.MapFS{
		"nginx.container":          &fstest.MapFile{Data: []byte("[Container]\nImage=nginx\n")},
		"nginx.volume":             &fstest.MapFile{Data: []byte("[Volume]\n")},
		"node-exporter.container":  &fstest.MapFile{Data: []byte("[Container]\nImage=prom/node-exporter\n")},
	}

	t.Run("fresh sync creates all files", func(t *testing.T) {
		dir := t.TempDir()
		desired := map[string][]string{
			"web": {"nginx.container", "nginx.volume"},
		}

		plan, err := Diff(repoFS, desired, dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Add) != 2 {
			t.Fatalf("got %d adds, want 2", len(plan.Add))
		}
		if len(plan.Remove) != 0 {
			t.Fatalf("got %d removes, want 0", len(plan.Remove))
		}
	})

	t.Run("no changes when in sync", func(t *testing.T) {
		dir := t.TempDir()
		desired := map[string][]string{
			"web": {"nginx.container"},
		}

		// Pre-populate.
		herdDir := filepath.Join(dir, "web")
		os.MkdirAll(herdDir, 0o755)
		os.WriteFile(filepath.Join(herdDir, "nginx.container"), []byte("[Container]\nImage=nginx\n"), 0o644)

		plan, err := Diff(repoFS, desired, dir)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Changed() {
			t.Fatal("expected no changes")
		}
	})

	t.Run("detects modified file", func(t *testing.T) {
		dir := t.TempDir()
		desired := map[string][]string{
			"web": {"nginx.container"},
		}

		herdDir := filepath.Join(dir, "web")
		os.MkdirAll(herdDir, 0o755)
		os.WriteFile(filepath.Join(herdDir, "nginx.container"), []byte("old content"), 0o644)

		plan, err := Diff(repoFS, desired, dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Add) != 1 {
			t.Fatalf("got %d adds, want 1", len(plan.Add))
		}
	})

	t.Run("removes extra files in herd dir", func(t *testing.T) {
		dir := t.TempDir()
		desired := map[string][]string{
			"web": {"nginx.container"},
		}

		herdDir := filepath.Join(dir, "web")
		os.MkdirAll(herdDir, 0o755)
		os.WriteFile(filepath.Join(herdDir, "nginx.container"), []byte("[Container]\nImage=nginx\n"), 0o644)
		os.WriteFile(filepath.Join(herdDir, "old.container"), []byte("old"), 0o644)

		plan, err := Diff(repoFS, desired, dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Remove) != 1 {
			t.Fatalf("got %d removes, want 1", len(plan.Remove))
		}
	})
}

func TestApply(t *testing.T) {
	dir := t.TempDir()

	plan := &Plan{
		Add: []FileOp{
			{
				Path:    filepath.Join(dir, "web", "nginx.container"),
				Content: []byte("[Container]\nImage=nginx\n"),
			},
		},
	}

	if err := Apply(plan); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filepath.Join(dir, "web", "nginx.container"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "[Container]\nImage=nginx\n" {
		t.Fatalf("unexpected content: %s", content)
	}
}

func TestDiffDetectsStaleHerdDir(t *testing.T) {
	repoFS := fstest.MapFS{
		"nginx.container": &fstest.MapFile{Data: []byte("[Container]\nImage=nginx\n")},
	}

	dir := t.TempDir()
	desired := map[string][]string{
		"web": {"nginx.container"},
	}

	// Pre-populate with a stale herd directory.
	staleDir := filepath.Join(dir, "old-herd")
	os.MkdirAll(staleDir, 0o755)
	os.WriteFile(filepath.Join(staleDir, "stale.container"), []byte("[Container]\nImage=old\n"), 0o644)

	plan, err := Diff(repoFS, desired, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.RemoveDirs) != 1 {
		t.Fatalf("got %d RemoveDirs, want 1", len(plan.RemoveDirs))
	}
	if plan.RemoveDirs[0] != staleDir {
		t.Fatalf("RemoveDirs[0] = %q, want %q", plan.RemoveDirs[0], staleDir)
	}
}

func TestDiffIgnoresNonHerdDirs(t *testing.T) {
	repoFS := fstest.MapFS{
		"nginx.container": &fstest.MapFile{Data: []byte("[Container]\nImage=nginx\n")},
	}

	dir := t.TempDir()
	desired := map[string][]string{
		"web": {"nginx.container"},
	}

	// A directory with non-quadlet files should not be touched.
	safeDir := filepath.Join(dir, "random-stuff")
	os.MkdirAll(safeDir, 0o755)
	os.WriteFile(filepath.Join(safeDir, "notes.txt"), []byte("hello"), 0o644)

	plan, err := Diff(repoFS, desired, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.RemoveDirs) != 0 {
		t.Fatalf("got %d RemoveDirs, want 0 (should not remove non-herd dirs)", len(plan.RemoveDirs))
	}
}

func TestRemovedUnitsWalksRemoveDirs(t *testing.T) {
	dir := t.TempDir()
	herdDir := filepath.Join(dir, "old-herd")
	os.MkdirAll(herdDir, 0o755)
	os.WriteFile(filepath.Join(herdDir, "app.container"), []byte("[Container]\n"), 0o644)
	os.WriteFile(filepath.Join(herdDir, "data.volume"), []byte("[Volume]\n"), 0o644)

	plan := &Plan{
		RemoveDirs: []string{herdDir},
	}

	units := plan.RemovedUnits()
	if len(units) != 2 {
		t.Fatalf("got %d units, want 2", len(units))
	}

	// Verify we got the right unit names (order may vary).
	unitSet := make(map[string]struct{})
	for _, u := range units {
		unitSet[u] = struct{}{}
	}
	if _, ok := unitSet["app.service"]; !ok {
		t.Error("missing app.service")
	}
	if _, ok := unitSet["data-volume.service"]; !ok {
		t.Error("missing data-volume.service")
	}
}

func TestApplyFullPlan(t *testing.T) {
	dir := t.TempDir()

	// Pre-populate a file to be removed and a directory to be removed.
	webDir := filepath.Join(dir, "web")
	os.MkdirAll(webDir, 0o755)
	os.WriteFile(filepath.Join(webDir, "old.container"), []byte("old"), 0o644)

	staleDir := filepath.Join(dir, "stale-herd")
	os.MkdirAll(staleDir, 0o755)
	os.WriteFile(filepath.Join(staleDir, "gone.container"), []byte("gone"), 0o644)

	plan := &Plan{
		Add: []FileOp{
			{Path: filepath.Join(webDir, "nginx.container"), Content: []byte("[Container]\nImage=nginx\n")},
		},
		Remove:     []string{filepath.Join(webDir, "old.container")},
		RemoveDirs: []string{staleDir},
	}

	if err := Apply(plan); err != nil {
		t.Fatal(err)
	}

	// Added file should exist.
	if _, err := os.Stat(filepath.Join(webDir, "nginx.container")); err != nil {
		t.Errorf("added file should exist: %v", err)
	}

	// Removed file should be gone.
	if _, err := os.Stat(filepath.Join(webDir, "old.container")); !os.IsNotExist(err) {
		t.Error("removed file should not exist")
	}

	// Removed directory should be gone.
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Error("removed directory should not exist")
	}
}

func TestDiffMultipleHerds(t *testing.T) {
	repoFS := fstest.MapFS{
		"nginx.container":         &fstest.MapFile{Data: []byte("[Container]\nImage=nginx\n")},
		"postgres.container":      &fstest.MapFile{Data: []byte("[Container]\nImage=postgres\n")},
		"node-exporter.container": &fstest.MapFile{Data: []byte("[Container]\nImage=prom/node-exporter\n")},
	}

	dir := t.TempDir()
	desired := map[string][]string{
		"web": {"nginx.container", "node-exporter.container"},
		"db":  {"postgres.container", "node-exporter.container"},
	}

	plan, err := Diff(repoFS, desired, dir)
	if err != nil {
		t.Fatal(err)
	}

	// Should create 4 files: 2 per herd (same file in different subdirs).
	if len(plan.Add) != 4 {
		t.Fatalf("got %d adds, want 4", len(plan.Add))
	}

	// Verify files land in correct subdirectories.
	paths := make(map[string]struct{})
	for _, op := range plan.Add {
		paths[op.Path] = struct{}{}
	}

	expected := []string{
		filepath.Join(dir, "web", "nginx.container"),
		filepath.Join(dir, "web", "node-exporter.container"),
		filepath.Join(dir, "db", "postgres.container"),
		filepath.Join(dir, "db", "node-exporter.container"),
	}
	for _, p := range expected {
		if _, ok := paths[p]; !ok {
			t.Errorf("missing expected path: %s", p)
		}
	}
}

func TestUnitName(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"nginx.container", "nginx.service"},
		{"pg-data.volume", "pg-data-volume.service"},
		{"web.network", "web-network.service"},
		{"app.pod", "app-pod.service"},
		{"readme.txt", ""},
	}
	for _, tt := range tests {
		got := unitName(tt.path)
		if got != tt.want {
			t.Errorf("unitName(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}
