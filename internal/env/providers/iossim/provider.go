// Package iossim integrates Apple's Xcode iOS and iPadOS Simulator via
// `xcrun simctl`, streaming graphical frames over AgentOS's desktop screen
// protocol and injecting touch, key, and pasteboard input.
package iossim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agentos/agentos/internal/env"
)

const Type = "iossim"

const (
	nonMacHint  = "iOS / iPadOS 模拟器仅可在安装了 Xcode 的 macOS 主机上运行。"
	noXcodeHint = "未检测到可用的 Xcode Simulator（xcrun simctl）。请安装 Xcode 并下载至少一个 iOS 运行时。"
)

var udidPattern = regexp.MustCompile(`^(?:booted|[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12})$`)

// Testable platform hooks.
var (
	hostGOOS = func() string { return runtime.GOOS }
	lookPath = exec.LookPath
)

type config struct {
	UDID         string `json:"udid,omitempty"`
	DeviceFamily string `json:"device_family,omitempty"` // iphone | ipad
	DeviceName   string `json:"device_name,omitempty"`
	Runtime      string `json:"runtime,omitempty"`
	AutoBoot     *bool  `json:"auto_boot,omitempty"`
}

func (c config) autoBoot() bool {
	if c.AutoBoot == nil {
		return true
	}
	return *c.AutoBoot
}

const schema = `{
  "type": "object",
  "properties": {
    "udid": {
      "type": "string",
      "title": "模拟器 UDID（可选）",
      "description": "留空将按设备类型自动选择可用 iPhone/iPad 模拟器；也可填 booted 或 xcrun simctl list devices 中的 UDID。"
    },
    "device_family": {
      "type": "string",
      "title": "设备类型",
      "enum": ["iphone", "ipad"],
      "default": "iphone",
      "description": "当 UDID 留空时，按 iPhone 或 iPad 自动匹配可用模拟器。"
    },
    "device_name": {
      "type": "string",
      "title": "设备名称过滤（可选）",
      "description": "例如 iPhone 17、iPad Pro；留空则自动选择。"
    },
    "runtime": {
      "type": "string",
      "title": "iOS 运行时（可选）",
      "description": "例如 iOS 26.5 或 iOS-26-5；留空则优先选择已开机或最新版本。"
    },
    "auto_boot": {
      "type": "boolean",
      "title": "创建时自动开机",
      "default": true,
      "description": "模拟器处于关机状态时自动执行 simctl boot。"
    }
  }
}`

type provider struct{}

func init() { env.Register(provider{}) }

func (provider) Info() env.ProviderInfo {
	return env.ProviderInfo{
		Type:         Type,
		Name:         "iOS / iPadOS 模拟器",
		Kind:         env.KindVM,
		Group:        "移动设备",
		Description:  "使用本机 Xcode Simulator（xcrun simctl）启动并操作 iPhone / iPad 图形模拟器，在桌面页查看屏幕、点击、滑动和输入文本。",
		Capabilities: []env.Capability{env.CapLifecycle, env.CapDesktopScreen},
		ConfigSchema: json.RawMessage(schema),
	}
}

func parseConfig(raw json.RawMessage) (config, error) {
	var cfg config
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("iOS 模拟器配置格式错误: %w", err)
		}
	}
	cfg.UDID = strings.TrimSpace(cfg.UDID)
	cfg.DeviceFamily = strings.ToLower(strings.TrimSpace(cfg.DeviceFamily))
	cfg.DeviceName = strings.TrimSpace(cfg.DeviceName)
	cfg.Runtime = strings.TrimSpace(cfg.Runtime)
	if cfg.UDID != "" && !udidPattern.MatchString(cfg.UDID) {
		return cfg, errors.New("请输入有效的模拟器 UDID（UUID 格式或 booted）/ enter a valid simulator UDID")
	}
	if cfg.DeviceFamily != "" && cfg.DeviceFamily != "iphone" && cfg.DeviceFamily != "ipad" {
		return cfg, errors.New("device_family 仅支持 iphone 或 ipad")
	}
	if cfg.UDID == "" && cfg.DeviceFamily == "" {
		cfg.DeviceFamily = "iphone"
	}
	return cfg, nil
}

func (provider) Validate(raw json.RawMessage) error {
	_, err := parseConfig(raw)
	return err
}

func (provider) Test(ctx context.Context, raw json.RawMessage) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		return err
	}
	xcrun, err := xcrunPath()
	if err != nil {
		return err
	}
	_, err = resolveDevice(ctx, xcrunCommand(xcrun), cfg)
	return err
}

