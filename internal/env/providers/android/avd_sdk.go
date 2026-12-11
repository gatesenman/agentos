package android

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const sdkHint = "请在管理端安装 JDK、Android SDK Command-line Tools、Platform-Tools 和 Android Emulator，并接受 Android SDK 许可。"

type avdSDK struct {
	root, adb, emulator, sdkmanager, avdmanager string
}

func findAVDSDK() (avdSDK, error) {
	exe, script := "", ""
	if runtime.GOOS == "windows" {
		exe, script = ".exe", ".bat"
	}
	for _, root := range sdkRoots() {
		bin := filepath.Join(root, "cmdline-tools", "latest", "bin")
		sdk := avdSDK{root: root, adb: filepath.Join(root, "platform-tools", "adb"+exe),
			emulator:   filepath.Join(root, "emulator", "emulator"+exe),
			sdkmanager: filepath.Join(bin, "sdkmanager"+script), avdmanager: filepath.Join(bin, "avdmanager"+script)}
		_, a := exec.LookPath(sdk.adb)
		_, e := exec.LookPath(sdk.emulator)
		_, s := exec.LookPath(sdk.sdkmanager)
		_, v := exec.LookPath(sdk.avdmanager)
		if a == nil && e == nil && s == nil && v == nil {
			return sdk, nil
		}
	}
	return avdSDK{}, errors.New(sdkHint)
}

func (s avdSDK) overrides(home string) []string {
	return []string{
		"ANDROID_HOME=" + s.root, "ANDROID_SDK_ROOT=" + s.root, "ANDROID_AVD_HOME=" + home,
		"ADB_SERVER_SOCKET=tcp:5037", "ANDROID_ADB_SERVER_ADDRESS=", "ANDROID_ADB_SERVER_PORT=5037",
	}
}

var accelOK = regexp.MustCompile("(?m)^accel:\\r?\\n0\\r?$")

func (s avdSDK) checkHost(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// The emulator tool sometimes exits successfully even when the embedded
	// acceleration check failed. Require its structured result to say 0.
	out, err := runSDKCommand(exec.CommandContext(ctx, s.emulator, "-accel-check"), nil, "")
	if err != nil || !accelOK.MatchString(out) {
		return fmt.Errorf("Android Emulator 需要可用的硬件虚拟化（WHPX、KVM 或 Hypervisor.framework）。%s", strings.TrimSpace(out))
	}
	out, err = s.tool(ctx, "", s.sdkmanager, "", "--version")
	if err != nil {
		return fmt.Errorf("%s %w: %s", sdkHint, err, strings.TrimSpace(out))
	}
	return nil
}

func (s avdSDK) tool(ctx context.Context, home, path, input string, args ...string) (string, error) {
	cmd, err := androidSDKCommand(ctx, path, args...)
	if err != nil {
		return "", err
	}
	return runSDKCommand(cmd, s.overrides(home), input)
}

type outputTail struct{ data []byte }

func (b *outputTail) Write(p []byte) (int, error) {
	const limit = 8192
	if len(p) >= limit {
		b.data = append(b.data[:0], p[len(p)-limit:]...)
	} else {
		b.data = append(b.data, p...)
		if len(b.data) > limit {
			b.data = b.data[len(b.data)-limit:]
		}
	}
	return len(p), nil
}

func runSDKCommand(cmd *exec.Cmd, overrides []string, input string) (string, error) {
	cmd.Env = append(os.Environ(), overrides...)
	output := &outputTail{}
	cmd.Stdout, cmd.Stderr = output, output
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	return string(output.data), err
}
