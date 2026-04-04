package sync

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/jbpratt/herd/internal/manifest"
	"github.com/jbpratt/herd/internal/quadlet"
	"github.com/jbpratt/herd/internal/systemd"
)

// Reloader abstracts systemd operations for testability.
type Reloader interface {
	DaemonReload(ctx context.Context) error
	Restart(ctx context.Context, unit string) error
	Stop(ctx context.Context, unit string) error
}

// Config holds the configuration for a sync run.
type Config struct {
	RepoURL    string
	Branch     string
	Herds      []string
	QuadletDir string
	Interval   time.Duration
	Once       bool
	DryRun     bool
	Auth       transport.AuthMethod
	Reloader   Reloader // optional; defaults to systemd.NewController()
}

// Runner executes the sync reconciliation loop.
type Runner struct {
	cfg  Config
	ctl  Reloader
	repo *git.Repository
}

// New creates a new Runner.
func New(cfg Config) *Runner {
	ctl := cfg.Reloader
	if ctl == nil {
		ctl = systemd.NewController()
	}
	return &Runner{
		cfg: cfg,
		ctl: ctl,
	}
}

// Run starts the reconciliation loop. If Once is true, it runs a single
// iteration and returns.
func (r *Runner) Run(ctx context.Context) error {
	if err := r.cloneOrOpen(ctx); err != nil {
		return err
	}

	if r.cfg.Once {
		return r.reconcile(ctx)
	}

	ticker := time.NewTicker(r.cfg.Interval)
	defer ticker.Stop()

	// Run immediately on start.
	if err := r.reconcile(ctx); err != nil {
		slog.Error("reconcile failed", "err", err)
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := r.reconcile(ctx); err != nil {
				slog.Error("reconcile failed", "err", err)
			}
		}
	}
}

func (r *Runner) cloneOrOpen(ctx context.Context) error {
	dataDir, err := dataDirFunc()
	if err != nil {
		return err
	}

	repo, err := git.PlainOpen(dataDir)
	if err == nil {
		r.repo = repo
		return nil
	}

	slog.Info("cloning repo", "url", r.cfg.RepoURL, "dir", dataDir)
	repo, err = git.PlainCloneContext(ctx, dataDir, false, &git.CloneOptions{
		URL:           r.cfg.RepoURL,
		ReferenceName: plumbing.NewBranchReferenceName(r.cfg.Branch),
		SingleBranch:  true,
		Depth:         1,
		Auth:          r.cfg.Auth,
	})
	if err != nil {
		return fmt.Errorf("cloning repo: %w", err)
	}
	r.repo = repo
	return nil
}

func (r *Runner) reconcile(ctx context.Context) error {
	wt, err := r.repo.Worktree()
	if err != nil {
		return fmt.Errorf("getting worktree: %w", err)
	}

	err = wt.PullContext(ctx, &git.PullOptions{
		RemoteName:    "origin",
		ReferenceName: plumbing.NewBranchReferenceName(r.cfg.Branch),
		SingleBranch:  true,
		Depth:         1,
		Auth:          r.cfg.Auth,
		Force:         true,
	})
	if err != nil && err != git.NoErrAlreadyUpToDate {
		return fmt.Errorf("pulling repo: %w", err)
	}

	head, err := r.repo.Head()
	if err != nil {
		return fmt.Errorf("getting HEAD: %w", err)
	}
	slog.Info("repo at", "commit", head.Hash().String()[:12])

	repoFS, err := repoFS(wt)
	if err != nil {
		return fmt.Errorf("getting repo filesystem: %w", err)
	}

	herds, err := manifest.Load(repoFS, r.cfg.Herds)
	if err != nil {
		return fmt.Errorf("loading manifests: %w", err)
	}

	desired := manifest.CollectQuadlets(herds)

	plan, err := quadlet.Diff(repoFS, desired, r.cfg.QuadletDir)
	if err != nil {
		return fmt.Errorf("computing diff: %w", err)
	}

	if !plan.Changed() {
		slog.Info("in sync")
		return nil
	}

	if r.cfg.DryRun {
		printPlan(plan)
		return nil
	}

	// Stop units that are being removed before removing files.
	for _, unit := range plan.RemovedUnits() {
		if err := r.ctl.Stop(ctx, unit); err != nil {
			slog.Warn("failed to stop unit", "unit", unit, "err", err)
		}
	}

	if err := quadlet.Apply(plan); err != nil {
		return fmt.Errorf("applying changes: %w", err)
	}

	if err := r.ctl.DaemonReload(ctx); err != nil {
		return fmt.Errorf("daemon-reload: %w", err)
	}

	for _, unit := range plan.ChangedUnits() {
		if err := r.ctl.Restart(ctx, unit); err != nil {
			slog.Warn("failed to restart unit", "unit", unit, "err", err)
		}
	}

	slog.Info("sync complete",
		"added", len(plan.Add),
		"removed", len(plan.Remove)+len(plan.RemoveDirs),
	)
	return nil
}

func printPlan(plan *quadlet.Plan) {
	for _, op := range plan.Add {
		fmt.Printf("+ %s\n", op.Path)
	}
	for _, path := range plan.Remove {
		fmt.Printf("- %s\n", path)
	}
	for _, dir := range plan.RemoveDirs {
		fmt.Printf("- %s/ (directory)\n", dir)
	}
}

// repoFS returns an fs.FS rooted at the worktree.
func repoFS(wt *git.Worktree) (fs.FS, error) {
	root := wt.Filesystem.Root()
	return os.DirFS(root), nil
}

// dataDirFunc returns the directory where herd stores its cloned repo.
// It's a variable so tests can override it.
var dataDirFunc = defaultDataDir

func defaultDataDir() (string, error) {
	if os.Getuid() == 0 {
		dir := "/var/lib/herd/repo"
		return dir, os.MkdirAll(dir, 0o755)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := home + "/.local/share/herd/repo"
	return dir, os.MkdirAll(dir, 0o755)
}