func (provider) Create(ctx context.Context, rec *env.Record) error {
	cfg, err := parseConfig(rec.Config)
	if err != nil {
		return err
	}
	xcrun, err := xcrunPath()
	if err != nil {
		return err
	}
	cmd := xcrunCommand(xcrun)
	info, err := resolveDevice(ctx, cmd, cfg)
	if err != nil {
		return err
	}
	cfg.UDID = info.UDID
	cfg.DeviceName = info.Name
	cfg.Runtime = info.RuntimeName
	if cfg.DeviceFamily == "" {
		cfg.DeviceFamily = info.Family()
	}
	if updated, err := json.Marshal(cfg); err == nil {
		rec.Config = updated
		env.SaveConfig(ctx, updated)
	}
	if cfg.autoBoot() && info.State != "Booted" {
		env.Logf(ctx, "info", "正在启动模拟器 %s（%s）...", info.Name, info.RuntimeName)
		if err := bootDevice(ctx, cmd, info.UDID); err != nil {
			return err
		}
	}
	return nil
}

func (provider) Open(_ context.Context, rec *env.Record) (env.Env, error) {
	cfg, err := parseConfig(rec.Config)
	if err != nil {
		return nil, err
	}
	if cfg.UDID == "" {
		return nil, errors.New("模拟器 UDID 为空，请重新创建或指定 UDID")
	}
	xcrun, err := xcrunPath()
	if err != nil {
		return nil, err
	}
	lifetime, closeFn := context.WithCancel(context.Background())
	idbBin, _ := lookPath("idb")
	return &device{
		udid:        cfg.UDID,
		deviceName:  cfg.DeviceName,
		runtimeName: cfg.Runtime,
		command:     xcrunCommand(xcrun),
		idbPath:     idbBin,
		idbCommand:  execCommand,
		osaCommand:  execCommand,
		lifetime:    lifetime,
		close:       closeFn,
	}, nil
}

// Available reports whether this host can run Xcode iOS/iPadOS Simulators.
func Available() (bool, string) {
	if hostGOOS() != "darwin" {
		return false, nonMacHint
	}
	xcrun, err := xcrunPath()
	if err != nil {
		return false, err.Error()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := xcrunCommand(xcrun)(ctx, "simctl", "list", "runtimes", "-j")
	if err != nil {
		return false, noXcodeHint
	}
	var resp simctlRuntimesResp
	if err := json.Unmarshal(out, &resp); err != nil {
		return false, noXcodeHint
	}
	for _, rt := range resp.Runtimes {
		if rt.IsAvailable && strings.Contains(strings.ToLower(rt.Identifier), "ios") {
			return true, ""
		}
	}
	return false, "已检测到 Xcode，但尚未安装可用的 iOS Simulator 运行时。请在 Xcode Settings → Components 中下载 iOS 运行时。"
}

func xcrunPath() (string, error) {
	if hostGOOS() != "darwin" {
		return "", errors.New(nonMacHint)
	}
	if p, err := lookPath("xcrun"); err == nil {
		return p, nil
	}
	if _, err := os.Stat("/usr/bin/xcrun"); err == nil {
		return "/usr/bin/xcrun", nil
	}
	return "", errors.New(noXcodeHint)
}

type simctlRuntimesResp struct {
	Runtimes []struct {
		Identifier  string `json:"identifier"`
		Name        string `json:"name"`
		Version     string `json:"version"`
		IsAvailable bool   `json:"isAvailable"`
	} `json:"runtimes"`
}

type simctlDevicesResp struct {
	Devices map[string][]simctlDevice `json:"devices"`
}

type simctlDevice struct {
	UDID                 string `json:"udid"`
	Name                 string `json:"name"`
	State                string `json:"state"`
	IsAvailable          bool   `json:"isAvailable"`
	DeviceTypeIdentifier string `json:"deviceTypeIdentifier"`
	RuntimeID            string `json:"-"`
	RuntimeName          string `json:"-"`
}

func (d simctlDevice) Family() string {
	lower := strings.ToLower(d.DeviceTypeIdentifier + " " + d.Name)
	if strings.Contains(lower, "ipad") {
		return "ipad"
	}
	return "iphone"
}

func formatRuntimeName(runtimeID string) string {
	const prefix = "com.apple.CoreSimulator.SimRuntime."
	s := strings.TrimPrefix(runtimeID, prefix)
	// e.g. iOS-26-5 -> iOS 26.5
	parts := strings.Split(s, "-")
	if len(parts) >= 2 {
		return parts[0] + " " + strings.Join(parts[1:], ".")
	}
	return s
}

func runtimeVersionTuple(runtimeID string) []int {
	const prefix = "com.apple.CoreSimulator.SimRuntime."
	s := strings.TrimPrefix(runtimeID, prefix)
	parts := strings.Split(s, "-")
	var nums []int
	for _, p := range parts[1:] {
		if n, err := strconv.Atoi(p); err == nil {
			nums = append(nums, n)
		}
	}
	return nums
}

func compareVersionTuple(a, b []int) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		var va, vb int
		if i < len(a) {
			va = a[i]
		}
		if i < len(b) {
			vb = b[i]
		}
		if va != vb {
			if va < vb {
				return -1
			}
			return 1
		}
	}
	return 0
}

