package iossim

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentos/agentos/internal/desktop/screen"
	"github.com/agentos/agentos/internal/env"
)

const sampleDevicesJSON = `{
  "devices": {
    "com.apple.CoreSimulator.SimRuntime.iOS-26-5": [
      {
        "udid": "11111111-1111-1111-1111-111111111111",
        "name": "iPhone 17",
        "state": "Booted",
        "isAvailable": true,
        "deviceTypeIdentifier": "com.apple.CoreSimulator.SimDeviceType.iPhone-17"
      },
      {
        "udid": "22222222-2222-2222-2222-222222222222",
        "name": "iPad Pro 13-inch (M5)",
        "state": "Shutdown",
        "isAvailable": true,
        "deviceTypeIdentifier": "com.apple.CoreSimulator.SimDeviceType.iPad-Pro-13-inch-M5-8GB"
      }
    ],
    "com.apple.CoreSimulator.SimRuntime.iOS-27-0": [
      {
        "udid": "33333333-3333-3333-3333-333333333333",
        "name": "iPhone 18 Pro",
        "state": "Shutdown",
        "isAvailable": true,
        "deviceTypeIdentifier": "com.apple.CoreSimulator.SimDeviceType.iPhone-18-Pro"
      },
      {
        "udid": "44444444-4444-4444-4444-444444444444",
        "name": "iPad Air 11-inch (M4)",
        "state": "Shutdown",
        "isAvailable": true,
        "deviceTypeIdentifier": "com.apple.CoreSimulator.SimDeviceType.iPad-Air-11-inch-M4"
      }
    ]
  }
}`

func TestParseConfig(t *testing.T) {
	cfg, err := parseConfig(json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("empty config should default to iphone: %v", err)
	}
	if cfg.DeviceFamily != "iphone" || !cfg.autoBoot() {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if _, err := parseConfig(json.RawMessage(`{"udid":"not-a-uuid"}`)); err == nil {
		t.Fatal("expected error for invalid udid")
	}
	if _, err := parseConfig(json.RawMessage(`{"device_family":"watch"}`)); err == nil {
		t.Fatal("expected error for invalid device_family")
	}
	cfg, err = parseConfig(json.RawMessage(`{"udid":"11111111-1111-1111-1111-111111111111","auto_boot":false}`))
	if err != nil || cfg.autoBoot() {
		t.Fatalf("unexpected explicit config: %+v %v", cfg, err)
	}
}

func TestResolveDeviceSelection(t *testing.T) {
	runner := func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(sampleDevicesJSON), nil
	}
	// iPhone prefers already-Booted iPhone 17 even though iOS 27.0 has a newer Shutdown iPhone.
	dev, err := resolveDevice(context.Background(), runner, config{DeviceFamily: "iphone"})
	if err != nil {
		t.Fatal(err)
	}
	if dev.UDID != "11111111-1111-1111-1111-111111111111" || dev.RuntimeName != "iOS 26.5" {
		t.Fatalf("unexpected iphone selection: %+v", dev)
	}
	// iPad has none booted -> picks newest runtime (iOS 27.0).
	dev, err = resolveDevice(context.Background(), runner, config{DeviceFamily: "ipad"})
	if err != nil {
		t.Fatal(err)
	}
	if dev.UDID != "44444444-4444-4444-4444-444444444444" || dev.RuntimeName != "iOS 27.0" {
		t.Fatalf("unexpected ipad selection: %+v", dev)
	}
	// Runtime filter selects iOS 26.5 iPad.
	dev, err = resolveDevice(context.Background(), runner, config{DeviceFamily: "ipad", Runtime: "iOS 26.5"})
	if err != nil {
		t.Fatal(err)
	}
	if dev.UDID != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("unexpected runtime-filtered ipad: %+v", dev)
	}
	// Explicit UDID matches directly.
	dev, err = resolveDevice(context.Background(), runner, config{UDID: "33333333-3333-3333-3333-333333333333"})
	if err != nil || dev.Name != "iPhone 18 Pro" {
		t.Fatalf("unexpected explicit udid selection: %+v %v", dev, err)
	}
}

func TestAvailableNonDarwin(t *testing.T) {
	prev := hostGOOS
	hostGOOS = func() string { return "windows" }
	defer func() { hostGOOS = prev }()
	ok, reason := Available()
	if ok || !strings.Contains(reason, "macOS") {
		t.Fatalf("expected unavailable on non-macOS, got ok=%v reason=%q", ok, reason)
	}
}

func TestDeviceStatusAndLifecycle(t *testing.T) {
	var mu sync.Mutex
	state := "Shutdown"
	var calls []string
	runner := func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, strings.Join(args, " "))
		switch {
		case len(args) >= 3 && args[0] == "simctl" && args[1] == "list":
			j := strings.Replace(sampleDevicesJSON, `"state": "Shutdown"`, `"state": "`+state+`"`, 1)
			return []byte(j), nil
		case len(args) >= 3 && args[0] == "simctl" && args[1] == "boot":
			state = "Booted"
			return nil, nil
		case len(args) >= 3 && args[0] == "simctl" && args[1] == "bootstatus":
			return nil, nil
		case len(args) >= 3 && args[0] == "simctl" && args[1] == "shutdown":
			state = "Shutdown"
			return nil, nil
		}
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &device{udid: "22222222-2222-2222-2222-222222222222", command: runner, lifetime: ctx, close: cancel}
	defer d.Close()

	st, err := d.Status(context.Background())
	if err != nil || st.State != env.StateStopped {
		t.Fatalf("expected stopped, got %+v %v", st, err)
	}
	if err := d.Start(context.Background()); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	st, err = d.Status(context.Background())
	if err != nil || st.State != env.StateRunning {
		t.Fatalf("expected running after start, got %+v %v", st, err)
	}
	if err := d.Stop(context.Background()); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
}

