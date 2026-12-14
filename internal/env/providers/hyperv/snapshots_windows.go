package hyperv

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentos/agentos/internal/env"
)

const snapshotPrefix = "AgentOS: "

func (e *hypervEnv) ListDiskSnapshots(ctx context.Context) ([]env.DiskSnapshot, error) {
	out, err := e.runSnapshotCommand(ctx, "info --output=json")
	if err != nil {
		return nil, err
	}
	var info struct {
		Snapshots []struct {
			Name    string `json:"name"`
			Created int64  `json:"date-sec"`
		} `json:"snapshots"`
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf("read QCOW2 snapshots: %w", err)
	}
	list := make([]env.DiskSnapshot, 0, len(info.Snapshots))
	for _, snapshot := range info.Snapshots {
		if name, ok := strings.CutPrefix(snapshot.Name, snapshotPrefix); ok {
			list = append(list, env.DiskSnapshot{Name: name, CreatedAt: time.Unix(snapshot.Created, 0).UTC()})
		}
	}
	return list, nil
}

func (e *hypervEnv) CreateDiskSnapshot(ctx context.Context, name string) error {
	_, err := e.runSnapshotCommand(ctx, "snapshot -c "+shellQuote(snapshotPrefix+name))
	return err
}

func (e *hypervEnv) RestoreDiskSnapshot(ctx context.Context, name string) error {
	_, err := e.runSnapshotCommand(ctx, "snapshot -a "+shellQuote(snapshotPrefix+name))
	return err
}

func (e *hypervEnv) DeleteDiskSnapshot(ctx context.Context, name string) error {
	_, err := e.runSnapshotCommand(ctx, "snapshot -d "+shellQuote(snapshotPrefix+name))
	return err
}

func (e *hypervEnv) runSnapshotCommand(ctx context.Context, args string) ([]byte, error) {
	if !e.cfg.supportsDiskSnapshots() {
		return nil, env.ErrUnsupported
	}
	dir := qemuDir(e.cfg.StoreRoot, e.envID)
	disk := filepath.Join(dir, "disk.qcow2")
	stat, err := os.Lstat(disk)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("system disk must be a regular QCOW2 file")
	}
	if err := checkStandaloneQCOW2(disk); err != nil {
		return nil, err
	}
	// Check old and current runtime locations. qemu-img also acquires its own
	// image lock for changes so an external start cannot write concurrently.
	imageOpts := "driver=qcow2,file.driver=file,file.filename=" + strings.ReplaceAll(winToWSL(disk), ",", ",,")
	out, err := wslBash(ctx, defaultDistro(e.cfg), qemuProcessCheck+fmt.Sprintf(`
for dir in %s %s; do
  pidfile="$dir/qemu.pid"
  pid=$(cat "$pidfile" 2>/dev/null) || pid=
  if vm_running; then echo "Shut down the VM before managing disk snapshots." >&2; exit 1; fi
done
exec qemu-img %s --image-opts %s
`, shellQuote(qemuRuntimeDir(e.envID)), shellQuote(winToWSL(dir)), args, shellQuote(imageOpts)))
	if err != nil {
		return nil, fmt.Errorf("QCOW2 snapshot: %w", err)
	}
	return out, nil
}
