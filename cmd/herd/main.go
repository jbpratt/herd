package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/jbpratt/herd/internal/sync"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "sync":
		if err := runSync(os.Args[2:]); err != nil {
			slog.Error("fatal", "err", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		usage()
		os.Exit(1)
	}
}

func runSync(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)

	var (
		repo        = fs.String("repo", "", "git repo URL (required)")
		herds       = fs.String("herds", "", "comma-separated herd names to subscribe to (required)")
		interval    = fs.Duration("interval", 30*time.Second, "poll interval")
		once        = fs.Bool("once", false, "run once and exit")
		dryRun      = fs.Bool("dry-run", false, "show what would change without applying")
		branch      = fs.String("branch", "main", "git branch")
		quadletDir  = fs.String("quadlet-dir", defaultQuadletDir(), "target directory for quadlet files")
		sshKey      = fs.String("ssh-key", "", "path to SSH private key for git auth")
		gitUsername = fs.String("git-username", "", "username for HTTPS git auth")
		gitPassword = fs.String("git-password", "", "password or token for HTTPS git auth")
	)

	fs.Parse(args)

	if *repo == "" {
		return fmt.Errorf("--repo is required")
	}
	if *herds == "" {
		return fmt.Errorf("--herds is required")
	}

	herdList := strings.Split(*herds, ",")
	for i := range herdList {
		herdList[i] = strings.TrimSpace(herdList[i])
	}

	auth, err := buildAuth(*sshKey, *gitUsername, *gitPassword)
	if err != nil {
		return fmt.Errorf("configuring git auth: %w", err)
	}

	cfg := sync.Config{
		RepoURL:    *repo,
		Branch:     *branch,
		Herds:      herdList,
		QuadletDir: *quadletDir,
		Interval:   *interval,
		Once:       *once,
		DryRun:     *dryRun,
		Auth:       auth,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	return sync.New(cfg).Run(ctx)
}

func defaultQuadletDir() string {
	if os.Getuid() == 0 {
		return "/etc/containers/systemd"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "/etc/containers/systemd"
	}
	return home + "/.config/containers/systemd"
}

func buildAuth(sshKeyPath, username, password string) (transport.AuthMethod, error) {
	if sshKeyPath != "" {
		keys, err := ssh.NewPublicKeysFromFile("git", sshKeyPath, "")
		if err != nil {
			return nil, fmt.Errorf("loading SSH key %s: %w", sshKeyPath, err)
		}
		return keys, nil
	}
	if username != "" || password != "" {
		return &http.BasicAuth{
			Username: username,
			Password: password,
		}, nil
	}
	return nil, nil
}

func usage() {
	fmt.Fprintf(os.Stderr, `herd - GitOps for Quadlets

Usage:
  herd sync [flags]

Flags:
  --repo URL          git repo URL (required)
  --herds name,name   comma-separated herd names to subscribe to (required)
  --interval 30s      poll interval (default 30s)
  --once              run once and exit
  --dry-run           show what would change without applying
  --branch main       git branch (default main)
  --quadlet-dir PATH  target directory for quadlet files
  --ssh-key PATH      path to SSH private key for git auth
  --git-username STR  username for HTTPS git auth
  --git-password STR  password or token for HTTPS git auth
`)
}
