package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentos/agentos/internal/env"
	"github.com/agentos/agentos/internal/store"
)

func TestRetryDockerProvisioningKeepsContainer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var starts atomic.Int32
	var deletes atomic.Int32
	boot := make(chan struct{})
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/images/test:1/json":
			fmt.Fprint(w, "{}")
		case "/containers/create":
			var config struct{ Labels map[string]string }
			if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if starts.Load() == 0 {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"Id":"test-container"}`)
				return
			}
			w.WriteHeader(http.StatusConflict)
		case "/containers/test-container/start":
			if starts.Add(1) == 1 {
				close(boot)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
				http.Error(w, "Docker failed to finish startup", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNotModified)
		default:
			if r.Method == http.MethodDelete {
				deletes.Add(1)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/json") {
				id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/containers/agentos-"), "/json")
				fmt.Fprintf(w, `{"Id":"test-container","State":{"Status":"running","Running":true},"Config":{"Labels":{"agentos.env":%q}}}`, id)
				return
			}
			t.Errorf("unexpected Docker request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer engine.Close()
	defer cancel()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "agentos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(Config{}, db, nil)
	defer s.Close()
	s.envs.enabled = true
	w := httptest.NewRecorder()
	s.handleCreateEnv(w, httptest.NewRequest(http.MethodPost, "/api/v1/envs",
		strings.NewReader(fmt.Sprintf(`{"name":"retry desktop","provider":"docker","config":{"image":"test:1","host":%q}}`, engine.URL))))
	var created EnvView
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	select {
	case <-boot:
	case <-time.After(3 * time.Second):
		t.Fatal("Docker did not reach startup")
	}
	get := func() (store.EnvRow, EnvView) {
		t.Helper()
		row, err := s.envs.get(context.Background(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return row, s.envs.view(context.Background(), row)
	}
	waitFor := func(state env.State) (store.EnvRow, EnvView) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			row, view := get()
			if view.State == state && view.Busy == "" {
				return row, view
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, view := get()
		t.Fatalf("expected state %s, got %s (%s): %s", state, view.State, view.Busy, view.Error)
		return store.EnvRow{}, EnvView{}
	}
	_, view := get()
	if view.State != env.StateCreating || view.ProvisionStage != env.ProvisionBoot {
		t.Fatalf("expected boot progress while Docker is starting, got %s %s", view.State, view.ProvisionStage)
	}
	cancel()
	row, failed := waitFor(env.StateError)
	if !failed.RetryProvision || failed.ProvisionStage != env.ProvisionBoot {
		t.Fatalf("failed creation has no retry or stage: %+v", failed)
	}
	w = httptest.NewRecorder()
	s.envLifecycle(w, httptest.NewRequest(http.MethodPost, "/api/v1/envs/"+created.ID+"/start", nil), row, true)
	if w.Code != http.StatusAccepted {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	_, ready := waitFor(env.StateRunning)
	if ready.ID != created.ID || ready.RetryProvision || ready.ProvisionStage != "" || starts.Load() != 2 || deletes.Load() != 0 {
		t.Fatalf("retry result: env=%s stage=%q starts=%d deletes=%d", ready.ID, ready.ProvisionStage, starts.Load(), deletes.Load())
	}
}
