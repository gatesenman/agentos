package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agentos/agentos/internal/env"
	"github.com/agentos/agentos/internal/env/providers/agentoslocal"
	"github.com/agentos/agentos/internal/env/providers/agentosremote"
	"github.com/agentos/agentos/internal/env/providers/android"
	dockerprov "github.com/agentos/agentos/internal/env/providers/docker"
	"github.com/agentos/agentos/internal/env/providers/hyperv"
	"github.com/agentos/agentos/internal/env/providers/iossim"
	"github.com/agentos/agentos/internal/env/providers/macosvm"
	sshprov "github.com/agentos/agentos/internal/env/providers/ssh"
	"github.com/agentos/agentos/internal/stacks"
)

// EnvPreset is a curated "quick create" machine template for the new
// virtual-computer wizard (GET /api/v1/env-presets). Machine only — no tool
// stacks. POST /api/v1/envs {"preset": id} provisions the environment with
// zero further input: name auto-generated, config/labels from the preset
// (any provided field overrides it). Stack on a preset (if any) is recorded
// as a suggestion only; clients install via POST /envs/{id}/stacks/{id}/install.
type EnvPreset struct {
	ID            string            `json:"id"`
	Provider      string            `json:"provider"`
	Category      string            `json:"category"` // system | desktop | import | agent | mobile | agentos | container | ai | ssh | vm
	Name          string            `json:"name"`
	NameEn        string            `json:"name_en"`
	Description   string            `json:"description"`
	DescriptionEn string            `json:"description_en"`
	Icon          string            `json:"icon"`      // logo key for the UI (agentos|docker|ssh|python|node|claude|browser|desktop)
	BaseName      string            `json:"base_name"` // auto names: "<base_name> 1", "<base_name> 2", ...
	Config        json.RawMessage   `json:"config"`
	Stack         string            `json:"stack,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	Tags          []string          `json:"tags,omitempty"` // short feature chips (zh)
	Note          string            `json:"note,omitempty"` // extra explanation (zh), e.g. SSH prerequisites
	Available     bool              `json:"available"`
	Reason        string            `json:"reason,omitempty"`     // why unavailable (zh)
	HelpURL       string            `json:"help_url,omitempty"`   // install/help link when unavailable
	AltPreset     string            `json:"alt_preset,omitempty"` // suggested compliant alternative when unavailable
	// 0.1.9
	FallbackNote   string `json:"fallback_note,omitempty"` // e.g. 经 WSL QEMU
	RepairAction   string `json:"repair_action,omitempty"` // hyperv-group
	CanRepairGroup bool   `json:"can_repair_group,omitempty"`
}

// PresetSSHAddr is the "本机 SSH" target (tests point it at an in-process sshd).
var PresetSSHAddr = "127.0.0.1:22"

const presetProbeTTL = 60 * time.Second

type probeResult struct {
	at     time.Time
	ok     bool
	reason string
}

type presetProber struct {
	mu    sync.Mutex
	cache map[string]probeResult
}

var presetProbes = &presetProber{cache: map[string]probeResult{}}

// probe runs fn at most once per TTL per key (provider availability is cached).
func (p *presetProber) probe(key string, fresh bool, fn func() (bool, string)) (bool, string) {
	p.mu.Lock()
	r, ok := p.cache[key]
	p.mu.Unlock()
	if ok && !fresh && time.Since(r.at) < presetProbeTTL {
		return r.ok, r.reason
	}
	okv, reason := fn()
	p.mu.Lock()
	p.cache[key] = probeResult{at: time.Now(), ok: okv, reason: reason}
	p.mu.Unlock()
	return okv, reason
}

func rawJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func hasVirtualDesktopTools() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	for _, b := range []string{"Xvfb", "x11vnc"} {
		if _, err := exec.LookPath(b); err != nil {
			return false
		}
	}
	return true
}

// presetList builds the curated presets with availability (cached probes).
// presetDefs returns curated machine presets without availability probes.
func (s *Server) presetDefs() []EnvPreset {
	localDesk := "host"
	deskName, deskDesc := "本机 Agent OS 实例（屏幕桌面）", "在本机启动一个独立的 Agent OS 实例（独立数据目录与端口），远程桌面使用本机屏幕。"
	deskNameEn, deskDescEn := "Local Agent OS instance (host desktop)", "A separate Agent OS instance on this machine (own data dir and port), desktop = this screen."
	if hasVirtualDesktopTools() {
		localDesk = "virtual"
		deskName, deskDesc = "本机 Agent OS 实例（虚拟桌面）", "在本机启动一个独立的 Agent OS 实例，带自己的虚拟桌面（Xvfb + x11vnc），智能体的图形界面互不干扰。"
		deskNameEn, deskDescEn = "Local Agent OS instance (virtual desktop)", "A separate Agent OS instance with its own virtual desktop (Xvfb + x11vnc)."
	}
	if runtime.GOOS == "windows" {
		deskName, deskDesc = "Windows 本机 Agent OS", "在本机启动独立的 Agent OS 实例，远程桌面使用 Windows 本机屏幕。一键创建，高级选项可改端口与数据目录。"
		deskNameEn, deskDescEn = "Windows local Agent OS", "Local Agent OS instance using this Windows screen. One-click create; advanced options for port and data dir."
	}
	sshHost, sshPortS, _ := net.SplitHostPort(PresetSSHAddr)
	sshPort, _ := strconv.Atoi(sshPortS)
	sshCfg := map[string]any{"host": sshHost, "port": sshPort, "user": sshprov.CurrentUser(), "host_key_policy": "tofu"}
	if k := sshprov.DefaultKeyPath(); k != "" {
		sshCfg["private_key_path"] = k
	}
	// Machine presets only (0.1.3+). Beginner one-click: defaults prefilled; customize folds advanced.
	// Tool/AI stacks: GET /tool-presets + POST /envs/{id}/stacks/{stack}/install.
	list := []EnvPreset{
		{ID: "agentos-desktop", Provider: agentoslocal.Type, Category: "agentos", Icon: "agentos",
			Name: deskName, NameEn: deskNameEn, Description: deskDesc, DescriptionEn: deskDescEn, BaseName: "Agent OS 实例",
			Config: rawJSON(map[string]any{"desktop": localDesk, "auto_start": true}), Tags: []string{"推荐", "智能体", "终端", "桌面"}},
		{ID: "agentos-remote", Provider: agentosremote.Type, Category: "agentos", Icon: "agentos-remote",
			Name: "远程 Agent OS（加入另一台电脑）", NameEn: "Remote Agent OS (enroll another PC)",
			Description: "登记另一台电脑：创建后显示一条加入命令，在目标机器上运行即可接入。", DescriptionEn: "Enroll another computer: run the shown join command on it.",
			BaseName: "远程电脑", Config: rawJSON(map[string]any{"desktop": "host"}), Tags: []string{"Windows", "Linux", "macOS"}},
		{ID: "docker-desktop", Provider: "docker", Category: "desktop", Icon: "desktop",
			Name: "Ubuntu Desktop（容器）· XFCE", NameEn: "Ubuntu Desktop (container) · XFCE",
			Description: "Docker 容器（非本机虚拟机）：Ubuntu 24.04 + XFCE 图形桌面（非控制台；面板/壁纸/文件管理器，VNC），2 核 / 4 GB。一键开通，不预装 AI 工具。", DescriptionEn: "Ubuntu 24.04 XFCE graphical desktop container (not a console; panel/wallpaper/file manager via VNC), 2 CPU / 4 GB. Machine only.",
			BaseName: "Ubuntu 桌面", Config: rawJSON(map[string]any{"desktop": true, "cpus": 2, "memory_mb": 4096}), Tags: []string{"推荐", "桌面", "Ubuntu"}},
		{ID: "docker-debian-desktop", Provider: "docker", Category: "desktop", Icon: "desktop",
			Name: "Debian 桌面（容器）· XFCE", NameEn: "Debian Desktop (container) · XFCE",
			Description: "Docker 容器：Debian 13（trixie）+ XFCE + Plank 底栏（浏览器/终端，贴近 AgentOS 机器人桌面），VNC，2 核 / 4 GB。首次创建会自动构建镜像（约数分钟至十几分钟）。", DescriptionEn: "Debian 13 (trixie) + XFCE + Plank dock container (browser/terminal, AgentOS bot desktop look) via VNC, 2 CPU / 4 GB. First create builds the image.",
			BaseName: "Debian 桌面", Config: rawJSON(map[string]any{
				"desktop": true, "cpus": 2, "memory_mb": 4096,
				"image": "localhost/agentos-debian-desktop:0.1.22",
			}), Tags: []string{"推荐", "桌面", "Debian"}},
		webtopPreset("docker-webtop", "Ubuntu XFCE", "ubuntu-xfce"),
		webtopPreset("docker-webtop-debian", "Debian XFCE", "debian-xfce"),
		webtopPreset("docker-webtop-alpine", "Alpine XFCE", "alpine-xfce"),
		webtopPreset("docker-webtop-fedora", "Fedora KDE", "fedora-kde"),
		androidAVDPreset(36, 16),
		androidAVDPreset(35, 15),
		androidAVDPreset(34, 14),
		{ID: "android-adb", Provider: android.Type, Category: "mobile", Icon: "desktop",
			Name: "Android 真机或模拟器", NameEn: "Android device or emulator",
			Description:   "为已授权的 Android 手机、平板或运行中的官方模拟器打开可操作的屏幕。",
			DescriptionEn: "Open the interactive screen of an authorized Android phone, tablet, or running emulator.",
			BaseName:      "Android", Config: rawJSON(map[string]any{"serial": ""}), Tags: []string{"Android", "ADB"},
			HelpURL: "https://developer.android.com/tools/adb"},
		{ID: "iossim-iphone", Provider: iossim.Type, Category: "mobile", Icon: "desktop",
			Name: "iPhone 模拟器（iOS）", NameEn: "iPhone Simulator (iOS)",
			Description:   "自动匹配并启动本机 Xcode 中的 iPhone 图形模拟器，支持内嵌屏幕流、点击/滑动、主屏幕按键与剪贴板输入。",
			DescriptionEn: "Select and boot a local Xcode iPhone Simulator with embedded screen streaming, touch gestures, Home/Lock keys, and text input.",
			BaseName:      "iPhone 模拟器", Config: rawJSON(map[string]any{"device_family": "iphone", "auto_boot": true}),
			Tags: []string{"iOS", "iPhone", "Xcode"}, HelpURL: "https://developer.apple.com/documentation/xcode/running-your-app-on-simulated-or-physical-devices"},
		{ID: "iossim-ipad", Provider: iossim.Type, Category: "mobile", Icon: "desktop",
			Name: "iPad 模拟器（iPadOS）", NameEn: "iPad Simulator (iPadOS)",
			Description:   "自动匹配并启动本机 Xcode 中的 iPad 图形模拟器，在桌面页查看和操作大屏 iPadOS 界面。",
			DescriptionEn: "Select and boot a local Xcode iPad Simulator with embedded screen streaming and touch/keyboard input.",
			BaseName:      "iPad 模拟器", Config: rawJSON(map[string]any{"device_family": "ipad", "auto_boot": true}),
			Tags: []string{"iPadOS", "iPad", "Xcode"}, HelpURL: "https://developer.apple.com/documentation/xcode/running-your-app-on-simulated-or-physical-devices"},
		{ID: "docker-python", Provider: "docker", Category: "container", Icon: "python",
			Name: "Python 3.12 沙箱镜像", NameEn: "Python 3.12 sandbox image",
			Description: "python:3.12-slim 隔离容器（镜像自带 Python，不另装 AI 工具）。", DescriptionEn: "Isolated python:3.12-slim container (image has Python; no extra tool install).",
			BaseName: "Python 沙箱", Config: rawJSON(map[string]any{"image": "python:3.12-slim", "cpus": 2, "memory_mb": 2048}), Tags: []string{"Python", "沙箱"}},
		{ID: "docker-node", Provider: "docker", Category: "container", Icon: "node",
			Name: "Node 22 沙箱镜像", NameEn: "Node 22 sandbox image",
			Description: "node:22 隔离容器（镜像自带 Node/npm，不另装 AI 工具）。", DescriptionEn: "Isolated node:22 container (image has Node/npm; no extra tool install).",
			BaseName: "Node 沙箱", Config: rawJSON(map[string]any{"image": "node:22", "cpus": 2, "memory_mb": 2048}), Tags: []string{"Node.js", "沙箱"}},
		{ID: "ssh-local", Provider: "ssh", Category: "ssh", Icon: "ssh",
			Name: "本机 SSH", NameEn: "Local SSH",
			Description:   fmt.Sprintf("通过 SSH 连接本机 %s（用户 %s，私钥 %s）。", PresetSSHAddr, sshCfg["user"], orDash(sshCfg["private_key_path"])),
			DescriptionEn: "Connect to this machine over SSH with your default key.",
			BaseName:      "本机 SSH", Config: rawJSON(sshCfg), Tags: []string{"终端", "文件", "SFTP"},
			Note: "本机需运行 SSH 服务，且该私钥已加入 ~/.ssh/authorized_keys。"},
		{ID: "ssh-remote", Provider: "ssh", Category: "ssh", Icon: "ssh",
			Name: "远程电脑（SSH）", NameEn: "Remote computer (SSH)",
			Description: "按地址和账户连接已有 Windows、Linux 或 Mac，使用终端、SFTP 和 SSH 隧道内的 VNC 桌面。无需在远程电脑安装 AgentOS。", DescriptionEn: "Connect an existing Windows, Linux or Mac by address and account. Use terminal, SFTP, or VNC over SSH. No AgentOS installation on the remote computer required.",
			BaseName: "远程 SSH 电脑", Config: rawJSON(map[string]any{"host": "", "port": 22, "user": "", "host_key_policy": "tofu"}),
			Tags: []string{"Windows", "Linux", "macOS"}},
		{ID: "hyperv-ubuntu-preinstalled", Provider: hyperv.Type, Category: "system", Icon: "desktop",
			Name: "Ubuntu 24.04 桌面 · 预装系统盘", NameEn: "Ubuntu 24.04 Desktop · Preinstalled",
			Description:   "自动下载并校验 Canonical 官方 GNOME 桌面系统盘（约 4.3 GiB），从独立副本开机。首次开机完成 Ubuntu 账号设置。",
			DescriptionEn: "Automatically download and verify Canonical's GNOME desktop disk (about 4.3 GiB) and boot a separate copy. Complete Ubuntu account setup on first boot.",
			BaseName:      "Ubuntu 预装桌面", Config: rawJSON(map[string]any{
				"guest_os": "ubuntu-24.04", "disk_image": hyperv.UbuntuDesktopDisk, "cpus": 4, "memory_mb": 8192,
			}), Tags: []string{"桌面", "预装", "Ubuntu"}},
		{ID: "hyperv-import-disk", Provider: hyperv.Type, Category: "import", Icon: "desktop",
			Name: "从虚拟磁盘创建", NameEn: "Create from a virtual disk",
			Description:   "复制并启动已安装系统的 VHDX，WSL QEMU 也可导入独立 QCOW2。保留源磁盘。",
			DescriptionEn: "Copy and boot a preinstalled VHDX or, with WSL QEMU, a standalone QCOW2. The source disk is kept.",
			BaseName:      "预装虚拟机", Config: rawJSON(map[string]any{
				"guest_os": "custom", "disk_image_path": "", "cpus": 4, "memory_mb": 8192,
			}), Tags: []string{"系统盘", "VHDX", "QCOW2"}},
		{ID: "hyperv-windows11-import-disk", Provider: hyperv.Type, Category: "import", Icon: "desktop",
			Name: "Windows 11 桌面 · 导入系统盘", NameEn: "Windows 11 Desktop · Import disk",
			Description:   "从你已有的 Windows 11 桌面系统盘副本启动。Hyper-V 使用 VHDX，WSL QEMU 也支持独立 QCOW2。",
			DescriptionEn: "Boot a copy of your existing Windows 11 desktop disk. Use VHDX with Hyper-V or VHDX or standalone QCOW2 with WSL QEMU.",
			BaseName:      "Windows 11 预装桌面", Config: rawJSON(map[string]any{
				"guest_os": "windows-11", "disk_image_path": "", "cpus": 4, "memory_mb": 8192, "generation": 2,
			}), Tags: []string{"Windows", "VHDX", "QCOW2"}},
		{ID: "hyperv-windows10-import-disk", Provider: hyperv.Type, Category: "import", Icon: "desktop",
			Name: "Windows 10 桌面 · 导入系统盘", NameEn: "Windows 10 Desktop · Import disk",
			Description:   "从已有 Windows 10 桌面系统盘启动。使用与源盘相同的固件类型，可导入 UEFI 或传统 BIOS 系统盘。",
			DescriptionEn: "Boot an existing Windows 10 desktop disk. Match the firmware to the source disk: UEFI or legacy BIOS.",
			BaseName:      "Windows 10 预装桌面", Config: rawJSON(map[string]any{
				"guest_os": hyperv.GuestWindows10, "disk_image_path": "", "cpus": 4, "memory_mb": 4096, "generation": 2,
			}), Tags: []string{"Windows", "VHDX", "QCOW2"}},
		{ID: "hyperv-ubuntu-2404", Provider: hyperv.Type, Category: "system", Icon: "desktop",
			Name: "本地虚拟机 · Ubuntu 24.04 桌面", NameEn: "Local VM · Ubuntu 24.04 Desktop",
			Description: "自动下载 Canonical 官方镜像（约 6 GB），无人值守安装 Ubuntu 24.04 LTS GNOME 桌面。", DescriptionEn: "Automatically download Canonical's official image (about 6 GB) and install Ubuntu 24.04 LTS with the GNOME desktop.",
			BaseName: "Ubuntu 本地虚拟机", Config: rawJSON(map[string]any{
				"guest_os": "ubuntu-24.04", "cpus": 8, "memory_mb": 16384, "disk_gb": 80,
				"generation": 2, "secure_boot": "off", "enable_vnc": true, "language": "zh-CN",
				"iso_url": hyperv.UbuntuDesktopISOURL,
			}), Tags: []string{"推荐", "桌面", "全自动安装", "在线下载"},
			Note: "这是完整本地虚拟机（非 Docker 容器）。首次约下载 6 GB 官方镜像（应用内断点续传，缓存后复用），安装约 10–25 分钟，全程无需跳转浏览器；账户密码在概览页显示。需启用 Hyper-V，或以 WSL QEMU 回退。"},
		{ID: "hyperv-windows11", Provider: hyperv.Type, Category: "system", Icon: "desktop",
			Name: "本地虚拟机 · Windows 11 桌面", NameEn: "Local VM · Windows 11 Desktop",
			Description: "自动下载微软官方镜像（约 6.9 GiB），无人值守安装 Windows 11 企业评估版桌面（简体中文，90 天）。", DescriptionEn: "Automatically download Microsoft's official image (about 6.9 GiB) and install the Windows 11 Enterprise Evaluation desktop (Simplified Chinese, 90 days).",
			BaseName: "Windows 本地虚拟机", Config: rawJSON(map[string]any{
				"guest_os": "windows-11", "cpus": 8, "memory_mb": 16384, "disk_gb": 100,
				"generation": 2, "secure_boot": "on", "enable_vnc": true, "language": "zh-CN",
			}), Tags: []string{"桌面", "全自动安装", "在线下载", "Windows"},
			Note: "首次约下载 6.9 GiB 评估版镜像。需要 Windows 宿主和 Hyper-V 或 WSL/QEMU。安装耗时取决于网络及宿主性能。"},
		{ID: "macos-vm-template", Provider: macosvm.Type, Category: "import", Icon: "desktop",
			Name: "macOS 桌面 · 本地模板克隆", NameEn: "macOS Desktop · Local template clone",
			Description:   "在 Apple Silicon Mac 上通过 Virtualization.framework（Tart）秒级克隆本机已用 Apple 官方 IPSW 初始化的 macOS 桌面模板，保留原模板。4 vCPU / 8 GB。",
			DescriptionEn: "APFS copy-on-write clone of a local Apple-IPSW macOS desktop template via Virtualization.framework (Tart) on Apple Silicon. Keeps the template intact. 4 vCPU / 8 GB.",
			BaseName:      "macOS 桌面", Config: rawJSON(map[string]any{
				"template": "", "cpus": 4, "memory_mb": 8192, "display": "1440x900", "headless_vnc": true,
			}), Tags: []string{"macOS", "桌面", "Apple Silicon"}, AltPreset: "ssh-mac",
			Note: "需物理 Apple Silicon Mac（不支持无嵌套虚拟化的虚拟机宿主）及 Tart；仅克隆本机由 Apple 官方 IPSW 创建的模板，不使用第三方预打包磁盘。"},
		{ID: "macos-vm-ipsw", Provider: macosvm.Type, Category: "system", Icon: "desktop",
			Name: "macOS 桌面 · Apple 官方镜像", NameEn: "macOS Desktop · Official Apple image",
			Description:   "Tart 自动下载 Apple 官方恢复镜像（约 13–17 GB）并安装。需要支持虚拟化的 Apple Silicon Mac，首次开机完成 macOS 设置。",
			DescriptionEn: "Tart automatically downloads and installs Apple's official recovery image (about 13–17 GB). Requires Apple Silicon virtualization. Complete macOS setup on first boot.",
			BaseName:      "macOS 本地虚拟机", Config: rawJSON(map[string]any{
				"ipsw_path": "latest", "cpus": 4, "memory_mb": 8192, "disk_gb": 60, "display": "1440x900", "headless_vnc": true,
			}), Tags: []string{"macOS", "桌面", "Apple 官方 IPSW"}, AltPreset: "ssh-mac",
			Note: "使用 Tart 选择的最新恢复镜像。虚拟机分配 4 vCPU、8 GB 内存和 60 GB 虚拟磁盘，首次创建耗时取决于下载速度。"},
		{ID: "hyperv-macos", Provider: hyperv.Type, Category: "vm", Icon: "desktop",
			Name: "本地虚拟机 · macOS（不可用）", NameEn: "Local VM · macOS (unavailable)",
			Description: "Apple 许可只允许在 Apple 硬件上运行 macOS 虚拟机，Windows 电脑无法合规创建。可改用「远程 Mac（SSH + 屏幕共享）」接入你自己的 Mac。", DescriptionEn: "Apple's license only allows macOS VMs on Apple hardware. Connect your own Mac instead (SSH + Screen Sharing).",
			BaseName: "macOS 虚拟机", Config: rawJSON(map[string]any{"guest_os": "macos"}),
			Tags: []string{"macOS", "不可用"}, AltPreset: "ssh-mac"},
		{ID: "ssh-mac", Provider: "ssh", Category: "ssh", Icon: "ssh",
			Name: "远程 Mac（SSH + 屏幕共享桌面）", NameEn: "Remote Mac (SSH + Screen Sharing desktop)",
			Description: "接入你自己的 Mac 电脑桌面：终端、文件（SFTP）与 macOS「屏幕共享」桌面（经 SSH 隧道，内嵌桌面页签）。在 Mac 上打开「系统设置 → 通用 → 共享」中的「远程登录」和「屏幕共享」。Windows 上无法合规运行本地 macOS 虚拟机（Apple 许可）。", DescriptionEn: "Your own Mac desktop via Screen Sharing (SSH tunnel) + terminal/files. Local macOS VMs are not licensed on Windows.",
			BaseName: "远程 Mac", Config: rawJSON(map[string]any{"host": "", "port": 22, "user": "", "os": "darwin", "vnc_port": 5900, "host_key_policy": "tofu"}),
			Tags: []string{"macOS", "桌面", "屏幕共享"},
			Note: "填写 Mac 的地址、用户名与密码（或私钥）。桌面页签使用 Apple 屏幕共享认证，显示完整 macOS 桌面（非控制台）。"},
		{ID: "hyperv-fedora", Provider: hyperv.Type, Category: "system", Icon: "desktop",
			Name: "本地虚拟机 · Fedora 44 Xfce 桌面", NameEn: "Local VM · Fedora 44 Xfce Desktop",
			Description: "自动下载 Fedora 44 官方安装镜像（约 1.1 GiB）和软件包，无人值守安装 Xfce 桌面。", DescriptionEn: "Automatically download the official Fedora 44 installer (about 1.1 GiB) and packages and install the Xfce desktop.",
			BaseName: "Fedora 本地虚拟机", Config: rawJSON(map[string]any{
				"guest_os": "fedora-workstation", "cpus": 8, "memory_mb": 16384, "disk_gb": 80,
				"generation": 2, "secure_boot": "off", "enable_vnc": true, "language": "zh-CN",
				"iso_url": hyperv.FedoraWorkstationISOURL,
			}), Tags: []string{"桌面", "全自动安装", "在线下载", "Fedora"},
			Note: "需要 Windows 宿主和 Hyper-V 或 WSL/QEMU。安装时会联网下载 Xfce 桌面软件包。"},
		// 高级/终端容器（非桌面主路径）：排在全部桌面 VM 卡片之后
		{ID: "docker-ubuntu-server", Provider: "docker", Category: "container", Icon: "docker",
			Name: "Ubuntu Server（高级 · 终端）", NameEn: "Ubuntu Server (advanced · terminal)",
			Description: "ubuntu:24.04 无图形界面服务器容器，1 核 / 2 GB。仅适合脚本/终端；日常请优先选上方桌面预设。", DescriptionEn: "ubuntu:24.04 console-only container. Prefer desktop presets above for daily use.",
			BaseName: "Ubuntu 服务器", Config: rawJSON(map[string]any{"image": "ubuntu:24.04", "cpus": 1, "memory_mb": 2048}), Tags: []string{"高级", "终端", "Ubuntu"}},
		{ID: "docker-alpine", Provider: "docker", Category: "container", Icon: "docker",
			Name: "Alpine Linux（轻量终端）", NameEn: "Alpine Linux (lightweight terminal)",
			Description: "使用 Docker Hub 官方 Alpine 3.23 镜像，适合临时命令和文件操作。1 核 / 512 MB。", DescriptionEn: "Official Alpine 3.23 image from Docker Hub for shell and file work. 1 CPU / 512 MB.",
			BaseName: "Alpine 容器", Config: rawJSON(map[string]any{"image": "alpine:3.23", "cpus": 1, "memory_mb": 512}), Tags: []string{"终端", "官方镜像", "Alpine"}},
		{ID: "docker-debian", Provider: "docker", Category: "container", Icon: "docker",
			Name: "Debian（高级 · 终端）", NameEn: "Debian (advanced · terminal)",
			Description: "debian:bookworm-slim 轻量无桌面容器，1 核 / 1 GB。", DescriptionEn: "debian:bookworm-slim console-only lightweight container.",
			BaseName: "Debian", Config: rawJSON(map[string]any{"image": "debian:bookworm-slim", "cpus": 1, "memory_mb": 1024}), Tags: []string{"高级", "终端", "Debian"}},
		{ID: "docker-fedora", Provider: "docker", Category: "container", Icon: "docker",
			Name: "Fedora（高级 · 终端）", NameEn: "Fedora (advanced · terminal)",
			Description: "fedora:40 无图形界面容器，1 核 / 2 GB。需要 Fedora 桌面请选「本地虚拟机 · Fedora 44 Xfce 桌面」。", DescriptionEn: "fedora:40 console-only. For a Fedora desktop use the local Fedora Xfce VM.",
			BaseName: "Fedora", Config: rawJSON(map[string]any{"image": "fedora:40", "cpus": 1, "memory_mb": 2048}), Tags: []string{"高级", "终端", "Fedora"}},
		// VirtualBox still not implemented — grey tip only.
		{ID: "virtualbox", Provider: "virtualbox", Category: "vm", Icon: "desktop",
			Name: "VirtualBox 虚拟机", NameEn: "VirtualBox virtual machine",
			Description: "通过 VirtualBox 创建虚拟机（尚未接入；请用本机虚拟机 Hyper-V 或 Docker）。", DescriptionEn: "VirtualBox not wired yet; use Hyper-V or Docker.",
			BaseName: "VirtualBox", Config: rawJSON(map[string]any{}), Tags: []string{"跨平台", "即将支持"}},
	}
	return append(append(list, agentPresets()...), aiPresets()...)
}

func androidAVDPreset(apiLevel, version int) EnvPreset {
	name := fmt.Sprintf("Android %d · Pixel 6", version)
	return EnvPreset{
		ID: fmt.Sprintf("android-avd-%d", apiLevel), Provider: android.AVDType, Category: "mobile", Icon: "desktop",
		Name: name, NameEn: name, BaseName: name,
		Description:   "下载 Google 官方系统镜像，启动有完整主屏幕的虚拟手机。应用和数据按设备保存。",
		DescriptionEn: "Download the official Google system image and boot a virtual phone with a full home screen. Apps and data are kept per device.",
		Config:        rawJSON(map[string]int{"api_level": apiLevel}), Tags: []string{"Android", "Google APIs"},
		HelpURL: "https://developer.android.com/studio/run/emulator-acceleration", AltPreset: "android-adb",
	}
}

func webtopPreset(id, desktop, tag string) EnvPreset {
	name := "Webtop · " + desktop
	return EnvPreset{ID: id, Provider: "docker", Category: "desktop", Icon: "desktop",
		Name: name, NameEn: name, BaseName: name, Tags: []string{"桌面", "Docker"},
		Description:   "拉取预装图形桌面，使用本机浏览器打开。桌面数据保存在独立卷。",
		DescriptionEn: "Pull a ready-made graphical desktop and open it in a local browser. Desktop data has its own volume.",
		Config: rawJSON(dockerprov.Config{
			Image: "lscr.io/linuxserver/webtop:" + tag, NativeCommand: true, ServicePort: 3000,
			ShmMB: 1024, DataDirs: []string{"/config"},
		})}
}

// Published images provide the app and its startup command. AgentOS creates
// separate containers and volumes and publishes app ports on loopback.
func appPreset(category, id, name, description, descriptionEn string, cfg dockerprov.Config) EnvPreset {
	return EnvPreset{ID: "docker-" + id, Provider: "docker", Category: category, Icon: "docker",
		Name: name, NameEn: name, BaseName: name, Description: description,
		DescriptionEn: descriptionEn, Config: rawJSON(cfg)}
}

func agentPresets() []EnvPreset {
	return []EnvPreset{
		appPreset("agent", "agent-zero", "Agent Zero",
			"自带 Linux XFCE 桌面、浏览器和文件工作区。创建后在概览打开应用，按向导连接模型。",
			"Includes a Linux XFCE desktop, browser and file workspace. Open the app from Overview and connect a model in setup.",
			dockerprov.Config{
				Image:         "agent0ai/agent-zero@sha256:0490714bf25bf481ea50d59ead21acec04344cee410a86b4e159908cb92ed8a2",
				NativeCommand: true, ServicePort: 80, ShmMB: 1024, DataDirs: []string{"/a0/usr"},
			}),
		appPreset("agent", "flowise", "Flowise",
			"可视化搭建智能体和模型工作流。创建后在概览打开应用，创建管理员账号，再连接模型。",
			"Build agents and model workflows visually. Open the app from Overview, create an administrator account, then connect a model.",
			dockerprov.Config{
				Image:         "flowiseai/flowise@sha256:cf880b17b1290fbaebebc76c33954bde67b3775aff95feec72a1d060cc81e43d",
				NativeCommand: true, ServicePort: 3000, DataDirs: []string{"/home/node"},
			}),
	}
}

func aiPresets() []EnvPreset {
	preset := func(id, name, description, descriptionEn string, cfg dockerprov.Config) EnvPreset {
		return appPreset("ai", id, name, description, descriptionEn, cfg)
	}
	return []EnvPreset{
		preset("jupyterlab", "JupyterLab",
			"预装 NumPy、pandas、SciPy 和 scikit-learn。用终端里的 jupyter server list 查看访问令牌。", "Includes NumPy, pandas, SciPy and scikit-learn. Run jupyter server list in the terminal for the access token.",
			dockerprov.Config{Image: "quay.io/jupyter/scipy-notebook:python-3.12", NativeCommand: true, ServicePort: 8888, DataDirs: []string{"/home/jovyan/work"}}),
		preset("pytorch-notebook", "PyTorch · Jupyter",
			"CPU 版 PyTorch Notebook。用终端里的 jupyter server list 查看访问令牌。", "CPU PyTorch notebooks. Run jupyter server list in the terminal for the access token.",
			dockerprov.Config{Image: "quay.io/jupyter/pytorch-notebook:python-3.12", NativeCommand: true, ServicePort: 8888, ShmMB: 1024, DataDirs: []string{"/home/jovyan/work"}}),
		preset("pytorch", "PyTorch · NVIDIA CUDA",
			"预装 PyTorch 和 CUDA 的训练终端，需要 Docker 能访问 NVIDIA GPU。", "Training terminal with PyTorch and CUDA. Requires NVIDIA GPU access in Docker.",
			dockerprov.Config{Image: "pytorch/pytorch:2.14.1-cuda12.6-cudnn9-runtime", GPU: true, ShmMB: 1024, DataDirs: []string{"/workspace"}}),
		preset("tensorflow", "TensorFlow · Jupyter",
			"在浏览器用 Notebook 运行 TensorFlow，支持 CPU。用终端里的 jupyter server list 查看访问令牌。", "TensorFlow notebooks with CPU support. Run jupyter server list in the terminal for the access token.",
			dockerprov.Config{Image: "tensorflow/tensorflow:2.22.0-jupyter", NativeCommand: true, ServicePort: 8888, DataDirs: []string{"/tf"}}),
		preset("ollama", "Ollama · CPU",
			"本地模型服务，可从终端拉取所需模型。", "Local model server. Pull models from the terminal as needed.",
			dockerprov.Config{Image: "ollama/ollama:0.40.22", NativeCommand: true, ServicePort: 11434, DataDirs: []string{"/root/.ollama"}}),
		preset("ollama-gpu", "Ollama · NVIDIA GPU",
			"GPU 加速的本地模型服务，需要 Docker 能访问 NVIDIA GPU。", "GPU-accelerated local models. Requires NVIDIA GPU access in Docker.",
			dockerprov.Config{Image: "ollama/ollama:0.40.22", NativeCommand: true, GPU: true, ServicePort: 11434, DataDirs: []string{"/root/.ollama"}}),
		preset("vllm", "vLLM · NVIDIA GPU",
			"OpenAI 兼容推理服务，首次启动下载 Qwen2.5-0.5B。需要 NVIDIA GPU，可在创建前修改模型和参数。", "OpenAI-compatible inference. Downloads Qwen2.5-0.5B on first start. Requires NVIDIA; customize the model and arguments before creating.",
			dockerprov.Config{Image: "vllm/vllm-openai:v0.33.0", NativeCommand: true, GPU: true, ShmMB: 1024,
				ServicePort: 8000, Args: []string{"--model", "Qwen/Qwen2.5-0.5B-Instruct", "--max-model-len", "4096"}, DataDirs: []string{"/root/.cache/huggingface"}}),
		preset("open-webui", "Open WebUI",
			"浏览器对话工作台。首次打开创建管理员，再连接可访问的模型服务。", "Browser chat workspace. Create the first admin, then connect a reachable model server.",
			dockerprov.Config{Image: "ghcr.io/open-webui/open-webui:main", NativeCommand: true, ServicePort: 8080, DataDirs: []string{"/app/backend/data"}}),
		preset("n8n", "n8n",
			"带 AI 节点的工作流编辑器。首次打开创建所有者账号。", "Workflow editor with AI nodes. Create the owner account on first use.",
			dockerprov.Config{Image: "docker.n8n.io/n8nio/n8n:latest", NativeCommand: true, ServicePort: 5678, DataDirs: []string{"/home/node/.n8n"}}),
		preset("comfyui", "ComfyUI · NVIDIA GPU",
			"图像生成工作流。使用社区镜像，需要支持 CUDA 13 的 NVIDIA 驱动，启动后添加模型。", "Image generation workflows. Uses a community image and needs NVIDIA drivers supporting CUDA 13. Add models after startup.",
			dockerprov.Config{Image: "yanwk/comfyui-boot:cu130-slim-v2", NativeCommand: true, GPU: true, ShmMB: 1024, ServicePort: 8188,
				DataDirs: []string{"/root/ComfyUI/models", "/root/ComfyUI/input", "/root/ComfyUI/output", "/root/ComfyUI/user", "/root/ComfyUI/custom_nodes"}}),
	}
}

// presetList builds the curated presets with availability (cached probes).
func (s *Server) presetList(ctx context.Context, fresh bool) []EnvPreset {
	list := s.presetDefs()
	sshHost, sshPortS, _ := net.SplitHostPort(PresetSSHAddr)
	sshPort, _ := strconv.Atoi(sshPortS)
	sshCfg := map[string]any{"host": sshHost, "port": sshPort, "user": sshprov.CurrentUser(), "host_key_policy": "tofu"}
	if k := sshprov.DefaultKeyPath(); k != "" {
		sshCfg["private_key_path"] = k
	}
	// availability
	var wg sync.WaitGroup
	var dockerOK, sshOK, avdOK bool
	var dockerWhy, sshWhy, avdWhy string
	wg.Add(3)
	go func() {
		defer wg.Done()
		avdOK, avdWhy = probeAndroidAVD(ctx, fresh)
	}()
	go func() {
		defer wg.Done()
		dockerOK, dockerWhy = probeDocker(ctx, fresh)
	}()
	go func() {
		defer wg.Done()
		sshOK, sshWhy = presetProbes.probe("ssh:"+PresetSSHAddr, fresh, func() (bool, string) {
			cn, err := net.DialTimeout("tcp", PresetSSHAddr, 1500*time.Millisecond)
			if err != nil {
				return false, "本机未运行 SSH 服务（" + PresetSSHAddr + "）"
			}
			cn.Close()
			if sshCfg["private_key_path"] == nil {
				return false, "未找到 ~/.ssh/id_ed25519 或 id_rsa 私钥"
			}
			p, _ := env.Get("ssh")
			c, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if err := p.Test(c, rawJSON(sshCfg)); err != nil {
				return false, "SSH 登录失败：" + shortErr(err)
			}
			return true, ""
		})
	}()
	wg.Wait()
	// Hyper-V Detect is expensive (PowerShell); run at most once per list build.
	hvDetect := hyperv.DetectResult{}
	hvProbed := false
	ensureHV := func() hyperv.DetectResult {
		if !hvProbed {
			hvDetect = hyperv.Detect(context.Background())
			hvProbed = true
			// keep probe cache in sync with the Detect we just paid for
			ok, why := hvDetect.Available, hvDetect.Reason
			if !ok && why == "" {
				why = "未检测到 Hyper-V / WSL QEMU。可改用 Docker 容器或本机 Agent OS"
			}
			if !ok {
				ok = false
			} else {
				why = ""
			}
			presetProbes.mu.Lock()
			presetProbes.cache["hyperv"] = probeResult{at: time.Now(), ok: ok, reason: why}
			presetProbes.mu.Unlock()
		}
		return hvDetect
	}
	for i := range list {
		p := &list[i]
		p.Available = true
		if _, ok := env.Get(p.Provider); !ok {
			p.Available, p.Reason = false, "该环境类型未启用"
			continue
		}
		switch p.Provider {
		case android.Type:
			p.Available, p.Reason = android.Available()
		case android.AVDType:
			p.Available, p.Reason = avdOK, avdWhy
		case iossim.Type, macosvm.Type:
			s.applyProviderAvailability(ctx, p, false)
		case "docker":
			p.Available, p.Reason = dockerOK, dockerWhy
			if !dockerOK {
				p.HelpURL = "https://docs.docker.com/desktop/setup/install/windows-install/"
				p.AltPreset = "agentos-desktop"
			}
		case "ssh":
			if p.ID == "ssh-mac" || p.ID == "ssh-remote" { // user supplies the address
				break
			}
			p.Available, p.Reason = sshOK, sshWhy
		case hyperv.Type:
			if p.ID == "hyperv-macos" {
				p.Available = false
				if hyperv.CapMacGuestHost() {
					p.Reason = "在 Apple Silicon Mac 上请使用「macOS 桌面 · 本地模板克隆」或「本地虚拟机 · macOS（Apple 官方 IPSW）」。"
					p.AltPreset = "macos-vm-template"
				} else {
					p.Reason = "Apple 许可仅允许在 Apple 硬件上运行 macOS 虚拟机，Windows 主机无法合规创建。推荐改用「远程 Mac（SSH + 屏幕共享）」。"
				}
				p.HelpURL = "https://www.apple.com/legal/sla/"
				break
			}
			ok, why := presetProbes.probe("hyperv", fresh, detectHyperV)
			if fresh || !hvProbed {
				// prefer one Detect; probe() may have already run detectHyperV which Detects again —
				// ensureHV de-dupes further calls in this list build.
				_ = ensureHV()
				ok, why = presetProbes.cache["hyperv"].ok, presetProbes.cache["hyperv"].reason
			}
			p.Available, p.Reason = ok, why
			d := ensureHV()
			if d.FallbackNote != "" {
				p.FallbackNote = d.FallbackNote
				if p.Note == "" {
					p.Note = d.FallbackNote
				} else if !strings.Contains(p.Note, d.FallbackNote) {
					p.Note = p.Note + " · " + d.FallbackNote
				}
			}
			if d.CanRepairGroup {
				p.CanRepairGroup = true
				p.RepairAction = "hyperv-group"
			}
			if !ok {
				p.HelpURL = "https://learn.microsoft.com/windows-server/virtualization/hyper-v/get-started/install-hyper-v"
				if d.CanRepairGroup {
					p.Reason = d.Reason
					if p.Reason == "" {
						p.Reason = "当前账户不在「Hyper-V Administrators」组。可一键修复，或使用 WSL QEMU 回退。"
					}
				}
			}
		case "virtualbox":
			ok, why := presetProbes.probe("virtualbox", fresh, detectVirtualBox)
			p.Available, p.Reason = ok, why
			if !ok {
				p.HelpURL = "https://www.virtualbox.org/"
			}
		}
	}
	return list
}

// detectHyperV uses the hyperv provider probe (Hyper-V or WSL QEMU fallback).
func detectHyperV() (bool, string) {
	d := hyperv.Detect(context.Background())
	if d.Available {
		return true, ""
	}
	why := d.Reason
	if why == "" {
		why = "未检测到 Hyper-V / WSL QEMU。可改用 Docker 容器或本机 Agent OS"
	}
	return false, why
}

func detectVirtualBox() (bool, string) {
	if _, err := exec.LookPath("VBoxManage"); err == nil {
		return false, "已检测到 VirtualBox，但 AgentOS 尚未接入该类型（请用 Docker 或远程 Agent OS）"
	}
	return false, "未检测到 VirtualBox（VBoxManage）。安装后仍将置灰直至后续版本接入"
}

func orDash(v any) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return "—"
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func (s *Server) findPreset(ctx context.Context, id string) (EnvPreset, bool) {
	return s.findPresetOpt(ctx, id, false)
}

// findPresetOpt resolves one preset and probes only that provider.
// It must not call presetList (Hyper-V Detect would block docker-desktop create for tens of seconds).
func (s *Server) findPresetOpt(ctx context.Context, id string, fresh bool) (EnvPreset, bool) {
	pr, ok := s.presetByID(id)
	if !ok {
		return EnvPreset{}, false
	}
	s.applyProviderAvailability(ctx, &pr, fresh)
	return pr, true
}

// presetByID returns a copy of the static preset definition (no availability probes).
func (s *Server) presetByID(id string) (EnvPreset, bool) {
	for _, p := range s.presetDefs() {
		if p.ID == id {
			return p, true
		}
	}
	return EnvPreset{}, false
}

func probeDocker(ctx context.Context, fresh bool) (bool, string) {
	return presetProbes.probe("docker", fresh, func() (bool, string) {
		p, ok := env.Get("docker")
		if !ok {
			return false, "未启用 Docker 支持"
		}
		c, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		if err := p.Test(c, json.RawMessage(`{}`)); err != nil {
			return false, "无法连接 Docker 引擎。请确认管理端的 Docker 正在运行。详情：" + shortErr(err)
		}
		return true, ""
	})
}

// applyProviderAvailability sets Available/Reason for a single preset using the probe cache.
func probeAndroidAVD(ctx context.Context, fresh bool) (bool, string) {
	return presetProbes.probe(android.AVDType, fresh, func() (bool, string) { return android.AVDAvailable(ctx) })
}

func (s *Server) applyProviderAvailability(ctx context.Context, pr *EnvPreset, fresh bool) {
	if pr == nil {
		return
	}
	pr.Available = true
	if _, ok := env.Get(pr.Provider); !ok {
		pr.Available, pr.Reason = false, "该环境类型未启用"
		return
	}
	switch pr.Provider {
	case android.Type:
		pr.Available, pr.Reason = android.Available()
	case android.AVDType:
		pr.Available, pr.Reason = probeAndroidAVD(ctx, fresh)
	case iossim.Type:
		pr.Available, pr.Reason = presetProbes.probe(iossim.Type, fresh, iossim.Available)
	case macosvm.Type:
		pr.Available, pr.Reason = presetProbes.probe(macosvm.Type, fresh, macosvm.Available)
		pr.HelpURL = "https://tart.run/"
	case "docker":
		pr.Available, pr.Reason = probeDocker(ctx, fresh)
		if !pr.Available {
			pr.HelpURL = "https://docs.docker.com/desktop/setup/install/windows-install/"
			pr.AltPreset = "agentos-desktop"
		}
	case "ssh":
		if pr.ID == "ssh-mac" || pr.ID == "ssh-remote" {
			return
		}
		ok, why := presetProbes.probe("ssh:"+PresetSSHAddr, fresh, func() (bool, string) {
			cn, err := net.DialTimeout("tcp", PresetSSHAddr, 1500*time.Millisecond)
			if err != nil {
				return false, "本机未运行 SSH 服务（" + PresetSSHAddr + "）"
			}
			cn.Close()
			sshHost, sshPortS, _ := net.SplitHostPort(PresetSSHAddr)
			sshPort, _ := strconv.Atoi(sshPortS)
			sshCfg := map[string]any{"host": sshHost, "port": sshPort, "user": sshprov.CurrentUser(), "host_key_policy": "tofu"}
			if k := sshprov.DefaultKeyPath(); k == "" {
				return false, "未找到 ~/.ssh/id_ed25519 或 id_rsa 私钥"
			} else {
				sshCfg["private_key_path"] = k
			}
			p, _ := env.Get("ssh")
			c, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if err := p.Test(c, rawJSON(sshCfg)); err != nil {
				return false, "SSH 登录失败：" + shortErr(err)
			}
			return true, ""
		})
		pr.Available, pr.Reason = ok, why
	case hyperv.Type:
		if pr.ID == "hyperv-macos" {
			pr.Available = false
			if hyperv.CapMacGuestHost() {
				pr.Reason = "在 Apple Silicon Mac 上可使用本地 macOS 模板或 Apple 官方 IPSW 预设。"
			} else {
				pr.Reason = "Apple 许可仅允许在 Apple 硬件上运行 macOS 虚拟机，Windows 主机无法合规创建。推荐改用「远程 Mac（SSH + 屏幕共享）」。"
			}
			pr.HelpURL = "https://www.apple.com/legal/sla/"
			pr.AltPreset = "ssh-mac"
			return
		}
		ok, why := presetProbes.probe("hyperv", fresh, detectHyperV)
		pr.Available, pr.Reason = ok, why
		d := hyperv.Detect(context.Background())
		if d.FallbackNote != "" {
			pr.FallbackNote = d.FallbackNote
		}
		if d.CanRepairGroup {
			pr.CanRepairGroup = true
			pr.RepairAction = "hyperv-group"
		}
		if !ok {
			pr.HelpURL = "https://learn.microsoft.com/windows-server/virtualization/hyper-v/get-started/install-hyper-v"
		}
	case "virtualbox":
		ok, why := presetProbes.probe("virtualbox", fresh, detectVirtualBox)
		pr.Available, pr.Reason = ok, why
	case agentoslocal.Type, agentosremote.Type:
		pr.Available = true
	}
}

// uniqueEnvName returns "<base> N" with the smallest N not used by an environment.
func (s *Server) uniqueEnvName(ctx context.Context, base string) string {
	used := map[string]bool{}
	if rows, err := s.envs.es.ListEnvs(ctx); err == nil {
		for _, r := range rows {
			used[r.Name] = true
		}
	}
	base = strings.TrimSpace(base)
	if base == "" {
		base = "环境"
	}
	for i := 1; ; i++ {
		n := base + " " + strconv.Itoa(i)
		if !used[n] {
			return n
		}
	}
}

// mergeConfigOver overlays the keys of over onto base (both JSON objects).
func mergeConfigOver(base, over json.RawMessage) (json.RawMessage, error) {
	m := map[string]any{}
	if len(base) > 0 && string(base) != "null" {
		if err := json.Unmarshal(base, &m); err != nil {
			return nil, err
		}
	}
	if len(over) > 0 && string(over) != "null" {
		o := map[string]any{}
		if err := json.Unmarshal(over, &o); err != nil {
			return nil, err
		}
		for k, v := range o {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

func (s *Server) routesPresets(mux *http.ServeMux, authed func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/v1/settings/docker-engine", authed(func(w http.ResponseWriter, r *http.Request) {
		ok, reason := probeDocker(r.Context(), r.URL.Query().Get("refresh") == "1")
		writeJSON(w, 200, map[string]any{"available": ok, "reason": reason})
	}))
	// GET /api/v1/env-presets[?refresh=1] — machine (虚拟电脑) presets only
	mux.Handle("GET /api/v1/env-presets", authed(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.presetList(r.Context(), r.URL.Query().Get("refresh") == "1"))
	}))
	// GET /api/v1/tool-presets — install-onto-machine catalog (same as GET /stacks)
	mux.Handle("GET /api/v1/tool-presets", authed(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, stacks.Views())
	}))
}
