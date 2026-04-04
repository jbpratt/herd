package sync

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// noopReloader records calls without touching systemd.
type noopReloader struct {
	reloads  int
	restarts []string
	stops    []string
}

func (n *noopReloader) DaemonReload(_ context.Context) error {
	n.reloads++
	return nil
}

func (n *noopReloader) Restart(_ context.Context, unit string) error {
	n.restarts = append(n.restarts, unit)
	return nil
}

func (n *noopReloader) Stop(_ context.Context, unit string) error {
	n.stops = append(n.stops, unit)
	return nil
}

// initTestRepo creates a git repo with quadlet files and a herd manifest,
// returning the repo path. The repo is non-bare so go-git can clone from it.
func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}

	// Write quadlet files.
	writeFile(t, dir, "nginx.container", "[Container]\nImage=docker.io/nginx:latest\n")
	writeFile(t, dir, "nginx.volume", "[Volume]\n")
	writeFile(t, dir, "herds/web.yaml", `apiVersion: v1alpha1
kind: Herd
name: web-stack
quadlets:
  - nginx.container
  - nginx.volume
`)

	wt.Add("nginx.container")
	wt.Add("nginx.volume")
	wt.Add("herds/web.yaml")

	_, err = wt.Commit("initial", &git.CommitOptions{
		Author: &object.Signature{
			Name:  "test",
			Email: "test@test.com",
			When:  time.Now(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func writeFile(t *testing.T, base, name, content string) {
	t.Helper()
	path := filepath.Join(base, name)
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileInitialSync(t *testing.T) {
	repoDir := initTestRepo(t)
	quadletDir := t.TempDir()
	dataDir := t.TempDir()

	// Override dataDir so we don't write to /var/lib/herd or ~/.local/share/herd.
	origDataDir := dataDirFunc
	dataDirFunc = func() (string, error) { return dataDir, nil }
	defer func() { dataDirFunc = origDataDir }()

	ctl := &noopReloader{}
	r := New(Config{
		RepoURL:    repoDir,
		Branch:     "master",
		Herds:      []string{"web-stack"},
		QuadletDir: quadletDir,
		Once:       true,
		Reloader:   ctl,
	})

	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Verify files landed in the correct subdirectory.
	content, err := os.ReadFile(filepath.Join(quadletDir, "web-stack", "nginx.container"))
	if err != nil {
		t.Fatalf("nginx.container not synced: %v", err)
	}
	if string(content) != "[Container]\nImage=docker.io/nginx:latest\n" {
		t.Fatalf("unexpected content: %s", content)
	}

	if _, err := os.Stat(filepath.Join(quadletDir, "web-stack", "nginx.volume")); err != nil {
		t.Fatalf("nginx.volume not synced: %v", err)
	}

	// Verify systemd was called.
	if ctl.reloads != 1 {
		t.Fatalf("got %d reloads, want 1", ctl.reloads)
	}
	if len(ctl.restarts) != 2 {
		t.Fatalf("got %d restarts, want 2", len(ctl.restarts))
	}
}

func TestReconcileDetectsUpdate(t *testing.T) {
	repoDir := initTestRepo(t)
	quadletDir := t.TempDir()
	dataDir := t.TempDir()

	origDataDir := dataDirFunc
	dataDirFunc = func() (string, error) { return dataDir, nil }
	defer func() { dataDirFunc = origDataDir }()

	ctl := &noopReloader{}
	r := New(Config{
		RepoURL:    repoDir,
		Branch:     "master",
		Herds:      []string{"web-stack"},
		QuadletDir: quadletDir,
		Once:       true,
		Reloader:   ctl,
	})

	// First sync.
	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Modify a file in the source repo.
	newContent := "[Container]\nImage=docker.io/nginx:alpine\n"
	os.WriteFile(filepath.Join(repoDir, "nginx.container"), []byte(newContent), 0o644)

	sourceRepo, _ := git.PlainOpen(repoDir)
	wt, _ := sourceRepo.Worktree()
	wt.Add("nginx.container")
	wt.Commit("update nginx", &git.CommitOptions{
		Author: &object.Signature{
			Name:  "test",
			Email: "test@test.com",
			When:  time.Now(),
		},
	})

	// Reset counters.
	*ctl = noopReloader{}

	// Second sync — should detect the update.
	if err := r.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	content, _ := os.ReadFile(filepath.Join(quadletDir, "web-stack", "nginx.container"))
	if string(content) != newContent {
		t.Fatalf("expected updated content, got: %s", content)
	}

	if ctl.reloads != 1 {
		t.Fatalf("got %d reloads, want 1", ctl.reloads)
	}
}

func TestReconcileNoChanges(t *testing.T) {
	repoDir := initTestRepo(t)
	quadletDir := t.TempDir()
	dataDir := t.TempDir()

	origDataDir := dataDirFunc
	dataDirFunc = func() (string, error) { return dataDir, nil }
	defer func() { dataDirFunc = origDataDir }()

	ctl := &noopReloader{}
	r := New(Config{
		RepoURL:    repoDir,
		Branch:     "master",
		Herds:      []string{"web-stack"},
		QuadletDir: quadletDir,
		Once:       true,
		Reloader:   ctl,
	})

	// First sync.
	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Reset counters.
	*ctl = noopReloader{}

	// Second sync — no changes.
	if err := r.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Should not have called systemctl at all.
	if ctl.reloads != 0 {
		t.Fatalf("got %d reloads, want 0 (no changes)", ctl.reloads)
	}
	if len(ctl.restarts) != 0 {
		t.Fatalf("got %d restarts, want 0 (no changes)", len(ctl.restarts))
	}
}
