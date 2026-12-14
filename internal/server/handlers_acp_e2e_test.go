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
	h := newEnvHarness(t)
	var e envView
	if code := h.do("POST", "/envs", map[string]any{"name": "ACP", "provider": "agentos-local", "config": map[string]any{}}, &e); code != 201 {
		t.Fatalf("create local environment: %d", code)
	}
	path := "/envs/" + e.ID
	until(t, 20*time.Second, "ACP test node running", func() bool {
		return h.do("GET", path, nil, &e) == 200 && e.Status.State == "running" && e.NodeID != ""
	})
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
			if frame.Code != 0 || !bytes.Equal(out.Bytes(), request) || diagnostic.String() != "fixture diagnostics\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", frame.Code, out.Bytes(), diagnostic.String())
			}
			return
		}
	}
}
