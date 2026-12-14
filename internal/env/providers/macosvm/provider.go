// Package macosvm provides a local Apple Silicon macOS desktop VM provider
// built on Apple's Virtualization.framework via Tart (`cirruslabs/tart`).
//
// Compliance and safety:
//   - Only runs on genuine Apple Silicon macOS hosts with Virtualization.framework
//     enabled (kern.hv_support == 1). Non-Apple hardware and nested VMs without
//     hardware virtualization are explicitly rejected with actionable hints.
//   - Only clones local user-managed templates (APFS copy-on-write) or creates
//     VMs from Apple's official recovery IPSW (--from-ipsw=latest or local .ipsw).
//     Third-party OCI/remote prepackaged macOS disks are rejected.
package macosvm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agentos/agentos/internal/env"
)

const Type = "macosvm"

const (
	nonMacReason    = "Apple 许可仅允许在 Apple 硬件上运行 macOS 虚拟机。非 macOS 宿主无法合规创建，可改用「远程 Mac（SSH + 屏幕共享）」。"
	intelMacReason  = "本地 macOS 桌面虚拟机需要 Apple Silicon（M 系列）Mac 上的 Virtualization.framework。Intel Mac 可改用「远程 Mac（SSH + 屏幕共享）」。"
	nestedVMReason  = "当前 macOS 运行在不支持嵌套虚拟化的虚拟机中（kern.hv_support=0），Virtualization.framework 不可用。请在物理 Apple Silicon Mac 上运行，或改用「远程 Mac（SSH + 屏幕共享）」。"
	noHVReason      = "当前宿主未启用 Hypervisor / Virtualization.framework（kern.hv_support=0）。"
	noTartReason    = "未找到 Tart（Apple Virtualization.framework CLI）。请在 Apple Silicon Mac 上运行 brew install cirruslabs/cli/tart 后刷新。"
	appleSLAHelpURL = "https://www.apple.com/legal/sla/"
	tartHelpURL     = "https://tart.run/"
)

var (
	localNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	displayPattern   = regexp.MustCompile(`^[1-9][0-9]{2,3}x[1-9][0-9]{2,3}$`)
	vncURLPattern    = regexp.MustCompile(`vnc://[^\s]+`)
)

// Testable platform hooks.
var (
	hostGOOS   = func() string { return runtime.GOOS }
	hostGOARCH = func() string { return runtime.GOARCH }
	lookPath   = exec.LookPath
	sysctlRead = readSysctl
)

// Config holds the persisted configuration for a local macOS VM environment.
type Config struct {
	Template          string `json:"template,omitempty"`             // local template VM name to clone (APFS CoW)
	IPSWPath          string `json:"ipsw_path,omitempty"`            // "latest" or local .ipsw path (Apple official restore image)
	VMName            string `json:"vm_name,omitempty"`              // generated clone/instance name in Tart
	CPUs              int    `json:"cpus,omitempty"`                 // default 4
	MemoryMB          int    `json:"memory_mb,omitempty"`            // default 8192
	DiskGB            int    `json:"disk_gb,omitempty"`              // default 60 (used when creating from IPSW)
	Display           string `json:"display,omitempty"`              // e.g. 1440x900
	VNCPort           int    `json:"vnc_port,omitempty"`             // guest Screen Sharing port (default 5900)
	HeadlessVNC       *bool  `json:"headless_vnc,omitempty"`         // default true (tart run --vnc-experimental --no-graphics)
	SSHUser           string `json:"ssh_user,omitempty"`             // optional guest SSH user
	SSHPassword       string `json:"ssh_password,omitempty"`         // x-secret
	SSHPrivateKeyPath string `json:"ssh_private_key_path,omitempty"` // optional guest SSH key
}

func (c Config) headlessVNC() bool {
	if c.HeadlessVNC == nil {
		return true
	}
	return *c.HeadlessVNC
}

