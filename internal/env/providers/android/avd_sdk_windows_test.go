//go:build windows

package android

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsAndroidSDKCommand(t *testing.T) {
	const arg = "system-images;android-36;google_apis;x86_64"
	path := filepath.Join(t.TempDir(), "android sdk tool.bat")
	if err := os.WriteFile(path, []byte("@echo off\r\necho %~1\r\necho %~2\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd, err := androidSDKCommand(context.Background(), path, "--install", arg)
	if err != nil {
		t.Fatal(err)
	}
	out, err := runSDKCommand(cmd, nil, "")
	if err != nil || strings.Join(strings.Fields(out), " ") != "--install "+arg {
		t.Fatalf("Windows SDK wrapper output %q: %v", out, err)
	}
}
