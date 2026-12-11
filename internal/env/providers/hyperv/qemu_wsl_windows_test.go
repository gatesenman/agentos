package hyperv

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestQEMUUbuntuInstallerAndDiskBoot(t *testing.T) {
	run := filepath.Join(t.TempDir(), "run.sh")
	cfg := Config{GuestOS: GuestUbuntu2404}
	direct := &qemuDirectKernel{KernelWSL: "/mnt/c/vmlinuz", InitrdWSL: "/mnt/c/initrd", Append: UbuntuAutoinstallAppend}
	readScript := func(iso string, kernel *qemuDirectKernel) string {
		t.Helper()
		if err := writeQEMURunScript(run, "/mnt/c/VM disks/ubuntu", "/var/tmp/agentos/ubuntu", iso, "", cfg, 2207, 93, false, kernel); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(run)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	installer := readScript("/mnt/c/ubuntu.iso", direct)
	for _, want := range []string{"-kernel", "-no-reboot", "media=cdrom", "-serial file:$RT/serial.log"} {
		if !strings.Contains(installer, want) {
			t.Errorf("installer lacks %q", want)
		}
	}
	disk := readScript(winToWSL(""), nil)
	for _, unwanted := range []string{"-kernel", "-no-reboot", "media=cdrom"} {
		if strings.Contains(disk, unwanted) {
			t.Errorf("disk boot contains %q", unwanted)
		}
	}
	for _, want := range []string{"bootindex=1", "-serial file:$RT/guest-serial.log"} {
		if !strings.Contains(disk, want) {
			t.Errorf("disk boot lacks %q", want)
		}
	}
	for _, want := range []string{"hostfwd=tcp:127.0.0.1:2207-:22", "-vnc 127.0.0.1:93"} {
		if !strings.Contains(installer, want) || !strings.Contains(disk, want) {
			t.Errorf("ports changed at handoff: %q", want)
		}
	}
}

func TestQEMUScreenshotPNG(t *testing.T) {
	header := []byte("P6\n2 1\n255\n")
	// The first pixel starts with an ASCII space to catch trimming of binary pixels.
	ppm := append(header, 32, 64, 128, 0, 255, 10)
	raw, err := qemuScreenshotPNG(ppm)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}
	if got := img.At(0, 0); got != (color.RGBA{32, 64, 128, 255}) {
		t.Fatalf("first pixel: %v", got)
	}
	if _, err := qemuScreenshotPNG(ppm[:len(ppm)-1]); err == nil {
		t.Fatal("expected truncated PPM to fail")
	}
}

func TestQEMUUsesUnenrolledFirmwareForCustomISO(t *testing.T) {
	run := filepath.Join(t.TempDir(), "run.sh")
	iso := "/mnt/c/alpine.iso"
	if err := writeQEMURunScript(run, "/mnt/c/vm", "/var/tmp/agentos/vm", iso, "", Config{GuestOS: GuestCustom, CPUs: 1}, 2207, 93, false, nil); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(run)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(script), ".ms.fd") || !strings.Contains(string(script), "OVMF_VARS_4M.fd") || !strings.Contains(string(script), "-smp 1 ") {
		t.Fatalf("custom ISO firmware or CPU setting: %s", script)
	}
}

func TestWSLDistroNames(t *testing.T) {
	const list = "docker-desktop\r\nUbuntu\r\nDOCKER-DESKTOP-DATA\r\n开发环境 Linux\r\n\r\n"
	want := []string{"Ubuntu", "开发环境 Linux"}
	var encoded []byte
	for _, unit := range utf16.Encode([]rune(list)) {
		encoded = binary.LittleEndian.AppendUint16(encoded, unit)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"UTF-8", []byte(list)},
		{"UTF-16LE", encoded},
		{"UTF-16LE with BOM", append([]byte{0xff, 0xfe}, encoded...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := wslDistroNames(tc.data); !slices.Equal(got, want) {
				t.Fatalf("wslDistroNames = %q, want %q", got, want)
			}
		})
	}
}