const schema = `{
  "type": "object",
  "properties": {
    "template": {
      "type": "string",
      "title": "本地 macOS 模板名称",
      "description": "本机已通过 Apple 官方 IPSW 制作好的本地 Tart 模板名（如 macos-desktop-base）。仅允许本地模板名，不接受第三方远程镜像。"
    },
    "ipsw_path": {
      "type": "string",
      "title": "Apple 官方恢复 IPSW（新建模板/虚拟机）",
      "description": "当不克隆已有模板时，填 latest 自动从 Apple 官方获取当前宿主兼容的恢复镜像，或填写本机绝对路径 .ipsw。"
    },
    "cpus": {
      "type": "integer",
      "title": "CPU 核心数",
      "default": 4,
      "minimum": 2,
      "maximum": 32
    },
    "memory_mb": {
      "type": "integer",
      "title": "内存 (MB)",
      "default": 8192,
      "minimum": 4096,
      "maximum": 131072
    },
    "disk_gb": {
      "type": "integer",
      "title": "磁盘大小 (GB，仅 IPSW 创建生效)",
      "default": 60,
      "minimum": 40,
      "maximum": 1000
    },
    "display": {
      "type": "string",
      "title": "屏幕分辨率",
      "default": "1440x900",
      "description": "例如 1440x900 或 1920x1080。"
    },
    "headless_vnc": {
      "type": "boolean",
      "title": "启用内置 VNC 桌面",
      "default": true,
      "description": "以无窗口模式启动并通过内置 VNC 在 AgentOS 桌面页签显示；关闭则弹出原生 Virtualization.framework 窗口。"
    },
    "ssh_user": {
      "type": "string",
      "title": "客户机 SSH 用户名（可选）",
      "description": "在客户机开启「远程登录」后填写，可同时启用终端与文件浏览。"
    },
    "ssh_password": {
      "type": "string",
      "title": "客户机 SSH 密码（可选）",
      "x-secret": true
    },
    "ssh_private_key_path": {
      "type": "string",
      "title": "客户机 SSH 私钥路径（可选）"
    }
  }
}`

type provider struct{}

func init() { env.Register(provider{}) }

func (provider) Info() env.ProviderInfo {
	return env.ProviderInfo{
		Type:         Type,
		Name:         "macOS 本地虚拟机",
		Kind:         env.KindVM,
		Group:        "本机虚拟机",
		Description:  "在 Apple Silicon Mac 上通过 Apple Virtualization.framework（Tart）克隆本地 macOS 桌面模板或使用 Apple 官方恢复 IPSW 创建桌面虚拟机。",
		Capabilities: []env.Capability{env.CapLifecycle, env.CapDesktopVNC},
		ConfigSchema: json.RawMessage(schema),
	}
}

func (provider) CapabilitiesFor(rec *env.Record) []env.Capability {
	caps := []env.Capability{env.CapLifecycle, env.CapDesktopVNC}
	cfg, err := parseConfig(rec.Config)
	if err == nil && cfg.SSHUser != "" {
		caps = append(caps, env.CapExec, env.CapFiles, env.CapInstallAgent)
	}
	return caps
}

// ProvisionTimeout allows time for Apple IPSW download & installation when creating from IPSW.
func (provider) ProvisionTimeout(*env.Record) time.Duration { return 2 * time.Hour }

// Create can resume using its deterministic Tart VM name.
func (provider) ResumeCreate(*env.Record) bool { return true }

