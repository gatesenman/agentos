package macosvm

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/agentos/agentos/internal/env"
)

func TestParseConfigValidation(t *testing.T) {
	// Valid local template
	cfg, err := parseConfig(json.RawMessage(`{"template":"macos-desktop-base"}`))
	if err != nil {
		t.Fatalf("valid local template failed: %v", err)
	}
	if cfg.CPUs != 4 || cfg.MemoryMB != 8192 || cfg.Display != "1440x900" || !cfg.headlessVNC() {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	// Valid official IPSW latest
	if _, err := parseConfig(json.RawMessage(`{"ipsw_path":"latest","disk_gb":80}`)); err != nil {
		t.Fatalf("valid ipsw latest failed: %v", err)
	}
	// Valid local .ipsw path
	localIPSW, err := json.Marshal(Config{IPSWPath: filepath.Join(t.TempDir(), "UniversalMac_15.ipsw")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseConfig(localIPSW); err != nil {
		t.Fatalf("valid local ipsw failed: %v", err)
	}
	// Reject third-party OCI image in template
	for _, bad := range []string{
		`{}`,
		`{"template":"ghcr.io/cirruslabs/macos-sequoia-base:latest"}`,
		`{"template":"https://example.com/macos.img"}`,
		`{"template":"foo/bar"}`,
		`{"ipsw_path":"https://example.com/custom.ipsw"}`,
		`{"ipsw_path":"relative.ipsw"}`,
		`{"ipsw_path":"/tmp/not-an-ipsw.dmg"}`,
		`{"template":"base","cpus":1}`,
		`{"template":"base","memory_mb":1024}`,
		`{"template":"base","display":"bad"}`,
	} {
		if _, err := parseConfig(json.RawMessage(bad)); err == nil {
			t.Fatalf("expected validation error for %s", bad)
		}
	}
}

func TestDetectHostMatrix(t *testing.T) {
	origGOOS, origGOARCH, origLook, origSysctl := hostGOOS, hostGOARCH, lookPath, sysctlRead
	defer func() {
		hostGOOS, hostGOARCH, lookPath, sysctlRead = origGOOS, origGOARCH, origLook, origSysctl
	}()

	// 1. Windows host
	hostGOOS = func() string { return "windows" }
	hostGOARCH = func() string { return "amd64" }
	d := Detect()
	if d.Available || !strings.Contains(d.Reason, "Apple 硬件") {
		t.Fatalf("windows detect = %+v", d)
	}

	// 2. Intel Mac
	hostGOOS = func() string { return "darwin" }
	hostGOARCH = func() string { return "amd64" }
	d = Detect()
	if d.Available || !strings.Contains(d.Reason, "Apple Silicon") {
		t.Fatalf("intel mac detect = %+v", d)
	}

	// 3. Nested VM on Apple Silicon (kern.hv_support=0, kern.hv_vmm_present=1)
	hostGOARCH = func() string { return "arm64" }
	sysctlRead = func(key string) (string, error) {
		if key == "kern.hv_support" {
			return "0", nil
		}
		if key == "kern.hv_vmm_present" {
			return "1", nil
		}
		return "", errors.New("unknown")
	}
	d = Detect()
	if d.Available || !d.NestedVM || !strings.Contains(d.Reason, "嵌套虚拟化") {
		t.Fatalf("nested vm detect = %+v", d)
	}

	// 4. Apple Silicon with HV enabled but missing tart
	sysctlRead = func(key string) (string, error) {
		if key == "kern.hv_support" {
			return "1", nil
		}
		return "0", nil
	}
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	d = Detect()
	// Note: if /opt/homebrew/bin/tart doesn't exist on host, should report missing tart.
	if _, err := os.Stat("/opt/homebrew/bin/tart"); err != nil {
		if d.Available || !strings.Contains(d.Reason, "brew install cirruslabs/cli/tart") {
			t.Fatalf("missing tart detect = %+v", d)
		}
	}

	// 5. Apple Silicon with HV enabled + mock tart binary
	dir := t.TempDir()
	fakeTart := filepath.Join(dir, "tart")
	script := `#!/bin/sh
echo '[{"Source":"local","Name":"macos-desktop-base","State":"stopped","Disk":"60 GB"}]'
`
	if err := os.WriteFile(fakeTart, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	lookPath = func(name string) (string, error) {
		if name == "tart" {
			return fakeTart, nil
		}
		return "", errors.New("not found")
	}
	d = Detect()
	if !d.Available || d.TartPath != fakeTart {
		t.Fatalf("supported host detect = %+v", d)
	}
}

func TestPrepareTartVMWithOfficialImage(t *testing.T) {
	cfg := Config{VMName: "agentos-macos-e1", IPSWPath: "latest", DiskGB: 60}
	for _, tc := range []struct {
		vmList  string
		running bool
	}{
		{`[]`, false},
		{`[{"Name":"agentos-macos-e1","State":"stopped"}]`, false},
		{`[{"Name":"agentos-macos-e1","State":"running"}]`, true},
	} {
		created := false
		cmd := func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] == "list" {
				return []byte(tc.vmList), nil
			}
			want := []string{"create", "--from-ipsw=latest", "--disk-size=60", cfg.VMName}
			if !slices.Equal(args, want) {
				t.Fatalf("unexpected command: %v", args)
			}
			created = true
			return nil, nil
		}
		running, err := prepareTartVM(context.Background(), cmd, cfg)
		if err != nil || running != tc.running || created != (tc.vmList == "[]") {
			t.Fatalf("list=%s: created=%t running=%t error=%v", tc.vmList, created, running, err)
		}
	}
}

func TestParseVNCURL(t *testing.T) {
	u, host, ok := parseVNCURL("VNC server listening on vnc://:secret@127.0.0.1:5912")
	if !ok || u != "vnc://:secret@127.0.0.1:5912" || host != "127.0.0.1:5912" {
		t.Fatalf("unexpected parse: %q %q %v", u, host, ok)
	}
	u, host, ok = parseVNCURL("vnc://127.0.0.1")
	if !ok || u != "vnc://127.0.0.1" || host != "127.0.0.1:5900" {
		t.Fatalf("unexpected default port parse: %q %q %v", u, host, ok)
	}
}

func TestVMInstanceLifecycleAndVNC(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = conn.Write([]byte("RFB 003.008\n"))
		_ = conn.Close()
	}()

	var mu sync.Mutex
	state := "stopped"
	deleted := false
	runner := func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		switch args[0] {
		case "list":
			if deleted {
				return []byte(`[]`), nil
			}
			return []byte(`[{"Source":"local","Name":"agentos-macos-1","State":"` + state + `","Disk":"60 GB"}]`), nil
		case "stop":
			state = "stopped"
			return nil, nil
		case "delete":
			deleted = true
			return nil, nil
		case "ip":
			return []byte("192.168.64.5\n"), nil
		}
		return nil, nil
	}

	inst := &vmInstance{
		cfg:     Config{VMName: "agentos-macos-1", CPUs: 4, MemoryMB: 8192, Display: "1440x900", VNCPort: 5900},
		command: runner,
		startProc: func(_ context.Context, args ...string) (vncRuntime, error) {
			mu.Lock()
			state = "running"
			mu.Unlock()
			return vncRuntime{URL: "vnc://:test-password@" + ln.Addr().String(), Host: ln.Addr().String(), PID: 12345}, nil
		},
	}
	defer clearVNCState("agentos-macos-1")

	st, err := inst.Status(context.Background())
	if err != nil || st.State != env.StateStopped {
		t.Fatalf("expected stopped, got %+v %v", st, err)
	}
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	if inst.VNCPassword() != "test-password" {
		t.Fatal("VNC credential is missing")
	}
	st, err = inst.Status(context.Background())
	if err != nil || st.State != env.StateRunning || st.Address != "192.168.64.5" {
		t.Fatalf("expected running with guest IP, got %+v %v", st, err)
	}
	conn, err := inst.Desktop(context.Background(), "vnc")
	if err != nil {
		t.Fatalf("desktop vnc dial failed: %v", err)
	}
	buf := make([]byte, 12)
	n, _ := conn.Read(buf)
	_ = conn.Close()
	if string(buf[:n]) != "RFB 003.008\n" {
		t.Fatalf("unexpected RFB banner: %q", string(buf[:n]))
	}
	if err := inst.Stop(context.Background()); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if inst.VNCPassword() != "" {
		t.Fatal("VNC credential remained after stop")
	}
	if err := inst.Delete(context.Background()); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if deleted {
		t.Fatal("ordinary removal erased the VM")
	}
	if err := inst.Delete(env.WithPurge(context.Background())); err != nil || !deleted {
		t.Fatalf("permanent deletion failed: deleted=%t, err=%v", deleted, err)
	}
}
