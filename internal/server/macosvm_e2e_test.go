//go:build !windows

package server_test

import (
	"net/http"
	"testing"
)

func TestMacOSVMPresetsAndComplianceValidation(t *testing.T) {
	h := newEnvHarness(t)

	var presets []presetView
	if code := h.do("GET", "/env-presets?refresh=1", nil, &presets); code != http.StatusOK {
		t.Fatalf("GET /env-presets = %d", code)
	}
	byID := map[string]presetView{}
	for _, p := range presets {
		byID[p.ID] = p
	}
	for _, id := range []string{"macos-vm-template", "macos-vm-ipsw", "iossim-iphone", "iossim-ipad"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing Apple platform preset %q", id)
		}
	}

	// Reject third-party OCI/remote prepackaged macOS disks at validation time.
	for _, bad := range []map[string]any{
		{"template": "ghcr.io/cirruslabs/macos-sequoia-base:latest"},
		{"ipsw_path": "https://example.com/macos.ipsw"},
		{},
	} {
		if code := h.do("POST", "/providers/macosvm/test", map[string]any{"config": bad}, nil); code < 400 {
			t.Fatalf("macosvm test accepted non-compliant config %+v: HTTP %d", bad, code)
		}
	}
}