func parseConfig(raw json.RawMessage) (Config, error) {
	var cfg Config
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("macOS 虚拟机配置格式错误: %w", err)
		}
	}
	cfg.Template = strings.TrimSpace(cfg.Template)
	cfg.IPSWPath = strings.TrimSpace(cfg.IPSWPath)
	cfg.VMName = strings.TrimSpace(cfg.VMName)
	cfg.Display = strings.TrimSpace(cfg.Display)
	cfg.SSHUser = strings.TrimSpace(cfg.SSHUser)
	cfg.SSHPrivateKeyPath = strings.TrimSpace(cfg.SSHPrivateKeyPath)

	if cfg.CPUs == 0 {
		cfg.CPUs = 4
	}
	if cfg.MemoryMB == 0 {
		cfg.MemoryMB = 8192
	}
	if cfg.DiskGB == 0 {
		cfg.DiskGB = 60
	}
	if cfg.Display == "" {
		cfg.Display = "1440x900"
	}
	if cfg.VNCPort == 0 {
		cfg.VNCPort = 5900
	}
	if (cfg.Template == "") == (cfg.IPSWPath == "") {
		return cfg, errors.New("请指定本地 macOS 模板名称（template）或 Apple 官方 IPSW（ipsw_path=latest 或本地 .ipsw 路径）")
	}
	if cfg.Template != "" {
		if strings.ContainsAny(cfg.Template, "/:@\\") || !localNamePattern.MatchString(cfg.Template) {
			return cfg, errors.New("template 仅支持本地模板名（字母/数字/._-），不允许远程或第三方镜像地址")
		}
	}
	if cfg.IPSWPath != "" && cfg.IPSWPath != "latest" {
		lower := strings.ToLower(cfg.IPSWPath)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return cfg, errors.New("ipsw_path 仅支持 latest（Apple 官方）或本机绝对路径 .ipsw 文件，不支持自定义 URL")
		}
		if !filepath.IsAbs(cfg.IPSWPath) || !strings.HasSuffix(lower, ".ipsw") {
			return cfg, errors.New("ipsw_path 必须为 latest 或本机绝对路径的 .ipsw 文件")
		}
	}
	if cfg.VMName != "" && !localNamePattern.MatchString(cfg.VMName) {
		return cfg, errors.New("vm_name 格式无效")
	}
	if cfg.CPUs < 2 || cfg.CPUs > 32 {
		return cfg, errors.New("cpus 需在 2 到 32 之间")
	}
	if cfg.MemoryMB < 4096 || cfg.MemoryMB > 131072 {
		return cfg, errors.New("memory_mb 需在 4096 到 131072 之间")
	}
	if cfg.DiskGB < 40 || cfg.DiskGB > 1000 {
		return cfg, errors.New("disk_gb 需在 40 到 1000 之间")
	}
	if !displayPattern.MatchString(cfg.Display) {
		return cfg, errors.New("display 分辨率格式应为 宽x高（如 1440x900）")
	}
	return cfg, nil
}

// DetectResult describes whether this host can run local Apple Silicon macOS VMs.
type DetectResult struct {
	Available bool
	Reason    string
	HelpURL   string
	TartPath  string
	NestedVM  bool
}

// Detect verifies Apple Silicon hardware, Virtualization.framework (kern.hv_support),
// and the Tart CLI.
func Detect() DetectResult {
	if hostGOOS() != "darwin" {
		return DetectResult{Available: false, Reason: nonMacReason, HelpURL: appleSLAHelpURL}
	}
	if hostGOARCH() != "arm64" {
		return DetectResult{Available: false, Reason: intelMacReason, HelpURL: appleSLAHelpURL}
	}
	hv, err := sysctlRead("kern.hv_support")
	if err != nil || strings.TrimSpace(hv) != "1" {
		vmm, _ := sysctlRead("kern.hv_vmm_present")
		if strings.TrimSpace(vmm) == "1" {
			return DetectResult{Available: false, Reason: nestedVMReason, HelpURL: appleSLAHelpURL, NestedVM: true}
		}
		return DetectResult{Available: false, Reason: noHVReason, HelpURL: appleSLAHelpURL}
	}
	tartBin, err := findTart()
	if err != nil {
		return DetectResult{Available: false, Reason: noTartReason, HelpURL: tartHelpURL}
	}
	return DetectResult{Available: true, TartPath: tartBin}
}

// Available is the convenience wrapper used by server preset probing.
func Available() (bool, string) {
	d := Detect()
	return d.Available, d.Reason
}

