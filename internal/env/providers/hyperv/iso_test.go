package hyperv

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveISORetryUsesPartialDownload(t *testing.T) {
	const name = "agentos-test-desktop.iso"
	data := bytes.Repeat([]byte("test-iso"), 1<<18)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			http.Error(w, "temporary CDN rejection", http.StatusTooManyRequests)
			return
		}
		if got := r.Header.Get("Range"); got != "bytes=16-" {
			t.Errorf("resume Range = %q", got)
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	root := t.TempDir()
	cache := filepath.Join(root, "iso")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, name+".partial"), data[:16], 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{StoreRoot: root, ISOURL: server.URL + "/" + name}
	ctx := context.Background()
	if path, pending, note, err := resolveISO(ctx, cfg); path != "" || !pending || !strings.Contains(note, "429") || err != nil {
		t.Fatalf("download should pause with a retryable error: %q %t %q %v", path, pending, note, err)
	}
	path, pending, _, err := resolveISO(ctx, cfg)
	if path == "" || pending || err != nil {
		t.Fatalf("retry should complete download: %q %t %v", path, pending, err)
	}
	if iso, err := os.ReadFile(path); err != nil || !bytes.Equal(iso, data) {
		t.Fatalf("resumed file does not match: %v", err)
	}
	if cached, _, _, err := resolveISO(ctx, cfg); err != nil || cached != path || requests.Load() != 2 {
		t.Fatalf("another VM should use the completed cache: %q %v, requests=%d", cached, err, requests.Load())
	}
}
