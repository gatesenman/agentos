//go:build windows

package hyperv

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/agentos/agentos/internal/env"
)

// Hold through the synchronous configuration save so another provisioning
// goroutine cannot select the same pair before it is visible in the store.
var qemuPortMu sync.Mutex

func detectQEMUWSLPlatform(ctx context.Context) DetectResult {
	listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	list, err := exec.CommandContext(listCtx, "wsl.exe", "--list", "--quiet").Output()
	cancel()
	if err != nil {
		return DetectResult{Reason: "无法枚举 WSL 发行版。请安装 Ubuntu WSL2 和 qemu-system-x86。"}
	}
	ctx, cancel = context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var timedOut string
	for _, distro := range wslDistroNames(list) {
		// Starting a stopped WSL distro can take longer than the probe itself.
		probeCtx, stop := context.WithTimeout(ctx, 25*time.Second)
		out, err := wslRun(probeCtx, distro, "sh", "-c", "command -v qemu-system-x86_64")
		if probeCtx.Err() == context.DeadlineExceeded {
			timedOut = distro
		}
		stop()
		if err == nil && len(bytes.TrimSpace(out)) != 0 {
			return DetectResult{Available: true, Version: strings.TrimSpace(string(out)), Backend: BackendQEMUWSL, wslDistro: distro}
		}
		if ctx.Err() != nil {
			break
		}
	}
	if timedOut != "" {
		return DetectResult{Reason: fmt.Sprintf("启动 WSL 发行版 %s 超时。请在终端启动该发行版后重试。", timedOut)}
	}
	return DetectResult{Reason: "未检测到可用的 WSL QEMU。请在 Ubuntu WSL2 中安装 qemu-system-x86。"}
}

func wslDistroNames(list []byte) []string {
	// wsl.exe normally emits UTF-16LE when stdout is redirected.
	if bytes.Contains(list, []byte{0}) || bytes.HasPrefix(list, []byte{0xff, 0xfe}) {
		units := make([]uint16, len(list)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(list[i*2:])
		}
		list = []byte(string(utf16.Decode(units)))
	}
	var names []string
	for _, line := range strings.Split(strings.TrimPrefix(string(list), "\ufeff"), "\n") {
		name := strings.TrimSpace(line)
		switch strings.ToLower(name) {
		case "", "docker-desktop", "docker-desktop-data":
		default:
			names = append(names, name)
		}
	}
	return names
}

func wslRun(ctx context.Context, distro string, args ...string) ([]byte, error) {
	a := append([]string{"-d", distro, "--"}, args...)
	return wslOutput(exec.CommandContext(ctx, "wsl.exe", a...))
}

func wslOutput(cmd *exec.Cmd) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", err, msg)
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

func wslBash(ctx context.Context, distro, script string) ([]byte, error) {
	// Pass the script over stdin to preserve Bash quotes and newlines through wsl.exe.
	cmd := exec.CommandContext(ctx, "wsl.exe", "-d", distro, "--exec", "bash", "-s")
	cmd.Stdin = strings.NewReader(script + "\n")
	return wslOutput(cmd)
}

// ensureQEMUDeps installs qemu/ovmf/swtpm inside the distro when missing (best-effort).
func ensureQEMUDeps(ctx context.Context, distro string) error {
	script := `
set -e
export DEBIAN_FRONTEND=noninteractive
need=""
command -v qemu-system-x86_64 >/dev/null || need="$need qemu-system-x86"
command -v qemu-img >/dev/null || need="$need qemu-utils"
[ -f /usr/share/OVMF/OVMF_CODE_4M.fd ] || [ -f /usr/share/OVMF/OVMF_CODE.fd ] || need="$need ovmf"
command -v swtpm >/dev/null || need="$need swtpm"
if [ -n "$need" ]; then
  sudo -n apt-get update -qq || apt-get update -qq
  sudo -n apt-get install -y -qq $need || apt-get install -y -qq $need
fi
command -v qemu-system-x86_64 >/dev/null
`
	_, err := wslBash(ctx, distro, script)
	return err
}