func findTart() (string, error) {
	if p, err := lookPath("tart"); err == nil {
		return p, nil
	}
	for _, candidate := range []string{"/opt/homebrew/bin/tart", "/usr/local/bin/tart"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New(noTartReason)
}

func readSysctl(key string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sysctl", "-n", key).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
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
	d := Detect()
	if !d.Available {
		return errors.New(d.Reason)
	}
	if cfg.Template != "" {
		vms, err := listLocalVMs(ctx, tartCommand(d.TartPath))
		if err != nil {
			return err
		}
		found := false
		for _, v := range vms {
			if v.Name == cfg.Template {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("未找到本地 macOS 模板 %q。请先使用 Apple 官方 IPSW 创建模板：tart create --from-ipsw=latest %s", cfg.Template, cfg.Template)
		}
	}
	if cfg.IPSWPath != "" && cfg.IPSWPath != "latest" {
		if _, err := os.Stat(cfg.IPSWPath); err != nil {
			return fmt.Errorf("找不到指定的 IPSW 文件: %w", err)
		}
	}
	return nil
}

func managedName(id string) (string, error) {
	name := "agentos-macos-" + id
	if id == "" || !localNamePattern.MatchString(name) {
		return "", errors.New("invalid macOS VM environment ID")
	}
	return name, nil
}

func (provider) Create(ctx context.Context, rec *env.Record) error {
	cfg, err := parseConfig(rec.Config)
	if err != nil {
		return err
	}
	d := Detect()
	if !d.Available {
		return errors.New(d.Reason)
	}
	cmd := tartCommand(d.TartPath)
	cfg.VMName, err = managedName(rec.ID)
	if err != nil {
		return err
	}
	if updated, err := json.Marshal(cfg); err == nil {
		rec.Config = updated
		env.SaveConfig(ctx, updated)
	}

	running, err := prepareTartVM(ctx, cmd, cfg)
	if err != nil {
		return err
	}
	if running {
		env.Logf(ctx, "info", "复用已运行的 macOS 虚拟机 %s / reusing running VM", cfg.VMName)
		return nil
	}

	env.ReportProvisionStage(ctx, env.ProvisionConfigure)
	env.Logf(ctx, "info", "配置虚拟机资源：%d CPU / %d MB 内存 / 分辨率 %s", cfg.CPUs, cfg.MemoryMB, cfg.Display)
	if _, err := cmd(ctx, "set", cfg.VMName,
		"--cpu", strconv.Itoa(cfg.CPUs),
		"--memory", strconv.Itoa(cfg.MemoryMB),
		"--display", cfg.Display,
	); err != nil {
		return fmt.Errorf("配置 macOS 虚拟机参数失败: %w", err)
	}

	inst := &vmInstance{
		cfg:      cfg,
		tartPath: d.TartPath,
		command:  cmd,
	}
	env.ReportProvisionStage(ctx, env.ProvisionBoot)
	env.Logf(ctx, "info", "正在启动 macOS 桌面虚拟机 %s...", cfg.VMName)
	return inst.Start(ctx)
}

// Tart moves a freshly installed VM into its permanent directory after
// installation. Reuse that VM if configuration or startup was interrupted.
func prepareTartVM(ctx context.Context, cmd cmdRunner, cfg Config) (running bool, err error) {
	vms, err := listLocalVMs(ctx, cmd)
	if err != nil {
		return false, err
	}
	templateFound := false
	for _, vm := range vms {
		if vm.Name == cfg.VMName {
			return vm.Running || strings.EqualFold(vm.State, "running"), nil
		}
		templateFound = templateFound || vm.Name == cfg.Template
	}
	if cfg.Template != "" {
		if !templateFound {
			return false, fmt.Errorf("未找到本地 macOS 模板 %q", cfg.Template)
		}
		env.ReportProvisionStage(ctx, env.ProvisionCopyDisk)
		env.Logf(ctx, "info", "正在从本地模板 %s 克隆 macOS 虚拟机 %s（APFS CoW）...", cfg.Template, cfg.VMName)
		if _, err := cmd(ctx, "clone", cfg.Template, cfg.VMName); err != nil {
			return false, fmt.Errorf("克隆模板失败: %w", err)
		}
		return false, nil
	}
	// Tart performs recovery image acquisition and OS installation together.
	env.ReportProvisionStage(ctx, env.ProvisionInstall)
	env.Logf(ctx, "info", "正在使用 Apple 官方 IPSW（%s）创建 macOS 虚拟机 %s...", cfg.IPSWPath, cfg.VMName)
	if _, err := cmd(ctx, "create", "--from-ipsw="+cfg.IPSWPath, "--disk-size="+strconv.Itoa(cfg.DiskGB), cfg.VMName); err != nil {
		return false, fmt.Errorf("通过 IPSW 创建 macOS 虚拟机失败: %w", err)
	}
	return false, nil
}

func (provider) Open(_ context.Context, rec *env.Record) (env.Env, error) {
	cfg, err := parseConfig(rec.Config)
	if err != nil {
		return nil, err
	}
	cfg.VMName, err = managedName(rec.ID)
	if err != nil {
		return nil, err
	}
	tartBin, err := findTart()
	if err != nil {
		return nil, err
	}
	return &vmInstance{
		cfg:      cfg,
		tartPath: tartBin,
		command:  tartCommand(tartBin),
	}, nil
}

type tartListEntry struct {
	Name    string `json:"Name"`
	State   string `json:"State"`
	Running bool   `json:"Running"`
}

type cmdRunner func(ctx context.Context, args ...string) ([]byte, error)

func tartCommand(tartBin string) cmdRunner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
		}
		cmd := exec.CommandContext(ctx, tartBin, args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return nil, fmt.Errorf("tart: %s", msg)
			}
			return nil, fmt.Errorf("tart: %w", err)
		}
		return stdout.Bytes(), nil
	}
}

