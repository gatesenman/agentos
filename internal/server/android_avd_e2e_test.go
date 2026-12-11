//go:build !windows

package server_test

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAndroidAVDLifecycle(t *testing.T) {
	sdk := t.TempDir()
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("AGENTOS_AVD_TEST", sdk)
	f, err := os.Create(filepath.Join(sdk, "frame.png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 8, 16)))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]string{
		"cmdline-tools/latest/bin/sdkmanager": `
case "$1" in
  --version) echo 20 ;;
  --install)
    printf '%s\n' "$2" >> "$AGENTOS_AVD_TEST/downloads"
    path="$ANDROID_HOME/$(printf '%s' "$2" | tr ';' '/')"
    mkdir -p "$path"
    touch "$path/system.img" ;;
  *) exit 2 ;;
esac`,
		"cmdline-tools/latest/bin/avdmanager": `
[ "$1 $2 $3 $4" = "--silent create avd -n" ]
name="$5"
mkdir -p "$ANDROID_AVD_HOME/$name.avd"
printf '%s' "$name" > "$ANDROID_AVD_HOME/$name.ini"
touch "$ANDROID_AVD_HOME/$name.avd/config.ini"`,
		"emulator/emulator": `
if [ "$1" = "-accel-check" ]; then
  printf 'accel:\n0\nKVM is usable\naccel\n'
  exit
fi
[ "$1" = "-avd" ]
printf '%s' "$2" > "$AGENTOS_AVD_TEST/running"
while [ -e "$AGENTOS_AVD_TEST/running" ]; do sleep 0.1; done`,
		"platform-tools/adb": `
if [ "$1 $2" = "devices -l" ]; then
  printf 'List of devices attached\nemulator-5554 device transport_id:1\n'
  if [ -e "$AGENTOS_AVD_TEST/running" ]; then
    printf 'emulator-5556 device transport_id:2\n'
  fi
  exit 0
fi
case "$*" in
  '-s emulator-5554 emu avd name') printf 'unrelated\nOK\n' ;;
  '-s emulator-5556 emu avd name') cat "$AGENTOS_AVD_TEST/running"; printf '\nOK\n' ;;
  '-t 2 shell getprop sys.boot_completed') echo 1 ;;
  '-t 2 shell getprop ro.build.version.release') echo 16 ;;
  '-t 2 exec-out screencap -p') cat "$AGENTOS_AVD_TEST/frame.png" ;;
  '-s emulator-5556 emu kill') rm -f "$AGENTOS_AVD_TEST/running" ;;
  *) echo "Unexpected ADB command: $*" >&2; exit 2 ;;
esac`,
	}
	for name, content := range tools {
		p := filepath.Join(sdk, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\nset -eu\n"+content+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Remove(filepath.Join(sdk, "running")) })
	h := newEnvHarness(t)
	config := map[string]any{"api_level": 36, "store_root": sdk}
	var e envView
	if code := h.do("POST", "/providers/android-avd/test", map[string]any{"config": config}, nil); code != http.StatusOK {
		t.Fatalf("SDK probe: %d", code)
	}
	if code := h.do("POST", "/envs", map[string]any{"provider": "android-avd", "config": config}, &e); code != http.StatusCreated {
		t.Fatalf("create AVD: %d", code)
	}
	path := "/envs/" + e.ID
	home := filepath.Join(h.dir, "server", "android-avds", e.ID)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if h.do("GET", path, nil, &e) == http.StatusOK && e.State == "running" {
			break
		}
		if e.State == "error" || time.Now().After(deadline) {
			t.Fatalf("expected Android to boot: %+v", e)
		}
	}
	resp := h.req("GET", path+"/screenshot", nil)
	_, err = png.Decode(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("AVD screenshot status %d: %v", resp.StatusCode, err)
	}
	data := filepath.Join(home, "agentos-"+e.ID+".avd", "userdata-test.img")
	if err := os.WriteFile(data, []byte("app data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := h.do("PATCH", path, map[string]any{"config": map[string]any{"api_level": 34, "store_root": sdk}}, &e); code != http.StatusOK || e.Config["api_level"] != float64(36) || e.Config["store_root"] == sdk {
		t.Fatalf("edit changed the VM image or storage: %d %+v", code, e.Config)
	}
	for _, op := range []string{"stop", "start", "stop"} {
		if code := h.do("POST", path+"/"+op, nil, &e); code != http.StatusOK {
			t.Fatalf("%s AVD: %d", op, code)
		}
		if b, err := os.ReadFile(data); err != nil || string(b) != "app data" {
			t.Fatalf("%s discarded user data: %q %v", op, b, err)
		}
	}
	if code := h.do("DELETE", path, nil, nil); code != http.StatusNoContent {
		t.Fatalf("remove AVD: %d", code)
	}
	if b, err := os.ReadFile(data); err != nil || string(b) != "app data" {
		t.Fatalf("default remove discarded user data: %q %v", b, err)
	}
	var second envView
	if code := h.do("POST", "/envs", map[string]any{"preset": "android-avd-36"}, &second); code != http.StatusCreated {
		t.Fatalf("create AVD from preset: %d", code)
	}
	secondPath := "/envs/" + second.ID
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if h.do("GET", secondPath, nil, &second) == http.StatusOK && second.State == "running" {
			break
		}
		if second.State == "error" || time.Now().After(deadline) {
			t.Fatalf("expected second Android to boot: %+v", second)
		}
	}
	if code := h.do("DELETE", secondPath+"?purge=1", nil, nil); code != http.StatusNoContent {
		t.Fatalf("purge AVD: %d", code)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "server", "android-avds", second.ID)); !os.IsNotExist(err) {
		t.Fatalf("purge left virtual device data: %v", err)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatalf("purge affected another virtual device: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(sdk, "downloads")); err != nil || bytes.Count(b, []byte("\n")) != 1 || !bytes.Contains(b, []byte("system-images;android-36;google_apis;")) {
		t.Fatalf("expected both devices to reuse a single Google APIs image: %q %v", b, err)
	}
}