func (provider) createQEMUWSL(ctx context.Context, rec *env.Record, c *Config, save func(map[string]any)) error {
	distro := defaultDistro(*c)
	c.Backend = BackendQEMUWSL
	c.WSLDistro = distro
	env.Logf(ctx, "info", "Hyper-V 不可用或无权限，改用 WSL QEMU 回退（发行版 %s）", distro)

	if err := ensureQEMUDeps(ctx, distro); err != nil {
		return fmt.Errorf("hyperv/qemu: 准备 WSL QEMU 依赖失败: %w", err)
	}

	dir := qemuDir(c.StoreRoot, rec.ID)
	if err := ensureDir(dir); err != nil {
		return err
	}
	wslDir := winToWSL(dir)
	runtimeDir := qemuRuntimeDir(rec.ID)
	if c.usesDiskImage() {
		return createQEMUFromDisk(ctx, rec.ID, dir, c, save)
	}

	// The running guest owns both ports. Reusing them also lets a restarted
	// service finish the disk handoff if the installer exited while it was down.
	if c.unattended() && c.SSHHostPort > 0 && c.QEMUVNCPort > 0 {
		switch c.Phase {
		case PhaseCreate:
			if c.GuestOS == GuestUbuntu2404 {
				state, err := qemuUbuntuInstallState(ctx, distro, runtimeDir)
				if err != nil {
					return fmt.Errorf("hyperv/qemu: 检查 Ubuntu 安装状态失败: %w", err)
				}
				if state == "running" || state == "finished" {
					c.Phase = PhaseInstall
					save(map[string]any{"phase": PhaseInstall, "notes": "经 WSL QEMU · 正在无人值守安装"})
					return waitForQEMUGuest(ctx, *c, rec.ID, save)
				}
			}
		case PhaseInstall, PhaseConfigure:
			return waitForQEMUGuest(ctx, *c, rec.ID, save)
		case PhaseReady:
			return nil
		}
	}

	// 1. ISO (reuse Hyper-V resolver)
	env.ReportProvisionStage(ctx, env.ProvisionPrepareImage)
	c.Phase = PhaseDownload
	save(map[string]any{"phase": PhaseDownload, "qemu_runtime": runtimeDir})
	isoPath, needsISO, note, err := resolveISO(ctx, c)
	if err != nil {
		if c.ISOPath != "" {
			save(map[string]any{"needs_iso": true, "notes": err.Error(), "phase": ""})
		}
		return err
	}
	c.NeedsISO, c.Notes = needsISO, note
	if isoPath != "" {
		c.ISOPath = isoPath
	}
	if needsISO {
		save(map[string]any{"needs_iso": true, "notes": note, "phase": ""})
		if c.ISOURL != "" {
			return errors.New(note)
		}
		env.Logf(ctx, "warn", "%s", note)
		return nil
	}
	save(map[string]any{"needs_iso": false})
	if err := reserveQEMUPorts(ctx, c, save); err != nil {
		return err
	}
	sshPort, vncPort := c.SSHHostPort, c.QEMUVNCPort
	vncDisp := vncPort - 5900

	// 2. seed (reuse buildSeed — do not fork)
	seedPath := ""
	if c.unattended() && isoPath != "" {
		seedPath = filepath.Join(dir, "seed.iso")
		if err := buildSeed(ctx, *c, rec.ID, seedPath); err != nil {
			return fmt.Errorf("hyperv/qemu: 生成自动安装应答盘失败: %w", err)
		}
	}

	// 3. disk + launch script
	env.ReportProvisionStage(ctx, env.ProvisionCreate)
	c.Phase = PhaseCreate
	save(map[string]any{"phase": PhaseCreate, "iso_path": c.ISOPath})
	diskHost := filepath.Join(dir, "disk.qcow2")
	if _, err := os.Stat(diskHost); err != nil {
		gb := c.DiskGB
		if gb < 20 {
			gb = 40
		}
		_, err := wslBash(ctx, distro, fmt.Sprintf(`mkdir -p %s && qemu-img create -f qcow2 %s %dG`, shellQuote(wslDir), shellQuote(wslDir+"/disk.qcow2"), gb))
		if err != nil {
			return fmt.Errorf("hyperv/qemu: 创建磁盘失败: %w", err)
		}
	}

	useTPM := c.GuestOS == GuestWindows11
	runSh := filepath.Join(dir, "run.sh")
	var direct *qemuDirectKernel
	if c.GuestOS == GuestUbuntu2404 && isoPath != "" && c.unattended() {
		kernel, initrd := "/casper/vmlinuz", "/casper/initrd"
		if cfg, err := isoReadFile(isoPath, "boot/grub/grub.cfg"); err == nil {
			if k, i := grubBootFiles(cfg); k != "" && i != "" {
				kernel, initrd = k, i
			}
		}
		bootDir := filepath.Join(dir, "boot")
		if err := os.MkdirAll(bootDir, 0o755); err != nil {
			return fmt.Errorf("hyperv/qemu: 创建 boot 目录失败: %w", err)
		}
		kHost := filepath.Join(bootDir, "vmlinuz")
		iHost := filepath.Join(bootDir, "initrd")
		env.Logf(ctx, "info", "从 ISO 提取内核/initrd 用于 -kernel 直启 autoinstall（跳过 GRUB QMP）")
		if err := isoExtractFile(isoPath, strings.TrimPrefix(kernel, "/"), kHost); err != nil {
			return fmt.Errorf("hyperv/qemu: 提取内核失败 (%s): %w", kernel, err)
		}
		if err := isoExtractFile(isoPath, strings.TrimPrefix(initrd, "/"), iHost); err != nil {
			return fmt.Errorf("hyperv/qemu: 提取 initrd 失败 (%s): %w", initrd, err)
		}
		// Desktop live squashfs ships empty NoCloud seeds that shadow CIDATA.
		// Inject autoinstall via casper-bottom inside the zstd initrd payload.
		if seedPath != "" {
			ud, md, err := readSeedISOFiles(seedPath)
			if err != nil {
				return fmt.Errorf("hyperv/qemu: 读取 seed 失败: %w", err)
			}
			env.Logf(ctx, "info", "向 initrd 注入 NoCloud autoinstall（casper-bottom + zstd）")
			if err := patchUbuntuInitrdSeed(iHost, ud, md); err != nil {
				return fmt.Errorf("hyperv/qemu: 修补 initrd seed 失败: %w", err)
			}
		}
		direct = &qemuDirectKernel{
			KernelWSL: winToWSL(kHost),
			InitrdWSL: winToWSL(iHost),
			Append:    UbuntuAutoinstallAppend,
		}
	}
	if err := writeQEMURunScript(runSh, wslDir, runtimeDir, winToWSL(isoPath), seedPath, *c, sshPort, vncDisp, useTPM, direct); err != nil {
		return err
	}
	env.Logf(ctx, "info", "启动 QEMU（SSH 本机 %d → 客户机 :22，VNC :%d；sockets %s）", sshPort, vncPort, runtimeDir)
	if err := qemuLaunch(ctx, distro, wslDir, runtimeDir); err != nil {
		return err
	}
	if !c.unattended() {
		c.Notes = "虚拟机已通过 WSL QEMU 启动，请在「远程桌面」查看安装过程。"
		save(map[string]any{"notes": c.Notes, "phase": ""})
		return nil
	}
	save(map[string]any{
		"backend": BackendQEMUWSL, "ssh_host_port": sshPort, "qemu_vnc_port": vncPort,
		"guest_address": "127.0.0.1", "phase": PhaseInstall, "iso_path": c.ISOPath,
		"qemu_runtime": runtimeDir,
		"notes":        "经 WSL QEMU · 正在无人值守安装",
	})
	if isoPath != "" && direct == nil {
		// Ubuntu uses -kernel/-append (direct != nil); Windows/Fedora still need QMP keys.
		if err := qemuBootKeys(ctx, distro, runtimeDir, dir, *c); err != nil {
			env.Logf(ctx, "warn", "发送安装引导按键失败: %v", err)
		}
	} else if direct != nil {
		env.Logf(ctx, "info", "已用 -kernel/-append 注入 autoinstall，跳过 GRUB QMP 键入")
	}

	env.Logf(ctx, "info", "%s", installBanner(*c))
	c.Phase = PhaseInstall
	return waitForQEMUGuest(ctx, *c, rec.ID, save)
}

