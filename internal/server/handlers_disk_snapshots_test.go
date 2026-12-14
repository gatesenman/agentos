package server

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/agentos/agentos/internal/env"
	"github.com/agentos/agentos/internal/env/providers/hyperv"
	"github.com/agentos/agentos/internal/store"
)

func TestDiskSnapshotCapability(t *testing.T) {
	m := &envManager{}
	provider := hyperv.New()
	for _, tc := range []struct {
		name   string
		config string
		want   bool
	}{
		{"standalone BIOS disk", `{"backend":"qemu-wsl","phase":"ready","generation":1,"disk_image_path":"system.qcow2"}`, true},
		{"UEFI disk", `{"backend":"qemu-wsl","phase":"ready","generation":2,"disk_image_path":"system.qcow2"}`, false},
		{"disk still importing", `{"backend":"qemu-wsl","phase":"create","generation":1,"disk_image_path":"system.qcow2"}`, false},
		{"native Hyper-V disk", `{"phase":"ready","generation":1,"disk_image_path":"system.vhdx"}`, false},
		{"unattended Ubuntu", `{"backend":"qemu-wsl","phase":"ready","guest_os":"ubuntu-24.04"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := store.EnvRow{Record: env.Record{Provider: hyperv.Type, Config: json.RawMessage(tc.config)}}
			caps := m.caps(row, provider)
			if got := slices.Contains(caps, env.CapDiskSnapshots); got != tc.want {
				t.Fatalf("disk snapshot capability = %t, want %t (caps: %v)", got, tc.want, caps)
			}
		})
	}
}
