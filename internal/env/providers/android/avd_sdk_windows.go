package android

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var batchArg = regexp.MustCompile(`^[a-zA-Z0-9_.;=-]+$`)

func androidSDKCommand(ctx context.Context, path string, args ...string) (*exec.Cmd, error) {
	cmdExe := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if !filepath.IsAbs(cmdExe) || strings.ContainsAny(path, `"%!&|<>^()`) {
		return nil, errors.New("Android SDK path contains characters unsupported by the Windows SDK scripts")
	}
	line := `"` + cmdExe + `" /d /v:off /s /c ""` + path + `"`
	for _, arg := range args {
		if !batchArg.MatchString(arg) {
			return nil, errors.New("invalid Android SDK argument")
		}
		line += ` "` + arg + `"`
	}
	cmd := exec.CommandContext(ctx, cmdExe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line + `"`, HideWindow: true}
	return cmd, nil
}