func createQEMUFromDisk(ctx context.Context, id, dir string, c *Config, save func(map[string]any)) error {
	distro, runtimeDir := defaultDistro(*c), qemuRuntimeDir(id)
	wslDir := winToWSL(dir)
	name, _ := qemuImportedDisk(*c)
	dest := filepath.Join(dir, name)
	if _, err := os.Stat(dest); errors.Is(err, os.ErrNotExist) {
		save(map[string]any{"phase": PhaseDownload, "qemu_runtime": runtimeDir})
		if err := importQEMUDisk(ctx, *c, dir, dest); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	env.ReportProvisionStage(ctx, env.ProvisionCreate)
	if err := reserveQEMUPorts(ctx, c, save); err != nil {
		return err
	}
	save(map[string]any{"phase": PhaseCreate, "qemu_runtime": runtimeDir})
	if err := writeQEMURunScript(filepath.Join(dir, "run.sh"), wslDir, runtimeDir, "", "", *c,
		c.SSHHostPort, c.QEMUVNCPort-5900, c.GuestOS == GuestWindows11, nil); err != nil {
		return err
	}
	env.ReportProvisionStage(ctx, env.ProvisionBoot)
	if err := qemuLaunch(ctx, distro, wslDir, runtimeDir); err != nil {
		return err
	}
	save(map[string]any{"phase": PhaseReady, "guest_address": "127.0.0.1", "needs_iso": false, "notes": diskImageNote})
	env.Logf(ctx, "info", "%s", diskImageNote)
	return nil
}

func importQEMUDisk(ctx context.Context, c Config, dir, dest string) error {
	source, cleanup, err := diskImageSource(ctx, c, dir)
	if err != nil {
		return err
	}
	defer cleanup()
	_, format := qemuImportedDisk(c)
	if format == "qcow2" {
		if err := checkStandaloneQCOW2(source); err != nil {
			return err
		}
	}
	// Open the image with its actual driver before copying. The vhdx driver
	// rejects differencing disks and unsupported VHDX features.
	cmd := fmt.Sprintf("qemu-img info -f %s %s", format, shellQuote(winToWSL(source)))
	if _, err := wslBash(ctx, defaultDistro(c), cmd); err != nil {
		return fmt.Errorf("检查虚拟磁盘 / validate virtual disk: %w", err)
	}
	if c.DiskImagePath == "" {
		return os.Rename(source, dest)
	}
	env.Logf(ctx, "info", "复制虚拟磁盘 / copying virtual disk")
	return copyImportedDisk(ctx, source, dest)
}

func qemuImportedDisk(c Config) (name, format string) {
	if strings.EqualFold(filepath.Ext(c.DiskImagePath), ".qcow2") {
		return "disk.qcow2", "qcow2"
	}
	return "disk.vhdx", "vhdx"
}

func reserveQEMUPorts(ctx context.Context, c *Config, save func(map[string]any)) error {
	if c.SSHHostPort > 0 && c.QEMUVNCPort > 0 {
		return nil
	}
	qemuPortMu.Lock()
	defer qemuPortMu.Unlock()
	var reserved map[int]bool
	if lookup, ok := ctx.Value(qemuPortLookupKey{}).(func(context.Context) (map[int]bool, error)); ok {
		var err error
		reserved, err = lookup(ctx)
		if err != nil {
			return fmt.Errorf("hyperv/qemu: 查找已分配端口: %w", err)
		}
	}
	ssh, err := allocHostPort(2200, 2299, reserved)
	if err != nil {
		return err
	}
	vnc, err := allocHostPort(5990, 6089, reserved)
	if err != nil {
		return err
	}
	c.SSHHostPort, c.QEMUVNCPort = ssh, vnc
	c.GuestAddress, c.EnableVNC = "127.0.0.1", true
	save(map[string]any{"ssh_host_port": ssh, "qemu_vnc_port": vnc, "guest_address": c.GuestAddress, "enable_vnc": true})
	return nil
}

func waitForQEMUGuest(ctx context.Context, c Config, id string, save func(map[string]any)) error {
	if c.Phase != PhaseConfigure {
		env.ReportProvisionStage(ctx, env.ProvisionInstall)
	}
	started := time.Now()
	distro := defaultDistro(c)
	runtimeDir := qemuRuntimeDir(id)
	dir := qemuDir(c.StoreRoot, id)
	runSh := filepath.Join(dir, "run.sh")
	sshPort, vncPort := c.SSHHostPort, c.QEMUVNCPort
	directInstall := c.GuestOS == GuestUbuntu2404
	var configureStarted time.Time
	writeDiskBoot := func() error {
		return writeQEMURunScript(runSh, winToWSL(dir), runtimeDir, "", "", c, sshPort, vncPort-5900, c.GuestOS == GuestWindows11, nil)
	}
	startDisk := func() error {
		env.ReportProvisionStage(ctx, env.ProvisionConfigure)
		if err := writeDiskBoot(); err != nil {
			return fmt.Errorf("hyperv/qemu: 写入系统盘启动配置失败: %w", err)
		}
		c.Phase = PhaseConfigure
		save(map[string]any{"phase": PhaseConfigure, "notes": "经 WSL QEMU · 从系统盘启动并等待 SSH"})
		if err := qemuLaunch(ctx, distro, winToWSL(dir), runtimeDir); err != nil {
			return fmt.Errorf("hyperv/qemu: 从系统盘启动失败: %w", err)
		}
		configureStarted = time.Now()
		env.Logf(ctx, "info", "Ubuntu 已从安装介质切换到系统盘启动")
		return nil
	}
	if directInstall && c.Phase == PhaseConfigure {
		if err := startDisk(); err != nil {
			return err
		}
	}

	// Wait for SSH on localhost hostfwd
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(c.InstallTimeout)*time.Minute)
	if c.InstallTimeout <= 0 {
		cancel()
		waitCtx, cancel = context.WithTimeout(ctx, 3*time.Hour)
	}
	defer cancel()
	env.Logf(ctx, "info", "等待客户机 SSH（127.0.0.1:%d）…", sshPort)
	lastProg := time.Time{}
	lastErr := ""
	for {
		if waitCtx.Err() != nil {
			if directInstall {
				if c.Phase == PhaseConfigure && ctx.Err() == nil && qemuVMRunning(ctx, distro, runtimeDir) {
					break
				}
				return fmt.Errorf("hyperv/qemu: 等待 Ubuntu 就绪超时（%s）: %w", lastErr, waitCtx.Err())
			}
			// If QEMU is still up, keep phase=install and succeed Create so UI shows 安装中
			// rather than sticky error (ResumeCreate / Status will keep surfacing progress).
			running := false
			{
				out, _ := wslBash(ctx, distro, fmt.Sprintf(`[ -f %s/qemu.pid ] && kill -0 "$(cat %s/qemu.pid)" 2>/dev/null && echo RUN || echo OFF`, shellQuote(runtimeDir), shellQuote(runtimeDir)))
				running = strings.Contains(string(out), "RUN")
			}
			if running {
				env.Logf(ctx, "warn", "安装仍在进行（QEMU 运行中），先返回安装中状态 / still installing, surfacing busy")
				save(map[string]any{"phase": PhaseInstall, "notes": "经 WSL QEMU · 正在无人值守安装（SSH 尚未就绪）", "qemu_runtime": runtimeDir})
				return nil
			}
			save(map[string]any{"phase": PhaseInstall, "qemu_runtime": runtimeDir})
			return fmt.Errorf("hyperv/qemu: 等待客户机就绪超时: %w", waitCtx.Err())
		}
		if directInstall && c.Phase == PhaseInstall {
			state, err := qemuUbuntuInstallState(waitCtx, distro, runtimeDir)
			if err != nil {
				lastErr = err.Error()
			} else if state == "finished" {
				if err := startDisk(); err != nil {
					return err
				}
			} else if state == "stopped" {
				return fmt.Errorf("hyperv/qemu: Ubuntu 安装程序已退出，但未报告安装完成（串口日志 %s/serial.log）", runtimeDir)
			} else {
				lastErr = "安装程序仍在运行"
			}
		} else {
			out, err := probeGuest(waitCtx, c, "127.0.0.1")
			if err == nil && strings.TrimSpace(out) != "" {
				configureStarted = time.Time{}
				break
			}
			if err != nil {
				lastErr = err.Error()
			}
			if !configureStarted.IsZero() {
				if !qemuVMRunning(waitCtx, distro, runtimeDir) {
					return fmt.Errorf("hyperv/qemu: Ubuntu 系统盘启动后退出（串口日志 %s/guest-serial.log）", runtimeDir)
				}
				if time.Since(configureStarted) >= 3*time.Minute {
					break
				}
			}
		}
		if time.Since(lastProg) > 60*time.Second {
			lastProg = time.Now()
			env.Logf(ctx, "info", "安装进行中…（已等待 %s）", fmtDur(time.Since(started)))
		}
		select {
		case <-waitCtx.Done():
			continue
		case <-time.After(10 * time.Second):
		}
	}
	c.InstallSeconds = int(time.Since(started).Seconds())

	// Detach install ISO for next boot (rewrite run script without CD, keep disk)
	if !directInstall {
		if err := writeDiskBoot(); err != nil {
			return fmt.Errorf("hyperv/qemu: 写入系统盘启动配置失败: %w", err)
		}
	}
	_ = os.Remove(filepath.Join(dir, "seed.iso"))
	if !configureStarted.IsZero() {
		env.Logf(ctx, "warn", "Ubuntu 已从系统盘启动，仍在等待 SSH / Ubuntu disk boot running, SSH pending")
		save(map[string]any{"phase": PhaseConfigure, "install_seconds": c.InstallSeconds, "notes": "Ubuntu 已从系统盘启动，仍在等待 SSH"})
		return nil
	}
	env.Logf(ctx, "info", "系统安装完成（QEMU），用时 %s", fmtDur(time.Since(started)))

	noteReady := fmt.Sprintf("经 WSL QEMU · 账户 %s · SSH 127.0.0.1:%d", c.GuestUser, sshPort)
	save(map[string]any{
		"backend": BackendQEMUWSL, "phase": PhaseReady, "guest_address": "127.0.0.1",
		"ssh_host_port": sshPort, "qemu_vnc_port": vncPort, "install_seconds": c.InstallSeconds,
		"notes": noteReady, "enable_vnc": true, "qemu_runtime": runtimeDir,
	})
	return nil
}

