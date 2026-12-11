//go:build darwin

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
	"strings"
	"testing"
	"time"

	"github.com/agentos/agentos/internal/desktop/screen"
	"github.com/gorilla/websocket"
)

func TestIOSSimulatorAPI(t *testing.T) {
	dir := t.TempDir()
	framePath := filepath.Join(dir, "frame.png")
	f, err := os.Create(framePath)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 1206, 2622)))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	stateFile := filepath.Join(dir, "state")
	if err := os.WriteFile(stateFile, []byte("Shutdown"), 0o600); err != nil {
		t.Fatal(err)
	}

	const fakeXcrun = `#!/bin/sh
set -eu
[ "$1" = "simctl" ] || exit 2
shift
case "$1" in
  list)
    if [ "$2" = "runtimes" ]; then
      echo '{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-5","name":"iOS 26.5","version":"26.5","isAvailable":true}]}'
    else
      st=$(cat "$AGENTOS_TEST_SIM/state")
      printf '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-26-5":[{"udid":"AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE","name":"iPhone 17","state":"%s","isAvailable":true,"deviceTypeIdentifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-17"}]}}\n' "$st"
    fi
    ;;
  boot)
    printf 'Booted' > "$AGENTOS_TEST_SIM/state"
    ;;
  bootstatus)
    ;;
  shutdown)
    printf 'Shutdown' > "$AGENTOS_TEST_SIM/state"
    ;;
  io)
    # simctl io <udid> screenshot --type=png <outpath>
    cp "$AGENTOS_TEST_SIM/frame.png" "$5"
    ;;
  *)
    exit 2
    ;;
esac
`
	const fakeIDB = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$AGENTOS_TEST_SIM/idb.log"
`
	if err := os.WriteFile(filepath.Join(dir, "xcrun"), []byte(fakeXcrun), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "idb"), []byte(fakeIDB), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AGENTOS_TEST_SIM", dir)

	h := newEnvHarness(t)

	// Presets should report iossim-iphone as available.
	var presets []presetView
	if code := h.do("GET", "/env-presets?refresh=1", nil, &presets); code != http.StatusOK {
		t.Fatalf("GET /env-presets = %d", code)
	}
	foundPreset := false
	for _, p := range presets {
		if p.ID == "iossim-iphone" {
			foundPreset = true
			if !p.Available {
				t.Fatalf("expected iossim-iphone available, reason=%q", p.Reason)
			}
		}
	}
	if !foundPreset {
		t.Fatal("missing iossim-iphone preset")
	}

	// Test provider endpoint.
	if code := h.do("POST", "/providers/iossim/test", map[string]any{"config": map[string]any{"device_family": "iphone"}}, nil); code != http.StatusOK {
		t.Fatalf("iossim provider test failed: %d", code)
	}

	// One-click create via preset (auto-selects and boots the simulator).
	var e envView
	if code := h.do("POST", "/envs", map[string]any{"preset": "iossim-iphone"}, &e); code != http.StatusCreated {
		t.Fatalf("create iossim env failed: %d", code)
	}
	if !slices.Contains(e.Capabilities, "desktop.screen") || !slices.Contains(e.Capabilities, "lifecycle") {
		t.Fatalf("unexpected iossim capabilities: %v", e.Capabilities)
	}

	path := "/envs/" + e.ID
	waitFor := func(check func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
			if check() {
				return
			}
		}
		t.Fatal("iOS Simulator did not reach expected state")
	}
	isState := func(state string) func() bool {
		return func() bool { return h.do("GET", path, nil, &e) == http.StatusOK && e.Status.State == state }
	}
	waitFor(isState("running"))

	// Screenshot endpoint returns PNG.
	resp := h.req("GET", path+"/screenshot", nil)
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("iossim screenshot status %d: %v", resp.StatusCode, err)
	}
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}

	// WebSocket screen stream: hello -> JPEG frame -> tap injected via idb.
	ws := h.wsDial(path + "/desktop?kind=screen")
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var hello screen.Hello
	if err := ws.ReadJSON(&hello); err != nil || hello.Type != "hello" || hello.Width != 1206 || hello.Height != 2622 {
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
		if err := ws.WriteJSON(map[string]any{"type": "mouse", "action": action, "x": 600, "y": 900}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "idb.log"))
		return strings.Contains(string(b), "ui tap --udid AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE 200 300")
	})
	_ = ws.Close()

	// Lifecycle stop & start.
	if code := h.do("POST", path+"/stop", nil, nil); code != http.StatusOK {
		t.Fatalf("stop failed: %d", code)
	}
	waitFor(isState("stopped"))
	if code := h.do("POST", path+"/start", nil, nil); code != http.StatusOK {
		t.Fatalf("start failed: %d", code)
	}
	waitFor(isState("running"))

	// Delete detaches cleanly without removing the simulator.
	if code := h.do("DELETE", path+"?purge=1", nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete failed: %d", code)
	}
}
