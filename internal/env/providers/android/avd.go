package android

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agentos/agentos/internal/desktop"
	"github.com/agentos/agentos/internal/env"
	"github.com/google/uuid"
)

const AVDType = "android-avd"

const avdSchema = `{
  "type": "object",
  "required": ["api_level"],
  "properties": {
    "api_level": {
      "type": "integer",
      "title": "Android 版本",
      "enum": [36, 35, 34],
      "x-enum-titles": ["Android 16", "Android 15", "Android 14"],
      "default": 36
    },
    "store_root": {"type": "string", "title": "虚拟设备目录", "readOnly": true}
  }
}`

type avdConfig struct {
	APILevel int    `json:"api_level"`
	Root     string `json:"store_root,omitempty"`
}

type avdProvider struct{}

func init() { env.Register(avdProvider{}) }

func (avdProvider) Info() env.ProviderInfo {
	return env.ProviderInfo{
		Type: AVDType, Name: "Android 虚拟设备", Kind: env.KindVM, Group: "移动设备",
		Description:  "下载官方 Android 系统镜像并启动独立的虚拟手机，支持屏幕操作和设备启停。",
		Capabilities: []env.Capability{env.CapLifecycle, env.CapDesktopScreen},
		ConfigSchema: json.RawMessage(avdSchema),
	}
}

func parseAVD(raw json.RawMessage) (avdConfig, error) {
	var cfg avdConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("Android 虚拟设备配置错误: %w", err)
	}
	switch cfg.APILevel {
	case 34, 35, 36:
		return cfg, nil
	default:
		return cfg, errors.New("请选择 Android 14、15 或 16 / select Android 14, 15, or 16")
	}
}

func (avdProvider) Validate(raw json.RawMessage) error {
	_, err := parseAVD(raw)
	return err
}

func (avdProvider) Test(ctx context.Context, raw json.RawMessage) error {
	if _, err := parseAVD(raw); err != nil {
		return err
	}
	sdk, err := findAVDSDK()
	if err != nil {
		return err
	}
	return sdk.checkHost(ctx)
}

func AVDAvailable(ctx context.Context) (bool, string) {
	if err := (avdProvider{}).Test(ctx, json.RawMessage(`{"api_level":36}`)); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func (avdProvider) ProvisionTimeout(*env.Record) time.Duration { return 45 * time.Minute }
func (avdProvider) ResumeCreate(*env.Record) bool              { return true }

func (p avdProvider) Create(ctx context.Context, rec *env.Record) error {
	a, err := openAVD(rec)
	if err != nil {
		return err
	}
	defer a.Close()
	if err := a.provision(ctx); err != nil {
		return err
	}
	return a.Start(ctx)
}

func (avdProvider) Open(_ context.Context, rec *env.Record) (env.Env, error) {
	return openAVD(rec)
}

type avd struct {
	device
	cfg        avdConfig
	sdk        avdSDK
	sdkErr     error
	id         string
	name, home string
}

func openAVD(rec *env.Record) (*avd, error) {
	cfg, err := parseAVD(rec.Config)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(rec.ID)
	if err != nil || id.String() != rec.ID || !filepath.IsAbs(cfg.Root) {
		return nil, errors.New("invalid managed Android device storage")
	}
	sdk, sdkErr := findAVDSDK()
	home := filepath.Join(cfg.Root, rec.ID)
	lifetime, cancel := context.WithCancel(context.Background())
	return &avd{device: device{lifetime: lifetime, close: cancel, command: adbCommandWithEnv(sdk.adb, sdk.overrides(home))},
		cfg: cfg, sdk: sdk, sdkErr: sdkErr, id: rec.ID, name: "agentos-" + rec.ID, home: home}, nil
}

var sdkInstallSlot = make(chan struct{}, 1)

func (a *avd) provision(ctx context.Context) error {
	if a.sdkErr != nil {
		return a.sdkErr
	}
	if a.configured() {
		return nil
	}
	if err := a.sdk.checkHost(ctx); err != nil {
		return err
	}
	arch := "x86_64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64-v8a"
	} else if runtime.GOARCH != "amd64" {
		return errors.New("Android Emulator requires an x86-64 or ARM64 host")
	}
	platform := "android-" + strconv.Itoa(a.cfg.APILevel)
	imageID := strings.Join([]string{"system-images", platform, "google_apis", arch}, ";")
	image := filepath.Join(a.sdk.root, "system-images", platform, "google_apis", arch, "system.img")
	select {
	case <-ctx.Done():
		return ctx.Err()
	case sdkInstallSlot <- struct{}{}:
	}
	defer func() { <-sdkInstallSlot }()
	if _, err := os.Stat(image); err != nil {
		env.ReportProvisionStage(ctx, env.ProvisionDownload)
		env.Logf(ctx, "info", "正在下载 Android 系统镜像 / downloading %s", imageID)
		out, err := a.sdk.tool(ctx, a.home, a.sdk.sdkmanager, "", "--install", imageID)
		if err != nil {
			return fmt.Errorf("安装 Android 系统镜像失败。%s %w: %s", sdkHint, err, strings.TrimSpace(out))
		}
		if _, err := os.Stat(image); err != nil {
			return fmt.Errorf("Android 系统镜像未安装。%s %s", sdkHint, strings.TrimSpace(out))
		}
	}
	if err := os.MkdirAll(a.home, 0o700); err != nil {
		return err
	}
	// --force is confined to this environment's private AVD home and is used
	// only if a prior attempt did not finish generating the configuration.
	env.ReportProvisionStage(ctx, env.ProvisionCreate)
	env.Logf(ctx, "info", "正在创建 Android 虚拟设备 / creating %s", a.name)
	out, err := a.sdk.tool(ctx, a.home, a.sdk.avdmanager, "no\n",
		"--silent", "create", "avd", "-n", a.name, "-k", imageID, "-d", "pixel_6", "--force")
	if err != nil {
		return fmt.Errorf("无法创建 Android 虚拟设备: %w: %s", err, strings.TrimSpace(out))
	}
	if !a.configured() {
		return errors.New("Android SDK did not create the virtual device configuration")
	}
	return nil
}