// Wait for the installer process to exit before QEMU reopens its system disk.
// The seed writes the completion marker to the live serial console.
func qemuUbuntuInstallState(ctx context.Context, distro, runtimeDir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := wslBash(ctx, distro, qemuProcessCheck+fmt.Sprintf(`
rt=%s
pidfile="$rt/qemu.pid"
pid=$(cat "$pidfile" 2>/dev/null) || pid=
if vm_running; then
  echo running
elif grep -Fxq -- AgentOS-QEMU-Install-Finished "$rt/serial.log" 2>/dev/null ||
     grep -Fxq -- $'AgentOS-QEMU-Install-Finished\r' "$rt/serial.log" 2>/dev/null; then
  echo finished
else
  echo stopped
fi
`, shellQuote(runtimeDir)))
	return strings.TrimSpace(string(out)), err
}

func writeQEMURunScript(hostPath, wslDir, runtimeDir, isoWSL, seedHost string, c Config, sshPort, vncDisp int, useTPM bool, direct *qemuDirectKernel) error {
	seedWSL := ""
	if seedHost != "" {
		seedWSL = winToWSL(seedHost)
	}
	mem := c.MemoryMB
	if mem < 2048 {
		mem = 4096
	}
	cpus := c.CPUs
	if cpus < 1 {
		cpus = 4
	}
	install := isoWSL != ""
	// Ubuntu Desktop: SeaBIOS + optional -kernel (direct boot). OVMF + GRUB QMP
	// racing Esc/c was unreliable; -kernel/-append injects autoinstall stably.
	useOVMF := c.GuestOS != GuestUbuntu2404
	if c.usesDiskImage() {
		useOVMF = c.Generation == 2
	}
	varsFile := "vars.fd"
	var b strings.Builder
	b.WriteString("#!/bin/bash\nset -e\n")
	fmt.Fprintf(&b, "DIR=%s\n", shellQuote(wslDir))
	fmt.Fprintf(&b, "RT=%s\n", shellQuote(runtimeDir))
	b.WriteString("mkdir -p \"$DIR\" \"$RT\"\n")
	b.WriteString("cd \"$DIR\"\n")
	b.WriteString("EXTRA=\"\"\n")
	if useOVMF {
		if c.secureBootOff() {
			varsFile = "vars-unenrolled.fd"
			b.WriteString("CODE=/usr/share/OVMF/OVMF_CODE_4M.fd\nVARS=/usr/share/OVMF/OVMF_VARS_4M.fd\n")
			b.WriteString("if [ ! -f \"$CODE\" ]; then CODE=/usr/share/OVMF/OVMF_CODE.fd; VARS=/usr/share/OVMF/OVMF_VARS.fd; fi\n")
		} else {
			b.WriteString("CODE=/usr/share/OVMF/OVMF_CODE_4M.ms.fd\nVARS=/usr/share/OVMF/OVMF_VARS_4M.ms.fd\n")
			b.WriteString("if [ ! -f \"$CODE\" ]; then CODE=/usr/share/OVMF/OVMF_CODE.ms.fd; VARS=/usr/share/OVMF/OVMF_VARS.ms.fd; fi\n")
		}
		fmt.Fprintf(&b, "[ -f %[1]s ] || cp \"$VARS\" %[1]s\n", varsFile)
		if useTPM {
			b.WriteString("mkdir -p \"$DIR/tpm\" \"$RT/tpm\"\n")
			b.WriteString("if [ ! -S \"$RT/tpm/sock\" ]; then swtpm socket --tpmstate dir=\"$DIR/tpm\" --ctrl type=unixio,path=\"$RT/tpm/sock\" --tpm2 -d || true; fi\n")
			b.WriteString("EXTRA=\"$EXTRA -chardev socket,id=chrtpm,path=$RT/tpm/sock -tpmdev emulator,id=tpm0,chardev=chrtpm -device tpm-tis,tpmdev=tpm0\"\n")
		}
	}
	// A nested WSL host can expose /dev/kvm even when KVM initialization fails.
	fmt.Fprintf(&b, "exec qemu-system-x86_64 -machine q35 -accel kvm -accel tcg -cpu max -smp %d -m %d \\\n", cpus, mem)
	if useOVMF {
		fmt.Fprintf(&b, "  -drive if=pflash,format=raw,readonly=on,file=$CODE -drive if=pflash,format=raw,file=%s \\\n", varsFile)
	}
	if install {
		if direct != nil && direct.KernelWSL != "" {
			// Direct kernel boot: ISO still needed for casper squashfs; seed = CIDATA.
			fmt.Fprintf(&b, "  -drive file=%s,media=cdrom,if=none,id=cd0,readonly=on -device ide-cd,drive=cd0,bus=ide.0 \\\n", shellQuote(isoWSL))
			b.WriteString("  -drive file=disk.qcow2,if=none,id=hd,format=qcow2 -device virtio-blk-pci,drive=hd,bootindex=1 \\\n")
			if seedWSL != "" {
				fmt.Fprintf(&b, "  -drive file=%s,media=cdrom,if=none,id=cd1,readonly=on -device ide-cd,drive=cd1,bus=ide.1 \\\n", shellQuote(seedWSL))
			}
			fmt.Fprintf(&b, "  -kernel %s -initrd %s \\\n", shellQuote(direct.KernelWSL), shellQuote(direct.InitrdWSL))
			fmt.Fprintf(&b, "  -append %s \\\n", shellQuote(direct.Append))
			b.WriteString("  -no-reboot \\\n")
		} else {
			// CD bootindex=1 so an empty HD does not steal UEFI; HD follows.
			fmt.Fprintf(&b, "  -drive file=%s,media=cdrom,if=none,id=cd0,readonly=on -device ide-cd,drive=cd0,bus=ide.0,bootindex=1 \\\n", shellQuote(isoWSL))
			b.WriteString("  -drive file=disk.qcow2,if=none,id=hd,format=qcow2 -device virtio-blk-pci,drive=hd,bootindex=2 \\\n")
			if seedWSL != "" {
				fmt.Fprintf(&b, "  -drive file=%s,media=cdrom,if=none,id=cd1,readonly=on -device ide-cd,drive=cd1,bus=ide.1 \\\n", shellQuote(seedWSL))
			}
		}
	} else if c.usesDiskImage() {
		name, format := qemuImportedDisk(c)
		device := "virtio-blk-pci,drive=hd"
		if c.isWindows() {
			device = "ide-hd,drive=hd,bus=ide.0"
		}
		fmt.Fprintf(&b, "  -drive file=%s,if=none,id=hd,format=%s -device %s,bootindex=1 \\\n", name, format, device)
	} else {
		b.WriteString("  -drive file=disk.qcow2,if=none,id=hd,format=qcow2 -device virtio-blk-pci,drive=hd,bootindex=1 \\\n")
	}
	nic := "virtio-net-pci"
	if c.usesDiskImage() && c.isWindows() {
		nic = "e1000e"
	}
	fmt.Fprintf(&b, "  -netdev user,id=n0,hostfwd=tcp:127.0.0.1:%d-:22 -device %s,netdev=n0 \\\n", sshPort, nic)
	// AF_UNIX under $RT (Linux FS). DrvFS /mnt/* returns ENOTSUP on bind().
	fmt.Fprintf(&b, "  -vga std -usb -device usb-tablet -vnc 127.0.0.1:%d -qmp unix:$RT/qmp.sock,server,nowait $EXTRA \\\n", vncDisp)
	serial := "serial.log"
	if !install && c.GuestOS == GuestUbuntu2404 {
		serial = "guest-serial.log"
	}
	fmt.Fprintf(&b, "  -serial file:$RT/%s -display none -pidfile $RT/qemu.pid -daemonize\n", serial)
	return os.WriteFile(hostPath, []byte(b.String()), 0o755)
}

