package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/agentos/agentos/internal/env/providers/hyperv"
	"github.com/agentos/agentos/internal/store"
)

const settingVMStoreRoot = "vm_store_root"

var errInvalidVMStorageRoot = errors.New("invalid VM storage location")

type vmStorageSetting struct {
	StoreRoot  string `json:"store_root"`
	SystemRoot string `json:"system_root,omitempty"`
}

func (s *Server) vmStoreRoot(ctx context.Context) (string, error) {
	root, err := s.st.GetSetting(ctx, settingVMStoreRoot)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	return root, err
}

func (s *Server) routesVMStorage(mux *http.ServeMux, authed func(http.HandlerFunc) http.Handler) {
	if runtime.GOOS != "windows" {
		return
	}
	mux.Handle("GET /api/v1/settings/vm-storage", authed(func(w http.ResponseWriter, r *http.Request) {
		root, err := s.vmStoreRoot(r.Context())
		if err != nil {
			writeStoreErr(w, err)
			return
		}
		writeJSON(w, 200, vmStorageSetting{StoreRoot: root, SystemRoot: hyperv.DefaultStoreRoot()})
	}))
	mux.Handle("PUT /api/v1/settings/vm-storage", authed(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			StoreRoot *string `json:"store_root"`
		}
		if err := readJSON(r, &body); err != nil || body.StoreRoot == nil {
			writeErr(w, 400, "bad_request", "store_root is required")
			return
		}
		root, err := validateVMStoreRoot(*body.StoreRoot)
		if err != nil {
			writeErr(w, 400, "invalid_config", err.Error())
			return
		}
		if err := s.st.SetSetting(r.Context(), settingVMStoreRoot, root); err != nil {
			writeStoreErr(w, err)
			return
		}
		writeJSON(w, 200, vmStorageSetting{StoreRoot: root, SystemRoot: hyperv.DefaultStoreRoot()})
	}))
}

func validateVMStoreRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", nil
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("请输入管理端上的绝对路径 / enter an absolute path on the server")
	}
	if runtime.GOOS == "windows" {
		// WSL maps Windows storage by drive letter, so UNC and device paths are unsupported.
		drive := filepath.VolumeName(root)
		if len(drive) != 2 || drive[1] != ':' {
			return "", fmt.Errorf("请输入带盘符的本地路径 / enter a local path with a drive letter")
		}
		if info, err := os.Stat(drive + `\`); err != nil || !info.IsDir() {
			return "", fmt.Errorf("找不到指定盘符 / drive not available: %s", drive)
		}
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err == nil && !info.IsDir() {
		return "", fmt.Errorf("所选路径是文件 / selected path is a file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return root, nil
}

func (s *Server) applyVMStoreRoot(ctx context.Context, config json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(config, &fields); err != nil {
		return nil, err
	}
	// An explicit override on the create request takes priority over the saved default.
	var root string
	if raw, ok := fields["store_root"]; ok {
		if err := json.Unmarshal(raw, &root); err != nil {
			return nil, err
		}
		if strings.TrimSpace(root) != "" {
			root, err := validateVMStoreRoot(root)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", errInvalidVMStorageRoot, err)
			}
			return mergeConfigOver(config, rawJSON(map[string]any{"store_root": root}))
		}
	}
	root, err := s.vmStoreRoot(ctx)
	if err != nil {
		return config, err
	}
	if root == "" {
		delete(fields, "store_root")
		return json.Marshal(fields)
	}
	return mergeConfigOver(config, rawJSON(map[string]any{"store_root": root}))
}
