//go:build windows

package node

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func execCommand(argv []string) (*exec.Cmd, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	if !strings.EqualFold(argv[0], "npx") || cmd.Err != nil || !strings.EqualFold(filepath.Ext(cmd.Path), ".cmd") {
		return cmd, nil
	}
	// The Windows npm shim is a batch file. Launch its JavaScript entry with
	// Node directly so registry arguments go through CreateProcess unchanged.
	dir := filepath.Dir(cmd.Path)
	entry := filepath.Join(dir, "node_modules", "npm", "bin", "npx-cli.js")
	if _, err := os.Stat(entry); err != nil {
		return nil, fmt.Errorf("locate npm's npx entry: %w", err)
	}
	node := filepath.Join(dir, "node.exe")
	if _, err := os.Stat(node); err != nil {
		node = "node.exe"
	}
	return exec.Command(node, append([]string{entry}, argv[1:]...)...), nil
}

func startExec(cmd *exec.Cmd, tty bool, cols, rows int) (execProc, error) {
	if tty && supportsPTY() {
		return startConPTY(cmd, cols, rows)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return startPipes(cmd)
}

func killTree(cmd *exec.Cmd) {
	if cmd.Process != nil {
		// taskkill /T terminates the child tree spawned by the shell.
		exec.Command("taskkill", "/T", "/F", "/PID", itoa(cmd.Process.Pid)).Run()
		cmd.Process.Kill()
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