func listLocalVMs(ctx context.Context, cmd cmdRunner) ([]tartListEntry, error) {
	out, err := cmd(ctx, "list", "--format", "json", "--source", "local")
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, nil
	}
	var entries []tartListEntry
	if err := json.Unmarshal(out, &entries); err != nil {
		return nil, fmt.Errorf("解析 tart list 输出失败: %w", err)
	}
	return entries, nil
}

// Runtime VNC endpoint tracking for active `tart run --vnc-experimental` processes.
type vncRuntime struct {
	URL  string `json:"url"`
	Host string `json:"host"`
	PID  int    `json:"pid"`
}

var (
	vncMu    sync.Mutex
	vncState = map[string]vncRuntime{}
)

func setVNCState(vmName string, rt vncRuntime) {
	vncMu.Lock()
	vncState[vmName] = rt
	vncMu.Unlock()
}

func getVNCState(vmName string) (vncRuntime, bool) {
	vncMu.Lock()
	rt, ok := vncState[vmName]
	vncMu.Unlock()
	return rt, ok
}

func clearVNCState(vmName string) {
	vncMu.Lock()
	delete(vncState, vmName)
	vncMu.Unlock()
}

func clearVNCProcess(vmName string, pid int) {
	vncMu.Lock()
	defer vncMu.Unlock()
	if vncState[vmName].PID == pid {
		delete(vncState, vmName)
	}
}

func parseVNCURL(line string) (rawURL, hostPort string, ok bool) {
	m := vncURLPattern.FindString(line)
	if m == "" {
		return "", "", false
	}
	u, err := url.Parse(m)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return "", "", false
	}
	port := u.Port()
	if port == "" {
		port = "5900"
	}
	return m, net.JoinHostPort(host, port), true
}

type vmInstance struct {
	cfg      Config
	tartPath string
	command  cmdRunner
	sshMu    sync.Mutex
	ssh      env.Env
	sshIP    string
	// Optional hook for tests to override background `tart run` startup.
	startProc func(ctx context.Context, args ...string) (vncRuntime, error)
}

func (v *vmInstance) Status(ctx context.Context) (env.Status, error) {
	entries, err := listLocalVMs(ctx, v.command)
	if err != nil {
		return env.Status{State: env.StateUnknown, Message: err.Error()}, nil
	}
	for _, e := range entries {
		if e.Name != v.cfg.VMName {
			continue
		}
		if e.Running || strings.EqualFold(e.State, "running") {
			addr := v.guestIP(ctx)
			return env.Status{State: env.StateRunning, Address: addr, Message: "macOS VM · " + e.State}, nil
		}
		return env.Status{State: env.StateStopped, Message: "macOS VM · " + e.State}, nil
	}
	return env.Status{State: env.StateStopped, Message: "未找到该 macOS 虚拟机实例"}, nil
}

func (v *vmInstance) guestIP(ctx context.Context) string {
	ipCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := v.command(ipCtx, "ip", v.cfg.VMName)
	if err != nil {
		return ""
	}
	addr := strings.TrimSpace(string(out))
	if net.ParseIP(addr) == nil {
		return ""
	}
	return addr
}

