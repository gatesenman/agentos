package hyperv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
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

func TestDownloadReplacesOversizedPartial(t *testing.T) {
	const image = "current ISO"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "current.iso", time.Time{}, strings.NewReader(image))
	}))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "current.iso")
	if err := os.WriteFile(dest+".partial", []byte("older, much larger ISO"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := downloadOnce(context.Background(), server.URL, dest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != image {
		t.Fatalf("downloaded %q, want %q: %v", data, image, err)
	}
}

func TestVerifyCachedRejectsReplacedISO(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "cached.iso")
	data := []byte("official")
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := verifyCached(context.Background(), dest, sum); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("replaced"), 0o600); err != nil {
		t.Fatal(err)
	}
	replaced := time.Now().Add(-time.Hour)
	if err := os.Chtimes(dest, replaced, replaced); err != nil {
		t.Fatal(err)
	}
	if err := verifyCached(context.Background(), dest, sum); err == nil {
		t.Fatal("checksum marker accepted a replaced image")
	}
}
