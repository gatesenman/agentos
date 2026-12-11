package hyperv

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestDiskImageBootSource(t *testing.T) {
	c := Config{DiskImage: UbuntuDesktopDisk}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	if c.ISOURL != "" || c.unattended() || c.EnableVNC {
		t.Fatalf("ISO or unattended setup enabled for disk boot: %+v", c)
	}
	c.ISOPath = "installer.iso"
	if err := c.validate(); err == nil {
		t.Fatal("accepted two boot sources")
	}
}

func TestStandaloneQCOW2(t *testing.T) {
	var header [104]byte
	copy(header[:], "QFI\xfb")
	binary.BigEndian.PutUint32(header[4:8], 3)
	path := filepath.Join(t.TempDir(), "disk.qcow2")
	writeAndValidate := func() error {
		t.Helper()
		if err := os.WriteFile(path, header[:], 0600); err != nil {
			t.Fatal(err)
		}
		return checkStandaloneQCOW2(path)
	}
	if err := writeAndValidate(); err != nil {
		t.Fatal(err)
	}
	binary.BigEndian.PutUint64(header[8:16], 104)
	if err := writeAndValidate(); err == nil {
		t.Fatal("accepted a backing-file reference")
	}
	binary.BigEndian.PutUint64(header[8:16], 0)
	binary.BigEndian.PutUint64(header[72:80], 4)
	if err := writeAndValidate(); err == nil {
		t.Fatal("accepted external data")
	}
}

func TestWindows10DiskImport(t *testing.T) {
	cfg := Config{GuestOS: GuestWindows10, Generation: 1}
	cfg.applyDefaults()
	if err := cfg.validate(); err == nil {
		t.Fatal("Windows 10 must have a source disk")
	}
	cfg.DiskImagePath = filepath.Join(t.TempDir(), "windows10.vhdx")
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	if !cfg.isWindows() || cfg.Generation != 1 || cfg.ISOURL != "" || cfg.unattended() {
		t.Fatalf("unexpected Windows import config: %+v", cfg)
	}
}