func TestScreenshotAndTouchIDB(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1206, 2622))); err != nil {
		t.Fatal(err)
	}
	pngBytes := buf.Bytes()

	simRunner := func(_ context.Context, args ...string) ([]byte, error) {
		// simctl io <udid> screenshot --type=png <tmpPath>
		if len(args) == 6 && args[1] == "io" && args[3] == "screenshot" {
			return nil, os.WriteFile(args[5], pngBytes, 0o600)
		}
		return nil, nil
	}
	var idbCalls []string
	idbRunner := func(_ context.Context, name string, _ []byte, args ...string) ([]byte, error) {
		idbCalls = append(idbCalls, name+" "+strings.Join(args, " "))
		return nil, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	d := &device{
		udid:       "11111111-1111-1111-1111-111111111111",
		deviceName: "iPhone 17",
		command:    simRunner,
		idbPath:    "idb",
		idbCommand: idbRunner,
		lifetime:   ctx,
		close:      cancel,
	}
	defer d.Close()

	shot, err := d.Screenshot(context.Background(), 0)
	if err != nil || len(shot) == 0 {
		t.Fatalf("screenshot failed: %v", err)
	}

	var bounds atomic.Pointer[image.Rectangle]
	r := image.Rect(0, 0, 1206, 2622)
	bounds.Store(&r)
	inj := &touch{ctx: context.Background(), device: d, bounds: &bounds}

	// Tap at (600, 900) -> 3x scale -> (200, 300)
	if err := inj.MouseButton(600, 900, 0, true); err != nil {
		t.Fatal(err)
	}
	if err := inj.MouseButton(600, 900, 0, false); err != nil {
		t.Fatal(err)
	}
	// Swipe from (300, 1800) to (300, 900)
	if err := inj.MouseButton(300, 1800, 0, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := inj.MouseButton(300, 900, 0, false); err != nil {
		t.Fatal(err)
	}
	// Home button + Lock button + Text
	if err := inj.Key(screen.KeyDef{VK: 0x24}, true); err != nil {
		t.Fatal(err)
	}
	if err := inj.Key(screen.KeyDef{VK: 0x71}, true); err != nil {
		t.Fatal(err)
	}
	if err := inj.Text("hello"); err != nil {
		t.Fatal(err)
	}

	wantSubstrings := []string{
		"idb ui tap --udid 11111111-1111-1111-1111-111111111111 200 300",
		"idb ui swipe --udid 11111111-1111-1111-1111-111111111111 100 600 100 300",
		"idb ui button --udid 11111111-1111-1111-1111-111111111111 HOME",
		"idb ui button --udid 11111111-1111-1111-1111-111111111111 LOCK",
		"idb ui text --udid 11111111-1111-1111-1111-111111111111 hello",
	}
	if len(idbCalls) != len(wantSubstrings) {
		t.Fatalf("got %d idb calls (%v), want %d", len(idbCalls), idbCalls, len(wantSubstrings))
	}
	for i, want := range wantSubstrings {
		if !strings.Contains(idbCalls[i], want) {
			t.Fatalf("call %d = %q, want substring %q", i, idbCalls[i], want)
		}
	}
}

func TestTouchSimulatorAppFallback(t *testing.T) {
	prevGOOS := hostGOOS
	hostGOOS = func() string { return "darwin" }
	defer func() { hostGOOS = prevGOOS }()

	var osaCalls []string
	osaRunner := func(_ context.Context, name string, stdin []byte, args ...string) ([]byte, error) {
		osaCalls = append(osaCalls, name+"|"+string(stdin)+"|"+strings.Join(args, " "))
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &device{
		udid:       "11111111-1111-1111-1111-111111111111",
		deviceName: "iPhone 17",
		osaCommand: osaRunner,
		lifetime:   ctx,
		close:      cancel,
	}
	defer d.Close()

	var bounds atomic.Pointer[image.Rectangle]
	r := image.Rect(0, 0, 1206, 2622)
	bounds.Store(&r)
	inj := &touch{ctx: context.Background(), device: d, bounds: &bounds}

	if err := inj.MouseButton(600, 900, 0, true); err != nil {
		t.Fatal(err)
	}
	if err := inj.MouseButton(600, 900, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := inj.Key(screen.KeyDef{VK: 0x24}, true); err != nil {
		t.Fatal(err)
	}
	if len(osaCalls) != 2 {
		t.Fatalf("expected 2 osascript calls, got %d: %v", len(osaCalls), osaCalls)
	}
	if !strings.Contains(osaCalls[0], "CGEventCreateMouseEvent") || !strings.Contains(osaCalls[0], "iPhone 17") {
		t.Fatalf("unexpected tap jxa: %s", osaCalls[0])
	}
	if !strings.Contains(osaCalls[1], `keystroke "h" using {command down, shift down}`) {
		t.Fatalf("unexpected home applescript: %s", osaCalls[1])
	}
}