func (v *vmInstance) Start(ctx context.Context) error {
	if st, err := v.Status(ctx); err == nil && st.State == env.StateRunning {
		return nil
	}
	args := []string{"run", v.cfg.VMName}
	if v.cfg.headlessVNC() {
		args = append(args, "--vnc-experimental", "--no-graphics")
	}
	if v.startProc != nil {
		rt, err := v.startProc(ctx, args...)
		if err != nil {
			return err
		}
		if rt.Host != "" {
			setVNCState(v.cfg.VMName, rt)
		}
		return nil
	}
	return v.launchTartRun(ctx, args)
}

func (v *vmInstance) launchTartRun(ctx context.Context, args []string) error {
	cmd := exec.Command(v.tartPath, args...)
	// Tart prints the VNC address to stdout after boot. Flush each line even
	// when stdout is a pipe, so we receive the address while the VM is running.
	cmd.Env = append(cmd.Environ(), "_STDBUF_O=L")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 macOS 虚拟机失败: %w", err)
	}

	vncCh := make(chan vncRuntime, 1)
	errCh := make(chan error, 1)
	var errBuf bytes.Buffer
	var errMu sync.Mutex

	scan := func(r io.Reader, recordErr bool) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := sc.Text()
			if rawURL, hostPort, ok := parseVNCURL(line); ok {
				rt := vncRuntime{URL: rawURL, Host: hostPort, PID: cmd.Process.Pid}
				setVNCState(v.cfg.VMName, rt)
				select {
				case vncCh <- rt:
				default:
				}
				continue
			}
			if recordErr && !vncURLPattern.MatchString(line) {
				errMu.Lock()
				if errBuf.Len() < 4096 {
					errBuf.WriteString(line + "\n")
				}
				errMu.Unlock()
			}
		}
	}
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); scan(stdout, false) }()
	go func() { defer readers.Done(); scan(stderr, true) }()
	go func() {
		readers.Wait()
		err := cmd.Wait()
		clearVNCProcess(v.cfg.VMName, cmd.Process.Pid)
		errMu.Lock()
		msg := strings.TrimSpace(errBuf.String())
		errMu.Unlock()
		if err != nil {
			if msg != "" {
				errCh <- fmt.Errorf("tart run: %s", msg)
			} else {
				errCh <- fmt.Errorf("tart run: %w", err)
			}
		} else {
			errCh <- nil
		}
	}()

	if !v.cfg.headlessVNC() {
		select {
		case err := <-errCh:
			if err != nil {
				return err
			}
			return nil
		case <-time.After(1500 * time.Millisecond):
			return nil
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return ctx.Err()
		}
	}

	waitTimer := time.NewTimer(60 * time.Second)
	defer waitTimer.Stop()
	select {
	case <-vncCh:
		return nil
	case err := <-errCh:
		if err != nil {
			return err
		}
		return errors.New("tart run 在 VNC 就绪前已退出")
	case <-waitTimer.C:
		_ = cmd.Process.Kill()
		return errors.New("Tart did not publish its VNC endpoint")
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		return ctx.Err()
	}
}

func (v *vmInstance) Stop(ctx context.Context) error {
	_, err := v.command(ctx, "stop", v.cfg.VMName)
	if err != nil {
		msg := strings.ToLower(err.Error())
		if !strings.Contains(msg, "not running") && !strings.Contains(msg, "does not exist") {
			return err
		}
	}
	clearVNCState(v.cfg.VMName)
	return v.Close()
}

func (v *vmInstance) Delete(ctx context.Context) error {
	if err := v.Stop(ctx); err != nil || !env.IsPurge(ctx) {
		return err
	}
	_, err := v.command(ctx, "delete", v.cfg.VMName)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "does not exist") {
		return nil
	}
	return err
}

func (v *vmInstance) Close() error {
	v.sshMu.Lock()
	defer v.sshMu.Unlock()
	if v.ssh == nil {
		return nil
	}
	err := v.ssh.Close()
	v.ssh, v.sshIP = nil, ""
	return err
}

