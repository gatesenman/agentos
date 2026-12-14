package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/agentos/agentos/internal/env"
	"github.com/agentos/agentos/internal/store"
)

const acpRegistryURL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"

var acpRegistryClient = &http.Client{
	Timeout: 12 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func serveACPRegistry(w http.ResponseWriter, r *http.Request) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, acpRegistryURL, nil)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "registry_unavailable", "ACP Registry request failed")
		return
	}
	res, err := acpRegistryClient.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "registry_unavailable", "ACP Registry is unavailable")
		return
	}
	defer res.Body.Close()
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || res.StatusCode != http.StatusOK || len(body) > limit || !json.Valid(body) {
		writeErr(w, http.StatusBadGateway, "registry_unavailable", "ACP Registry returned an invalid response")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeJSON(w, http.StatusOK, json.RawMessage(body))
}

func (s *Server) handleEnvACP(w http.ResponseWriter, r *http.Request, row store.EnvRow) {
	s.handleACPExec(w, r, row, false)
}

func (s *Server) handleEnvACPTerminal(w http.ResponseWriter, r *http.Request, row store.EnvRow) {
	s.handleACPExec(w, r, row, true)
}

func (s *Server) handleACPExec(w http.ResponseWriter, r *http.Request, row store.EnvRow, terminal bool) {
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	fail := func(message string) {
		ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_ = ws.WriteJSON(execCtl{Type: "error", Message: message})
	}
	ws.SetReadLimit(16 << 20)
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	var launch env.ExecRequest
	if err := ws.ReadJSON(&launch); err != nil || len(launch.Cmd) == 0 ||
		strings.TrimSpace(launch.Cmd[0]) == "" || strings.TrimSpace(launch.WorkDir) == "" {
		fail("ACP requires a command and workspace directory")
		return
	}
	ws.SetReadDeadline(time.Time{})
	h, err := s.envs.handle(r.Context(), row)
	if err != nil {
		fail(err.Error())
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sess, err := h.Exec(ctx, env.ExecRequest{
		Cmd: launch.Cmd, Env: launch.Env, WorkDir: launch.WorkDir, SeparateStderr: !terminal,
		TTY: terminal, Cols: launch.Cols, Rows: launch.Rows,
	})
	if err != nil {
		fail(err.Error())
		return
	}
	defer sess.Close()
	if terminal {
		ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := ws.WriteJSON(execCtl{Type: "ready"}); err != nil {
			return
		}
	}
	streamEnvExec(ctx, cancel, ws, sess, !terminal, terminal)
}