func (a *avd) configured() bool {
	_, outer := os.Stat(filepath.Join(a.home, a.name+".ini"))
	_, inner := os.Stat(filepath.Join(a.home, a.name+".avd", "config.ini"))
	return outer == nil && inner == nil
}

var emulatorSerial = regexp.MustCompile(`^emulator-[0-9]{4,5}$`)

// Resolve the assigned port by AVD name, never by guessing or picking the
// first device. ADB transport IDs keep open desktop sessions bound to the
// connection they opened even when a serial/port is reused by another AVD.
func (a *avd) connection(ctx context.Context) (*device, error) {
	if a.sdkErr != nil {
		return nil, a.sdkErr
	}
	list, err := a.command(ctx, "devices", "-l")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(list), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !emulatorSerial.MatchString(fields[0]) {
			continue
		}
		name, err := a.command(ctx, "-s", fields[0], "emu", "avd", "name")
		if err != nil || strings.TrimSpace(strings.SplitN(string(name), "\n", 2)[0]) != a.name {
			continue
		}
		d := &device{serial: fields[0], command: a.command, lifetime: a.lifetime}
		for _, f := range fields[2:] {
			if id, ok := strings.CutPrefix(f, "transport_id:"); ok {
				d.target = []string{"-t", id}
				break
			}
		}
		return d, nil
	}
	return nil, nil
}

func (a *avd) Status(ctx context.Context) (env.Status, error) {
	if !a.configured() {
		return env.Status{State: env.StateStopped}, nil
	}
	d, err := a.connection(ctx)
	if err != nil {
		return env.Status{}, err
	}
	if d == nil {
		return env.Status{State: env.StateStopped}, nil
	}
	return d.Status(ctx)
}

func (a *avd) Start(ctx context.Context) error {
	if !a.configured() {
		return errors.New("Android 虚拟设备尚未创建 / virtual device was not provisioned")
	}
	env.ReportProvisionStage(ctx, env.ProvisionBoot)
	d, err := a.connection(ctx)
	if err != nil {
		return err
	}
	var exited <-chan error
	var process *os.Process
	if d == nil {
		env.Logf(ctx, "info", "正在启动 Android / booting Android")
		log, err := os.OpenFile(filepath.Join(a.home, "emulator.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		cmd := exec.Command(a.sdk.emulator, "-avd", a.name, "-no-window", "-no-audio", "-no-snapshot", "-gpu", "swiftshader")
		cmd.Env = append(os.Environ(), a.sdk.overrides(a.home)...)
		cmd.Stdout, cmd.Stderr = log, log
		err = cmd.Start()
		log.Close()
		if err != nil {
			return err
		}
		process = cmd.Process
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		exited = done
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		d, _ := a.connection(ctx)
		if d != nil && len(d.target) > 0 {
			boot, _ := d.run(ctx, "shell", "getprop", "sys.boot_completed")
			if strings.TrimSpace(string(boot)) == "1" {
				if _, err := d.Screenshot(ctx, 0); err == nil {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			if process != nil {
				process.Kill()
			}
			return fmt.Errorf("Android 屏幕尚未就绪，请查看模拟器日志 %s: %w", filepath.Join(a.home, "emulator.log"), ctx.Err())
		case err := <-exited:
			return fmt.Errorf("Android Emulator exited (%v), see %s", err, filepath.Join(a.home, "emulator.log"))
		case <-ticker.C:
		}
	}
}

func (a *avd) Stop(ctx context.Context) error {
	if !a.configured() {
		return nil
	}
	d, err := a.connection(ctx)
	if err != nil || d == nil {
		return err
	}
	if _, err := a.command(ctx, "-s", d.serial, "emu", "kill"); err != nil {
		return err
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		d, err := a.connection(ctx)
		if err != nil || d == nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (a *avd) Delete(ctx context.Context) error {
	if err := a.Stop(ctx); err != nil || !env.IsPurge(ctx) {
		return err
	}
	root, err := os.OpenRoot(a.cfg.Root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(a.id)
}

func (a *avd) screenDevice(ctx context.Context) (*device, error) {
	d, err := a.connection(ctx)
	if err != nil {
		return nil, err
	}
	if d == nil || len(d.target) == 0 {
		return nil, errors.New("Android 虚拟设备未运行 / Android virtual device is not running")
	}
	return d, nil
}

func (a *avd) Screenshot(ctx context.Context, width int) ([]byte, error) {
	d, err := a.screenDevice(ctx)
	if err != nil {
		return nil, err
	}
	return d.Screenshot(ctx, width)
}

func (a *avd) ServeScreen(ctx context.Context, conn desktop.Conn, params map[string]string) error {
	d, err := a.screenDevice(ctx)
	if err != nil {
		return err
	}
	return d.ServeScreen(ctx, conn, params)
}
