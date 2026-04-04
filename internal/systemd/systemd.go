package systemd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
)

// Controller wraps systemctl commands, handling rootless (--user) mode.
type Controller struct {
	userMode bool
}

// NewController creates a Controller. If the process is not running as root,
// it automatically uses systemctl --user.
func NewController() *Controller {
	return &Controller{
		userMode: os.Getuid() != 0,
	}
}

// DaemonReload runs systemctl daemon-reload.
func (c *Controller) DaemonReload(ctx context.Context) error {
	slog.Info("running daemon-reload")
	return c.run(ctx, "daemon-reload")
}

// Restart restarts a systemd unit.
func (c *Controller) Restart(ctx context.Context, unit string) error {
	slog.Info("restarting unit", "unit", unit)
	return c.run(ctx, "restart", unit)
}

// Stop stops a systemd unit.
func (c *Controller) Stop(ctx context.Context, unit string) error {
	slog.Info("stopping unit", "unit", unit)
	return c.run(ctx, "stop", unit)
}

func (c *Controller) run(ctx context.Context, args ...string) error {
	if c.userMode {
		args = append([]string{"--user"}, args...)
	}
	cmd := exec.CommandContext(ctx, "systemctl", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %v: %w: %s", args, err, out)
	}
	return nil
}
