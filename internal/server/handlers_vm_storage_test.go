//go:build windows

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentos/agentos/internal/store"
)

func TestVMStorageSetting(t *testing.T) {
	dir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(dir, "agentos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{st: st}
	mux := http.NewServeMux()
	s.routesVMStorage(mux, func(h http.HandlerFunc) http.Handler { return h })
	request := func(method string, body []byte, want int) vmStorageSetting {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/settings/vm-storage", strings.NewReader(string(body))))
		if w.Code != want {
			t.Fatalf("%s: got %d %s, want %d", method, w.Code, w.Body, want)
		}
		var setting vmStorageSetting
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &setting); err != nil {
				t.Fatal(err)
			}
		}
		return setting
	}
	if initial := request("GET", nil, 200); initial.StoreRoot != "" || initial.SystemRoot == "" {
		t.Fatalf("initial settings: %+v", initial)
	}
	request("PUT", []byte("{}"), 400)
	for _, invalid := range []string{"relative/path", `\\server\share`} {
		request("PUT", rawJSON(map[string]string{"store_root": invalid}), 400)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	request("PUT", rawJSON(map[string]string{"store_root": file}), 400)

	root := filepath.Join(dir, "VM disks")
	request("PUT", rawJSON(map[string]string{"store_root": " " + root + " "}), 200)
	if actual := request("GET", nil, 200).StoreRoot; actual != root {
		t.Fatalf("persisted root = %q, want %q", actual, root)
	}
	check := func(config map[string]any, expected string) {
		t.Helper()
		raw, err := s.applyVMStoreRoot(context.Background(), rawJSON(config))
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct {
			StoreRoot string `json:"store_root"`
			DiskGB    int    `json:"disk_gb"`
		}
		if err := json.Unmarshal(raw, &decoded); err != nil || decoded.StoreRoot != expected || decoded.DiskGB != 40 {
			t.Fatalf("create config = %s, want root %q and 40 GB: %v", raw, expected, err)
		}
	}
	check(map[string]any{"disk_gb": 40}, root)
	override := filepath.Join(dir, "other")
	check(map[string]any{"disk_gb": 40, "store_root": override}, override)
	for _, invalid := range []string{"relative/path", `\\server\share`, file} {
		_, err := s.applyVMStoreRoot(context.Background(), rawJSON(map[string]string{"store_root": invalid}))
		if !errors.Is(err, errInvalidVMStorageRoot) {
			t.Errorf("override %q: %v", invalid, err)
		}
	}
	request("PUT", rawJSON(map[string]string{"store_root": ""}), 200)
	check(map[string]any{"disk_gb": 40}, "")
}
