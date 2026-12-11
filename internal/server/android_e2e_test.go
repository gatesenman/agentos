//go:build !windows

package server_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/agentos/agentos/internal/desktop/screen"
	"github.com/gorilla/websocket"
)

func TestAndroidDeviceAPI(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "frame.png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 16, 32)))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	const adb = `#!/bin/sh
set -eu
[ "$1" = "-s" ] && [ "$2" = "emulator-5554" ] || { echo 'device not found' >&2; exit 1; }
if [ -f "$AGENTOS_TEST_ADB/device-offline" ]; then
  echo 'device offline' >&2
  exit 1
fi
case "$3 $4" in
  'exec-out screencap') cat "$AGENTOS_TEST_ADB/frame.png" ;;
  'shell getprop') echo 16 ;;
  'shell input') shift 4; printf '%s\n' "$*" >> "$AGENTOS_TEST_ADB/input" ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AGENTOS_TEST_ADB", dir)
	h := newEnvHarness(t)

	cfg := map[string]string{"serial": "emulator-5554"}
	bad := map[string]string{"serial": "unavailable-device"}
	if code := h.do("POST", "/providers/android/test", map[string]any{"config": bad}, nil); code < 400 {
		t.Fatalf("device test accepted missing serial: %d", code)
	}
	if code := h.do("POST", "/providers/android/test", map[string]any{"config": cfg}, nil); code != http.StatusOK {
		t.Fatalf("device test failed: %d", code)
	}
	var e envView
	if code := h.do("POST", "/envs", map[string]any{"preset": "android-adb", "config": cfg}, &e); code != http.StatusCreated {
		t.Fatalf("attach failed: %d", code)
	}
	if !slices.Contains(e.Capabilities, "desktop.screen") || slices.Contains(e.Capabilities, "lifecycle") {
		t.Fatalf("wrong Android capabilities: %v", e.Capabilities)
	}
	path := "/envs/" + e.ID
	waitFor := func(check func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
			if check() {
				return
			}
		}
		t.Fatal("Android device did not reach expected state")
	}
	isState := func(state string) func() bool {
		return func() bool { return h.do("GET", path, nil, &e) == http.StatusOK && e.Status.State == state }
	}
	waitFor(isState("running"))
	resp := h.req("GET", path+"/screenshot", nil)
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("Android screenshot status %d: %v", resp.StatusCode, err)
	}
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}

	ws := h.wsDial(path + "/desktop?kind=screen")
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var hello screen.Hello
	if err := ws.ReadJSON(&hello); err != nil || hello.Type != "hello" || hello.Height != 32 {
		t.Fatalf("unexpected screen hello: %+v %v", hello, err)
	}
	mt, data, err := ws.ReadMessage()
	if err != nil || mt != websocket.BinaryMessage {
		t.Fatalf("unexpected screen frame type %d: %v", mt, err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"down", "up"} {
		if err := ws.WriteJSON(map[string]any{"type": "mouse", "action": action, "x": 4, "y": 9}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "input"))
		return string(b) == "tap 4 9\n"
	})
	_ = ws.Close()

	offline := filepath.Join(dir, "device-offline")
	if err := os.WriteFile(offline, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(isState("stopped"))
	if err := os.Remove(offline); err != nil {
		t.Fatal(err)
	}
	waitFor(isState("running"))
	if code := h.do("DELETE", path+"?purge=1", nil, nil); code != http.StatusNoContent {
		t.Fatalf("detach failed: %d", code)
	}
	if code := h.do("POST", "/providers/android/test", map[string]any{"config": cfg}, nil); code != http.StatusOK {
		t.Fatalf("detaching affected the device: %d", code)
	}
}
