//go:build !windows

package server_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestACPStdioViaLocalNode(t *testing.T) {
	h, path := acpLocalNode(t)
	dir := t.TempDir()
	agent := filepath.Join(dir, "adapter")
	const script = `#!/bin/sh
set -e
IFS= read -r request
printf 'fixture %s\n' "$ACP_FIXTURE" >&2
printf '%s\n' "$request"
`
	if err := os.WriteFile(agent, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ws := h.wsDial(path + "/acp")
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := ws.WriteJSON(map[string]any{"cmd": []string{agent}, "work_dir": dir, "env": map[string]string{"ACP_FIXTURE": "diagnostics"}}); err != nil {
		t.Fatal(err)
	}
	request := []byte("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":2}}\n")
	if err := ws.WriteMessage(websocket.BinaryMessage, request); err != nil {
		t.Fatal(err)
	}
	checkACPOutput(t, ws, func(out, stderr []byte, code int) {
		if code != 0 || !bytes.Equal(out, request) || string(stderr) != "fixture diagnostics\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
		}
	})
}

func TestACPTerminalViaLocalNode(t *testing.T) {
	h, path := acpLocalNode(t)
	ws := h.wsDial(path + "/acp/terminal")
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := ws.WriteJSON(map[string]any{
		"cmd":      []string{"sh", "-c", `test -t 0 || exit 2; IFS= read -r value; printf '%s:%s\n' "$ACP_FIXTURE" "$value"`},
		"work_dir": t.TempDir(), "env": map[string]string{"ACP_FIXTURE": "terminal"}, "cols": 80, "rows": 24,
	}); err != nil {
		t.Fatal(err)
	}
	var ready struct{ Type string }
	if err := ws.ReadJSON(&ready); err != nil || ready.Type != "ready" {
		t.Fatalf("terminal ready: %v, %v", ready, err)
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, []byte("输入\r")); err != nil {
		t.Fatal(err)
	}
	checkACPOutput(t, ws, func(out, stderr []byte, code int) {
		if code != 0 || !bytes.Contains(out, []byte("terminal:输入")) || len(stderr) != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
		}
	})

	stopped := h.wsDial(path + "/acp/terminal")
	defer stopped.Close()
	stopped.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := stopped.WriteJSON(map[string]any{
		"cmd": []string{"/bin/sh", "-c", "printf running; exec sleep 60"}, "work_dir": t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := stopped.ReadJSON(&ready); err != nil || ready.Type != "ready" {
		t.Fatalf("second terminal ready: %v, %v", ready, err)
	}
	kind, output, err := stopped.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(output) != "running" {
		t.Fatalf("output before stop: %q, %v", output, err)
	}
	if err := stopped.WriteJSON(map[string]string{"type": "stop"}); err != nil {
		t.Fatal(err)
	}
	var frame struct {
		Type string
		Code *int
	}
	for {
		if err := stopped.ReadJSON(&frame); err != nil {
			t.Fatal(err)
		}
		if frame.Type == "exit" {
			if frame.Code == nil || *frame.Code == 0 {
				t.Fatalf("unexpected exit status: %+v", frame)
			}
			break
		}
	}
}

func acpLocalNode(t *testing.T) (*envHarness, string) {
	t.Helper()
	h := newEnvHarness(t)
	var e envView
	if code := h.do("POST", "/envs", map[string]any{"name": "ACP", "provider": "agentos-local", "config": map[string]any{}}, &e); code != 201 {
		t.Fatalf("create local environment: %d", code)
	}
	path := "/envs/" + e.ID
	until(t, 20*time.Second, "ACP test node running", func() bool {
		return h.do("GET", path, nil, &e) == 200 && e.Status.State == "running" && e.NodeID != ""
	})
	return h, path
}

func checkACPOutput(t *testing.T, ws *websocket.Conn, check func(out, stderr []byte, code int)) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	for {
		kind, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind == websocket.BinaryMessage {
			out.Write(data)
			continue
		}
		var frame struct {
			Type    string
			Message string
			Data    []byte
			Code    int
		}
		if err := json.Unmarshal(data, &frame); err != nil {
			t.Fatal(err)
		}
		switch frame.Type {
		case "stderr":
			diagnostic.Write(frame.Data)
		case "error":
			t.Fatal(frame.Message)
		case "exit":
			check(out.Bytes(), diagnostic.Bytes(), frame.Code)
			return
		}
	}
}
