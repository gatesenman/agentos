//go:build !windows

package android

import (
	"context"
	"os/exec"
)

func androidSDKCommand(ctx context.Context, path string, args ...string) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, path, args...), nil
}
