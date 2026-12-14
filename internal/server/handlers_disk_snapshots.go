package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/agentos/agentos/internal/env"
	"github.com/agentos/agentos/internal/store"
)

func (s *Server) handleEnvDiskSnapshots(w http.ResponseWriter, r *http.Request, row store.EnvRow) {
	name := r.PathValue("snapshot")
	if r.Method == http.MethodPost && name == "" {
		var body struct {
			Name string `json:"name"`
		}
		if err := readJSON(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_snapshot", "Provide a snapshot name.")
			return
		}
		name = strings.TrimSpace(body.Name)
	}
	if r.Method != http.MethodGet && !validSnapshotName(name) {
		writeErr(w, http.StatusBadRequest, "invalid_snapshot", "Use a snapshot name of 1–80 bytes with no slashes or control characters.")
		return
	}

	m := s.envs
	// Serialize with lifecycle and config changes while using the disk.
	if _, ok := m.trySetBusy(row.ID, "snapshot"); !ok {
		writeErr(w, http.StatusConflict, "busy", "环境正在执行其他操作 / Environment busy")
		return
	}
	defer func() {
		m.setBusy(row.ID, "")
		if r.Method != http.MethodGet {
			m.publish(context.Background(), row.ID, EventEnvUpdated)
		}
	}()
	// Let an image operation finish even if the browser leaves the page.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer cancel()
	row, err := m.get(ctx, row.ID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	p, ok := env.Get(row.Provider)
	if !ok || !slices.Contains(m.caps(row, p), env.CapDiskSnapshots) {
		envErr(w, env.ErrUnsupported)
		return
	}
	h, err := m.handle(ctx, row)
	if err != nil {
		envErr(w, err)
		return
	}
	snapshots, ok := h.(env.DiskSnapshotter)
	if !ok {
		envErr(w, env.ErrUnsupported)
		return
	}
	status, err := h.Status(ctx)
	if err != nil {
		envErr(w, err)
		return
	}
	if status.State != env.StateStopped || row.State == env.StateCreating {
		writeErr(w, http.StatusConflict, "vm_running", "请先关机，再管理磁盘快照 / Shut down the VM before managing disk snapshots")
		return
	}
	if r.Method != http.MethodGet {
		m.publish(ctx, row.ID, EventEnvUpdated)
	}
	list, err := snapshots.ListDiskSnapshots(ctx)
	if err != nil {
		envErr(w, err)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, list)
		return
	}
	exists := slices.ContainsFunc(list, func(snapshot env.DiskSnapshot) bool { return snapshot.Name == name })
	switch {
	case r.Method == http.MethodDelete && exists:
		err = snapshots.DeleteDiskSnapshot(ctx, name)
	case r.PathValue("snapshot") != "" && exists:
		err = snapshots.RestoreDiskSnapshot(ctx, name)
	case r.PathValue("snapshot") != "":
		writeErr(w, http.StatusNotFound, "snapshot_not_found", "Snapshot not found.")
		return
	case exists:
		writeErr(w, http.StatusConflict, "snapshot_exists", "A snapshot already uses that name.")
		return
	default:
		err = snapshots.CreateDiskSnapshot(ctx, name)
	}
	if err != nil {
		envErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validSnapshotName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 80 && strings.TrimSpace(name) == name &&
		!strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) == -1
}
