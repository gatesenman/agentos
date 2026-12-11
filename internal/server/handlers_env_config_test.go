package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentos/agentos/internal/env"
	"github.com/agentos/agentos/internal/env/providers/hyperv"
	"github.com/agentos/agentos/internal/store"
)

func TestEditVMConfigPreservesProviderState(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "agentos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(Config{}, st, nil)
	row := store.EnvRow{Record: env.Record{ID: "test-vm", Name: "VM", Provider: hyperv.Type, State: env.StateError}}
	prior := map[string]string{
		"backend": "qemu-wsl", "phase": "install", "wsl_distro": "Ubuntu",
		"store_root": "original-root", "qemu_runtime": "/var/tmp/agentos/test-vm",
		"guest_password": "test-password", "ssh_private_key": "test-key",
		"iso_path": "original.iso",
	}
	config := mergeConfig(rawJSON(prior), map[string]json.RawMessage{"cpus": rawJSON(8)})
	if err := s.envs.setConfig(&row, config); err != nil {
		t.Fatal(err)
	}
	if err := s.envs.es.CreateEnv(ctx, row); err != nil {
		t.Fatal(err)
	}
	patch := func(want int) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPatch, "/api/v1/envs/test-vm",
			strings.NewReader(`{"config":{"iso_path":"ubuntu.iso","cpus":4,"store_root":"another-drive","wsl_distro":"another-distro","ssh_private_key":null}}`))
		w := httptest.NewRecorder()
		s.handlePatchEnv(w, request, row)
		if w.Code != want {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body)
		}
	}
	s.envs.setBusy(row.ID, "provisioning")
	patch(http.StatusConflict)
	s.envs.setBusy(row.ID, "")
	patch(http.StatusOK)
	saved, err := s.envs.es.GetEnv(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := s.envs.full(saved)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := configMap(rec.Config)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range prior {
		if string(fields[k]) != string(rawJSON(v)) {
			t.Errorf("config %s = %s, want %q", k, fields[k], v)
		}
	}
	if string(fields["cpus"]) != "8" {
		t.Fatalf("CPU changed without reconfiguring the VM: %s", fields["cpus"])
	}
	fields["needs_iso"] = rawJSON(true)
	if err := s.envs.setConfig(&saved, mergeConfig(nil, fields)); err != nil {
		t.Fatal(err)
	}
	if err := s.envs.es.UpdateEnv(ctx, saved); err != nil {
		t.Fatal(err)
	}
	patch(http.StatusOK)
	saved, err = s.envs.es.GetEnv(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	fields, err = configMap(saved.Config)
	if err != nil || string(fields["iso_path"]) != `"ubuntu.iso"` {
		t.Fatalf("pending install media not updated: %s (%v)", saved.Config, err)
	}
}

func TestSupplyISOAfterHyperVDownloadFailurePreservesInstallSettings(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "agentos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(Config{}, st, nil)
	row := store.EnvRow{Record: env.Record{
		ID: "pending-iso", Name: "Windows desktop", Provider: hyperv.Type, State: env.StateError,
		Config: json.RawMessage(`{"needs_iso":true,"guest_os":"windows-11","cpus":4,"memory_mb":8192}`),
	}}
	if err := s.envs.es.CreateEnv(ctx, row); err != nil {
		t.Fatal(err)
	}

	patch := httptest.NewRequest(http.MethodPatch, "/api/v1/envs/pending-iso", strings.NewReader(`{"config":{"iso_path":"windows.iso"}}`))
	w := httptest.NewRecorder()
	s.handlePatchEnv(w, patch, row)
	if w.Code != http.StatusOK {
		t.Fatalf("patch failed: %d %s", w.Code, w.Body)
	}
	saved, err := s.envs.es.GetEnv(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	config, err := configMap(saved.Config)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"iso_path": `"windows.iso"`, "guest_os": `"windows-11"`, "needs_iso": "true", "cpus": "4", "memory_mb": "8192",
	} {
		if got := string(config[key]); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
}
