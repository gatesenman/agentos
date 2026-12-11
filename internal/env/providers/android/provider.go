// Package android attaches an Android device already authorized on the host's
// ADB server. AgentOS does not pair devices or own their lifecycle.
package android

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
	"strings"
	"time"

	"github.com/agentos/agentos/internal/env"
)

const Type = "android"

const installHint = "未找到 ADB。请在管理端安装 Android SDK Platform-Tools，并设置 ANDROID_HOME 或将 adb 加入 PATH。"

var serialPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]%-]{0,199}$`)

type config struct {
	Serial string `json:"serial"`
}

const schema = `{
  "type": "object",
  "required": ["serial"],
  "properties": {
    "serial": {
      "type": "string",
      "title": "ADB 设备序列号",
      "description": "运行 adb devices，填写已授权真机或模拟器的序列号，例如 emulator-5554。"
    }
  }
}`

type provider struct{}

func init() { env.Register(provider{}) }

func (provider) Info() env.ProviderInfo {
	return env.ProviderInfo{
		Type: Type, Name: "Android 设备", Kind: env.KindVM, Group: "移动设备",
		Description:  "接入管理端上已授权的 Android 真机或模拟器，在桌面页查看屏幕、点击和滑动。",
		Capabilities: []env.Capability{env.CapDesktopScreen}, ConfigSchema: json.RawMessage(schema),
	}
}

func parseConfig(raw json.RawMessage) (config, error) {
	var cfg config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("Android 配置格式错误: %w", err)
	}
	cfg.Serial = strings.TrimSpace(cfg.Serial)
	if !serialPattern.MatchString(cfg.Serial) {
		return cfg, errors.New("请输入有效的 ADB 设备序列号 / enter a valid ADB device serial")
	}
	return cfg, nil
}

func (provider) Validate(raw json.RawMessage) error {
	_, err := parseConfig(raw)
	return err
}

func (p provider) Test(ctx context.Context, raw json.RawMessage) error {
	d, err := openDevice(raw)
	if err != nil {
		return err
	}
	defer d.Close()
	_, err = d.Screenshot(ctx, 0)
	return err
}

func (p provider) Create(ctx context.Context, rec *env.Record) error {
	return p.Test(ctx, rec.Config)
}

func (provider) Open(_ context.Context, rec *env.Record) (env.Env, error) {
	d, err := openDevice(rec.Config)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func openDevice(raw json.RawMessage) (*device, error) {
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}
	path, err := adbPath()
	if err != nil {
		return nil, err
	}
	lifetime, close := context.WithCancel(context.Background())
	return &device{serial: cfg.Serial, command: adbCommand(path), lifetime: lifetime, close: close}, nil
}

func Available() (bool, string) {
	if _, err := adbPath(); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func adbPath() (string, error) {
	if path, err := exec.LookPath("adb"); err == nil && filepath.IsAbs(path) {
		return path, nil
	}
	exe := "adb"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	for _, sdk := range sdkRoots() {
		path := filepath.Join(sdk, "platform-tools", exe)
		if found, err := exec.LookPath(path); err == nil {
			return found, nil
		}
	}
	return "", errors.New(installHint)
}

func sdkRoots() []string {
	home, _ := os.UserHomeDir()
	defaultSDK := filepath.Join(home, "Android", "Sdk")
	if runtime.GOOS == "windows" {
		defaultSDK = filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk")
	} else if runtime.GOOS == "darwin" {
		defaultSDK = filepath.Join(home, "Library", "Android", "sdk")
	}
	var roots []string
	for _, sdk := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), defaultSDK} {
		if filepath.IsAbs(sdk) {
			roots = append(roots, sdk)
		}
	}
	return roots
}

const maxFrameBytes = 24 << 20

type outputBuffer struct {
	bytes.Buffer
	limit int
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("ADB output exceeds size limit")
	}
	return b.Buffer.Write(p)
}

func adbCommand(path string) func(context.Context, ...string) ([]byte, error) {
	return adbCommandWithEnv(path, nil)
}

func adbCommandWithEnv(path string, overrides []string) func(context.Context, ...string) ([]byte, error) {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, args...)
		if len(overrides) > 0 {
			cmd.Env = append(os.Environ(), overrides...)
		}
		stdout := outputBuffer{limit: maxFrameBytes}
		stderr := outputBuffer{limit: 4096}
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return nil, fmt.Errorf("ADB: %s", msg)
			}
			return nil, fmt.Errorf("ADB: %w", err)
		}
		return stdout.Bytes(), nil
	}
}

type device struct {
	serial   string
	target   []string
	command  func(context.Context, ...string) ([]byte, error)
	lifetime context.Context
	close    context.CancelFunc
}

func (d *device) run(ctx context.Context, args ...string) ([]byte, error) {
	if len(d.target) > 0 {
		return d.command(ctx, append(append([]string(nil), d.target...), args...)...)
	}
	return d.command(ctx, append([]string{"-s", d.serial}, args...)...)
}

func (d *device) Status(ctx context.Context) (env.Status, error) {
	version, err := d.run(ctx, "shell", "getprop", "ro.build.version.release")
	if err != nil {
		return env.Status{State: env.StateStopped, Message: err.Error()}, nil
	}
	release := strings.TrimSpace(string(version))
	if release == "" {
		return env.Status{State: env.StateUnknown, Message: "Android 正在启动 / Android is booting"}, nil
	}
	return env.Status{State: env.StateRunning, Address: d.serial, Message: "Android " + release}, nil
}

func (*device) Start(context.Context) error  { return env.ErrUnsupported }
func (*device) Stop(context.Context) error   { return env.ErrUnsupported }
func (*device) Delete(context.Context) error { return nil }
func (d *device) Close() error               { d.close(); return nil }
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