func listDevices(ctx context.Context, cmd cmdRunner) ([]simctlDevice, error) {
	out, err := cmd(ctx, "simctl", "list", "devices", "-j")
	if err != nil {
		return nil, err
	}
	var resp simctlDevicesResp
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("解析 simctl 设备列表失败: %w", err)
	}
	var outList []simctlDevice
	for rtID, devs := range resp.Devices {
		if !strings.Contains(strings.ToLower(rtID), "ios") {
			continue
		}
		rtName := formatRuntimeName(rtID)
		for _, d := range devs {
			if !d.IsAvailable {
				continue
			}
			d.RuntimeID = rtID
			d.RuntimeName = rtName
			outList = append(outList, d)
		}
	}
	return outList, nil
}

func resolveDevice(ctx context.Context, cmd cmdRunner, cfg config) (simctlDevice, error) {
	devs, err := listDevices(ctx, cmd)
	if err != nil {
		return simctlDevice{}, err
	}
	if len(devs) == 0 {
		return simctlDevice{}, errors.New("未找到可用的 iOS / iPadOS 模拟器设备，请在 Xcode 中创建或下载运行时")
	}
	if cfg.UDID != "" && !strings.EqualFold(cfg.UDID, "booted") {
		for _, d := range devs {
			if strings.EqualFold(d.UDID, cfg.UDID) {
				return d, nil
			}
		}
		return simctlDevice{}, fmt.Errorf("未找到可用模拟器 UDID: %s", cfg.UDID)
	}
	var candidates []simctlDevice
	for _, d := range devs {
		if strings.EqualFold(cfg.UDID, "booted") && d.State != "Booted" {
			continue
		}
		if cfg.DeviceFamily != "" && d.Family() != cfg.DeviceFamily {
			continue
		}
		if cfg.DeviceName != "" && !strings.Contains(strings.ToLower(d.Name), strings.ToLower(cfg.DeviceName)) {
			continue
		}
		if cfg.Runtime != "" {
			want := strings.ToLower(strings.ReplaceAll(cfg.Runtime, ".", "-"))
			rtLower := strings.ToLower(d.RuntimeID)
			rtNameLower := strings.ToLower(strings.ReplaceAll(d.RuntimeName, ".", "-"))
			if !strings.Contains(rtLower, want) && !strings.Contains(rtNameLower, want) {
				continue
			}
		}
		candidates = append(candidates, d)
	}
	if len(candidates) == 0 {
		return simctlDevice{}, fmt.Errorf("未找到匹配的可用模拟器（family=%s name=%s runtime=%s）", cfg.DeviceFamily, cfg.DeviceName, cfg.Runtime)
	}
	// Prefer already-Booted devices, then newest iOS runtime, then deterministic name order.
	sort.Slice(candidates, func(i, j int) bool {
		bi := candidates[i].State == "Booted"
		bj := candidates[j].State == "Booted"
		if bi != bj {
			return bi
		}
		if cmp := compareVersionTuple(runtimeVersionTuple(candidates[i].RuntimeID), runtimeVersionTuple(candidates[j].RuntimeID)); cmp != 0 {
			return cmp > 0
		}
		return candidates[i].Name < candidates[j].Name
	})
	return candidates[0], nil
}

func bootDevice(ctx context.Context, cmd cmdRunner, udid string) error {
	if _, err := cmd(ctx, "simctl", "boot", udid); err != nil {
		// simctl boot returns exit 149 if already booted; treat as success.
		if !strings.Contains(strings.ToLower(err.Error()), "already booted") &&
			!strings.Contains(strings.ToLower(err.Error()), "current state: booted") {
			return err
		}
	}
	bootCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	_, err := cmd(bootCtx, "simctl", "bootstatus", udid, "-b")
	return err
}

const maxOutputBytes = 24 << 20

type outputBuffer struct {
	bytes.Buffer
	limit int
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("simctl output exceeds size limit")
	}
	return b.Buffer.Write(p)
}

type cmdRunner func(ctx context.Context, args ...string) ([]byte, error)
type binRunner func(ctx context.Context, name string, stdin []byte, args ...string) ([]byte, error)