func (v *vmInstance) VNCPassword() string {
	rt, ok := getVNCState(v.cfg.VMName)
	if !ok {
		return ""
	}
	endpoint, err := url.Parse(rt.URL)
	if err != nil || endpoint.User == nil {
		return ""
	}
	password, _ := endpoint.User.Password()
	return password
}

func (v *vmInstance) Desktop(ctx context.Context, kind string) (io.ReadWriteCloser, error) {
	if kind != "vnc" {
		return nil, env.ErrUnsupported
	}
	var dialAddr string
	if rt, ok := getVNCState(v.cfg.VMName); ok && rt.Host != "" {
		dialAddr = rt.Host
	} else if ip := v.guestIP(ctx); ip != "" {
		dialAddr = net.JoinHostPort(ip, strconv.Itoa(v.cfg.VNCPort))
	} else {
		return nil, errors.New("macOS 虚拟机 VNC 尚未就绪：请先启动虚拟机，或确认客户机已开启「屏幕共享」")
	}
	var d net.Dialer
	d.Timeout = 8 * time.Second
	return d.DialContext(ctx, "tcp", dialAddr)
}

func (v *vmInstance) OpenNative(ctx context.Context, _ string) error {
	if hostGOOS() != "darwin" {
		return errors.New(nonMacReason)
	}
	if rt, ok := getVNCState(v.cfg.VMName); ok && rt.URL != "" {
		return exec.CommandContext(ctx, "open", rt.URL).Run()
	}
	if ip := v.guestIP(ctx); ip != "" {
		return exec.CommandContext(ctx, "open", fmt.Sprintf("vnc://%s:%d", ip, v.cfg.VNCPort)).Run()
	}
	return exec.Command(v.tartPath, "run", v.cfg.VMName).Start()
}

func (v *vmInstance) openSSH(ctx context.Context) (env.Env, error) {
	if v.cfg.SSHUser == "" {
		return nil, env.ErrUnsupported
	}
	sshProv, ok := env.Get("ssh")
	if !ok {
		return nil, env.ErrUnsupported
	}
	ip := v.guestIP(ctx)
	if ip == "" {
		return nil, errors.New("尚未获取到 macOS 虚拟机 IP，请等待系统启动完成")
	}
	raw, _ := json.Marshal(map[string]any{
		"host":             ip,
		"port":             22,
		"user":             v.cfg.SSHUser,
		"password":         v.cfg.SSHPassword,
		"private_key_path": v.cfg.SSHPrivateKeyPath,
		"host_key_policy":  "tofu",
		"os":               "darwin",
		"vnc_port":         v.cfg.VNCPort,
	})
	v.sshMu.Lock()
	defer v.sshMu.Unlock()
	if v.ssh != nil && v.sshIP == ip {
		return v.ssh, nil
	}
	guest, err := sshProv.Open(ctx, &env.Record{ID: v.cfg.VMName, Provider: "ssh", Config: raw})
	if err != nil {
		return nil, err
	}
	if v.ssh != nil {
		_ = v.ssh.Close()
	}
	v.ssh, v.sshIP = guest, ip
	return guest, nil
}

func (v *vmInstance) Exec(ctx context.Context, req env.ExecRequest) (env.ExecSession, error) {
	s, err := v.openSSH(ctx)
	if err != nil {
		return nil, err
	}
	return s.Exec(ctx, req)
}

func (v *vmInstance) GetFile(ctx context.Context, path string) (io.ReadCloser, error) {
	s, err := v.openSSH(ctx)
	if err != nil {
		return nil, err
	}
	return s.GetFile(ctx, path)
}

func (v *vmInstance) PutFile(ctx context.Context, path string, r io.Reader, mode uint32) error {
	s, err := v.openSSH(ctx)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.PutFile(ctx, path, r, mode)
}

func (v *vmInstance) ListDir(ctx context.Context, path string) ([]env.FileInfo, error) {
	s, err := v.openSSH(ctx)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return s.ListDir(ctx, path)
}

func (*vmInstance) Metrics(context.Context) (env.Metrics, error) {
	return env.Metrics{}, env.ErrUnsupported
}