// qemuDirectKernel holds host-extracted installer kernel/initrd for -kernel boot.
type qemuDirectKernel struct {
	KernelWSL string
	InitrdWSL string
	Append    string
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Verify that the pidfile still points to this VM before signalling a process.
const qemuProcessCheck = `
vm_running() {
  [[ "$pid" =~ ^[1-9][0-9]*$ ]] &&
    [[ $(cat "/proc/$pid/comm" 2>/dev/null) == qemu-system-x86 ]] &&
    grep -Fzxq -- "$pidfile" "/proc/$pid/cmdline" 2>/dev/null
}
`

func qemuLaunch(ctx context.Context, distro, wslDir, runtimeDir string) error {
	_, err := wslBash(ctx, distro, qemuProcessCheck+fmt.Sprintf(`
set -e
for dir in %s %s; do
  pidfile="$dir/qemu.pid"
  pid=$(cat "$pidfile" 2>/dev/null) || pid=
  if vm_running; then exit 0; fi
  rm -f -- "$pidfile" "$dir/qmp.sock"
done
exec bash %s/run.sh
`, shellQuote(runtimeDir), shellQuote(wslDir), shellQuote(wslDir)))
	return err
}

// qemuBootKeys injects installer boot-menu keystrokes over QMP (same sequence as Hyper-V Msvm_Keyboard).
// Helper scripts are written on the Windows store path (DrvFS) then executed inside WSL — avoids
// fragile multiline `wsl.exe bash -lc` argument packing that dropped RT= and broke heredocs.
func qemuBootKeys(ctx context.Context, distro, runtimeDir, hostDir string, c Config) error {
	var mode string
	var lines []string
	switch c.GuestOS {
	case GuestUbuntu2404:
		mode = "grub"
		lines = UbuntuGrubCommands(ubuntuKernel, ubuntuInitrd)
		env.Logf(ctx, "info", "向 QEMU GRUB 发送 autoinstall 启动参数 / typing GRUB autoinstall via QMP")
	case GuestWindows11:
		mode = "spaces"
		env.Logf(ctx, "info", "确认从安装光盘启动 / pressing a key for the DVD boot prompt via QMP")
	case GuestFedora:
		mode = "fedora"
		env.Logf(ctx, "info", "选择 Fedora Install 菜单项 / picking Install via QMP")
	default:
		return nil
	}
	grubText := ""
	if mode == "grub" {
		grubText = strings.Join(lines, "\n") + "\n"
	}
	py := `# -*- coding: utf-8 -*-
import json, socket, sys, time
sock, mode = sys.argv[1], sys.argv[2]
grubf = sys.argv[3] if len(sys.argv) > 3 else ""
grub = open(grubf, "r", encoding="utf-8").read() if grubf else ""
print("grub_lines", len(grub.splitlines()), "preview", repr(grub[:120]))
class QMP:
    def __init__(s, path):
        s.s = socket.socket(socket.AF_UNIX); s.s.connect(path); s.f = s.s.makefile("rw")
        s.f.readline(); s.cmd("qmp_capabilities")
    def cmd(s, ex, **a):
        s.f.write(json.dumps({"execute": ex, "arguments": a} if a else {"execute": ex}) + "\n"); s.f.flush()
        while True:
            r = json.loads(s.f.readline())
            if "return" in r or "error" in r: return r
    def keys(s, *qc):
        return s.cmd("send-key", keys=[{"type": "qcode", "data": k} for k in qc])
SPECIAL = {" ": "spc", "-": "minus", "/": "slash", ".": "dot", "=": "equal", ",": "comma",
           "_": ("shift", "minus"), ":": ("shift", "semicolon"), ";": "semicolon",
           "\\": "backslash", '"': ("shift", "apostrophe"), "'": "apostrophe"}
def type_text(q, t):
    for ch in t:
        if ch.isalpha() and ch.isupper(): q.keys("shift", ch.lower())
        elif ch.isalnum(): q.keys(ch)
        else:
            k = SPECIAL.get(ch)
            if not k: continue
            q.keys(*(k if isinstance(k, tuple) else (k,)))
        time.sleep(0.03)
q = QMP(sock)
if mode == "grub":
    time.sleep(9); q.keys("c"); time.sleep(5); q.keys("esc"); time.sleep(0.8); q.keys("c"); time.sleep(0.8)
    for l in grub.splitlines():
        type_text(q, l); q.keys("ret"); time.sleep(0.6)
elif mode == "spaces":
    for i in range(35): q.keys("spc"); time.sleep(0.7)
elif mode == "fedora":
    time.sleep(9); q.keys("up"); time.sleep(0.4); q.keys("ret")
print("ok")
`
	if err := ensureDir(hostDir); err != nil {
		return err
	}
	pyPath := filepath.Join(hostDir, "grub_boot.py")
	grubPath := filepath.Join(hostDir, "grub_cmds.txt")
	shPath := filepath.Join(hostDir, "grub_boot.sh")
	if err := os.WriteFile(pyPath, []byte(py), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(grubPath, []byte(grubText), 0o644); err != nil {
		return err
	}
	wslPy := winToWSL(pyPath)
	wslGrub := winToWSL(grubPath)
	sh := "#!/bin/bash\nset -e\n" +
		"RT=\"$1\"\nMODE=\"$2\"\nPY=\"$3\"\nGRUBF=\"$4\"\n" +
		"for i in $(seq 1 60); do [ -S \"$RT/qmp.sock\" ] && break; sleep 1; done\n" +
		"[ -S \"$RT/qmp.sock\" ] || { echo \"qmp missing RT=$RT\"; exit 1; }\n" +
		"python3 \"$PY\" \"$RT/qmp.sock\" \"$MODE\" \"$GRUBF\"\n"
	if err := os.WriteFile(shPath, []byte(sh), 0o755); err != nil {
		return err
	}
	// Normalize LF (Windows editors / Go on Windows may write CRLF)
	for _, f := range []string{pyPath, grubPath, shPath} {
		if b, err := os.ReadFile(f); err == nil {
			_ = os.WriteFile(f, bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), 0o755)
		}
	}
	cmd := fmt.Sprintf("bash %s %s %s %s %s",
		shellQuote(winToWSL(shPath)),
		shellQuote(runtimeDir),
		shellQuote(mode),
		shellQuote(wslPy),
		shellQuote(wslGrub),
	)
	_, err := wslBash(ctx, distro, cmd)
	return err
}

func qemuVMRunning(ctx context.Context, distro, runtimeDir string) bool {
	out, err := wslBash(ctx, distro, qemuProcessCheck+fmt.Sprintf(`
pidfile=%s/qemu.pid
pid=$(cat "$pidfile" 2>/dev/null) || pid=
if vm_running; then echo running; fi
`, shellQuote(runtimeDir)))
	return err == nil && strings.TrimSpace(string(out)) == "running"
}

func (e *hypervEnv) qemuStatus(ctx context.Context) (env.Status, error) {
	running := qemuVMRunning(ctx, defaultDistro(e.cfg), qemuRuntimeDir(e.envID))
	phase := e.cfg.Phase
	st := env.StateStopped
	msg := "已关机（QEMU）"
	if running {
		st = env.StateRunning
		msg = "运行中"
		// Soft-promote install → ready when SSH answers (Create may have returned early).
		if (phase == PhaseInstall || phase == PhaseConfigure) && e.cfg.SSHHostPort > 0 && e.cfg.GuestUser != "" {
			pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			out, err := probeGuest(pctx, e.cfg, "127.0.0.1")
			cancel()
			if err == nil && strings.TrimSpace(out) != "" {
				phase = PhaseReady
			}
		}
		if phase == PhaseReady && e.cfg.hasGuestAccess() {
			msg = fmt.Sprintf("运行中 · 账户 %s", e.cfg.GuestUser)
		} else if phase == PhaseInstall {
			msg = "安装中（经 WSL QEMU）"
			st = env.StateCreating // keep UI busy while autoinstall runs
		} else if phase == PhaseConfigure {
			msg = "Ubuntu 系统盘运行中，等待 SSH / Ubuntu disk boot running, SSH pending"
			st = env.StateCreating
		}
	}
	if e.cfg.Notes != "" && (phase == PhaseInstall || e.cfg.NeedsISO) {
		msg = e.cfg.Notes
	}
	addr := "127.0.0.1"
	e.mu.Lock()
	e.addr, e.addrAt = addr, time.Now()
	e.mu.Unlock()
	extra := map[string]string{
		"backend": BackendQEMUWSL, "guest_os": e.cfg.GuestOS,
		"fallback": "经 WSL QEMU",
	}
	if e.cfg.SSHHostPort > 0 && !e.cfg.usesDiskImage() {
		extra["ssh"] = fmt.Sprintf("%s@127.0.0.1:%d", e.cfg.GuestUser, e.cfg.SSHHostPort)
		extra["ssh_host_port"] = strconv.Itoa(e.cfg.SSHHostPort)
	}
	if e.cfg.QEMUVNCPort > 0 {
		extra["qemu_vnc"] = fmt.Sprintf("127.0.0.1:%d", e.cfg.QEMUVNCPort)
	}
	if phase != "" {
		extra["phase"] = phase
	}
	return env.Status{State: st, Message: msg, Address: addr, Extra: extra}, nil
}

func (e *hypervEnv) qemuStart(ctx context.Context) error {
	distro := defaultDistro(e.cfg)
	dir := winToWSL(qemuDir(e.cfg.StoreRoot, e.envID))
	rt := qemuRuntimeDir(e.envID)
	if err := qemuLaunch(ctx, distro, dir, rt); err != nil {
		return fmt.Errorf("启动 QEMU 失败: %w", err)
	}
	return nil
}

func (e *hypervEnv) qemuStop(ctx context.Context) error {
	e.dropGuest()
	distro := defaultDistro(e.cfg)
	rt := qemuRuntimeDir(e.envID)
	dir := winToWSL(qemuDir(e.cfg.StoreRoot, e.envID))
	_, err := wslBash(ctx, distro, qemuProcessCheck+fmt.Sprintf(`
set -e
wait_for_exit() {
  local tries=$1
  while vm_running && (( tries > 0 )); do
    sleep 0.2
    tries=$((tries - 1))
  done
  ! vm_running
}

for dir in %s %s; do
  pidfile="$dir/qemu.pid"
  pid=$(cat "$pidfile" 2>/dev/null) || pid=
  if vm_running && [ -S "$dir/qmp.sock" ] && command -v socat >/dev/null; then
    printf '%%s\n' '{"execute":"qmp_capabilities"}' '{"execute":"system_powerdown"}' |
      timeout 5 socat - UNIX-CONNECT:"$dir/qmp.sock" >/dev/null 2>&1 || true
    wait_for_exit 40 || true
  fi
  if vm_running; then
    kill -TERM "$pid" 2>/dev/null || true
    wait_for_exit 10 || true
  fi
  if vm_running; then
    kill -KILL "$pid" 2>/dev/null || true
    if ! wait_for_exit 10; then
      echo "QEMU process $pid did not exit" >&2
      exit 1
    fi
  fi
  rm -f -- "$pidfile" "$dir/qmp.sock"
done
`, shellQuote(rt), shellQuote(dir)))
	if err != nil {
		return fmt.Errorf("停止 QEMU 失败: %w", err)
	}
	return nil
}

func (e *hypervEnv) qemuDelete(ctx context.Context) error {
	if err := e.qemuStop(ctx); err != nil {
		return err
	}
	if !env.IsPurge(ctx) {
		return nil
	}
	distro := defaultDistro(e.cfg)
	rt := qemuRuntimeDir(e.envID)
	if _, err := wslBash(ctx, distro, "rm -rf -- "+shellQuote(rt)); err != nil {
		return fmt.Errorf("清理 QEMU 运行目录失败: %w", err)
	}
	if err := os.RemoveAll(qemuDir(e.cfg.StoreRoot, e.envID)); err != nil {
		return err
	}
	// Remove the per-VM parent only if it is empty.
	_ = os.Remove(vmDir(e.cfg.StoreRoot, e.envID))
	return nil
}

func (e *hypervEnv) qemuDesktop(ctx context.Context) (io.ReadWriteCloser, error) {
	port := e.cfg.QEMUVNCPort
	if port <= 0 {
		return nil, fmt.Errorf("hyperv/qemu: 未配置 QEMU VNC 端口")
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

func (e *hypervEnv) qemuScreenshot(ctx context.Context, _ int) ([]byte, error) {
	rt := qemuRuntimeDir(e.envID)
	// The default QMP screendump format is PPM, including on older QEMU versions.
	script := `exec timeout 12 python3 - ` + shellQuote(rt) + ` <<'PY'
import json, os, socket, sys, tempfile

runtime_dir = sys.argv[1]
with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as sock:
    sock.connect(os.path.join(runtime_dir, "qmp.sock"))
    with sock.makefile("rwb") as stream, tempfile.TemporaryDirectory(dir=runtime_dir) as temp:
        json.loads(stream.readline())  # QMP greeting

        def command(name, **args):
            stream.write(json.dumps({"execute": name, "arguments": args}).encode() + b"\n")
            stream.flush()
            for line in stream:
                reply = json.loads(line)
                if "error" in reply:
                    raise RuntimeError(reply["error"]["desc"])
                if "return" in reply:
                    return
            raise RuntimeError("QMP connection closed")

        command("qmp_capabilities")
        filename = os.path.join(temp, "screen.ppm")
        command("screendump", filename=filename)
        with open(filename, "rb") as frame:
            sys.stdout.buffer.write(frame.read())
PY
`
	out, err := wslBash(ctx, defaultDistro(e.cfg), script)
	if err != nil {
		return nil, fmt.Errorf("hyperv/qemu: 截图失败: %w", err)
	}
	return qemuScreenshotPNG(out)
}

func qemuScreenshotPNG(ppm []byte) ([]byte, error) {
	// QEMU writes a three-line P6 header followed by tightly packed RGB pixels.
	magic, rest, _ := bytes.Cut(ppm, []byte("\n"))
	size, rest, _ := bytes.Cut(rest, []byte("\n"))
	depth, pixels, _ := bytes.Cut(rest, []byte("\n"))
	var width, height int
	_, err := fmt.Sscanf(string(size), "%d %d", &width, &height)
	if string(magic) != "P6" || string(depth) != "255" || err != nil || width <= 0 || height <= 0 {
		return nil, fmt.Errorf("hyperv/qemu: 无效的 PPM 截图头")
	}
	if width > len(pixels)/3/height || len(pixels) != width*height*3 {
		return nil, fmt.Errorf("hyperv/qemu: PPM 截图像素长度不符")
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < width*height; i++ {
		copy(img.Pix[4*i:4*i+3], pixels[3*i:3*i+3])
		img.Pix[4*i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