func xcrunCommand(xcrun string) cmdRunner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		return execCommand(ctx, xcrun, nil, args...)
	}
}

func execCommand(ctx context.Context, name string, stdin []byte, args ...string) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	stdout := outputBuffer{limit: maxOutputBytes}
	stderr := outputBuffer{limit: 8192}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s: %s", filepath.Base(name), msg)
		}
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return stdout.Bytes(), nil
}

type device struct {
	udid        string
	deviceName  string
	runtimeName string
	command     cmdRunner
	idbPath     string
	idbCommand  binRunner
	osaCommand  binRunner
	lifetime    context.Context
	close       context.CancelFunc
}

func (d *device) lookup(ctx context.Context) (simctlDevice, error) {
	devs, err := listDevices(ctx, d.command)
	if err != nil {
		return simctlDevice{}, err
	}
	for _, dev := range devs {
		if strings.EqualFold(dev.UDID, d.udid) {
			if d.deviceName == "" {
				d.deviceName = dev.Name
			}
			if d.runtimeName == "" {
				d.runtimeName = dev.RuntimeName
			}
			return dev, nil
		}
	}
	return simctlDevice{}, env.ErrNotFound
}

func (d *device) Status(ctx context.Context) (env.Status, error) {
	dev, err := d.lookup(ctx)
	if err != nil {
		if errors.Is(err, env.ErrNotFound) {
			return env.Status{State: env.StateStopped, Address: d.udid, Message: "模拟器不存在或不可用"}, nil
		}
		return env.Status{State: env.StateUnknown, Address: d.udid, Message: err.Error()}, nil
	}
	msg := dev.Name
	if dev.RuntimeName != "" {
		msg += " · " + dev.RuntimeName
	}
	switch dev.State {
	case "Booted":
		return env.Status{State: env.StateRunning, Address: dev.UDID, Message: msg}, nil
	case "Booting":
		return env.Status{State: env.StateCreating, Address: dev.UDID, Message: msg + "（启动中）"}, nil
	default:
		return env.Status{State: env.StateStopped, Address: dev.UDID, Message: msg}, nil
	}
}

func (d *device) Start(ctx context.Context) error {
	return bootDevice(ctx, d.command, d.udid)
}

func (d *device) Stop(ctx context.Context) error {
	_, err := d.command(ctx, "simctl", "shutdown", d.udid)
	if err != nil && (strings.Contains(strings.ToLower(err.Error()), "current state: shutdown") ||
		strings.Contains(strings.ToLower(err.Error()), "unable to shutdown device in current state")) {
		return nil
	}
	return err
}

// Delete detaches the AgentOS record without erasing the user's Xcode simulator.
func (*device) Delete(context.Context) error { return nil }
func (d *device) Close() error               { d.close(); return nil }

func (d *device) OpenNative(ctx context.Context, _ string) error {
	if hostGOOS() != "darwin" {
		return errors.New(nonMacHint)
	}
	devDirBytes, err := execCommand(ctx, "xcode-select", nil, "-p")
	devDir := strings.TrimSpace(string(devDirBytes))
	if err == nil && devDir != "" {
		simApp := filepath.Join(devDir, "Applications", "Simulator.app")
		if _, statErr := os.Stat(simApp); statErr == nil {
			_, err = execCommand(ctx, "open", nil, "-a", simApp, "--args", "-CurrentDeviceUDID", d.udid)
			return err
		}
		// Xcode 27+ replaced Simulator.app with DeviceHub.app.
		deviceHub := filepath.Join(devDir, "..", "Applications", "DeviceHub.app")
		if _, statErr := os.Stat(deviceHub); statErr == nil {
			_, err = execCommand(ctx, "open", nil, "-a", deviceHub, "devices:///manage/select?id="+d.udid)
			return err
		}
	}
	_, err = execCommand(ctx, "open", nil, "-a", "Simulator", "--args", "-CurrentDeviceUDID", d.udid)
	return err
}

func (*device) Desktop(context.Context, string) (io.ReadWriteCloser, error) {
	return nil, env.ErrUnsupported
}
func (*device) Metrics(context.Context) (env.Metrics, error) {
	return env.Metrics{}, env.ErrUnsupported
}
func (*device) Exec(context.Context, env.ExecRequest) (env.ExecSession, error) {
	return nil, env.ErrUnsupported
}
func (*device) GetFile(context.Context, string) (io.ReadCloser, error) {
	return nil, env.ErrUnsupported
}
func (*device) PutFile(context.Context, string, io.Reader, uint32) error {
	return env.ErrUnsupported
}
func (*device) ListDir(context.Context, string) ([]env.FileInfo, error) {
	return nil, env.ErrUnsupported
}
