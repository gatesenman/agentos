package hyperv

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentos/agentos/internal/env"
)

const (
	UbuntuDesktopDisk       = "ubuntu-24.04-desktop"
	ubuntuDesktopDiskName   = "ubuntu-noble-hyperv-amd64-ubuntu-desktop-hyperv.vhdx.zip"
	ubuntuDesktopDiskURL    = "https://partner-images.canonical.com/hyper-v/desktop/noble/20261205/" + ubuntuDesktopDiskName
	ubuntuDesktopDiskSHA256 = "d3f6afb63c56e9da6f92e86e7fee83a643d7b5d6ac0355a53881611172ef6d9f"
	diskImageNote           = "已从预装系统盘启动。如出现欢迎向导，请创建来宾账号。 / Booted from the preinstalled disk. Complete guest account setup if prompted."
)

// Serialize writes to the single built-in download cache, including resumed
// downloads. Each VM writes a separate disk in its own directory.
var diskDownload = make(chan struct{}, 1)

func (c Config) usesDiskImage() bool {
	return c.DiskImage != "" || c.DiskImagePath != ""
}

func (c Config) validateDiskImage() error {
	if !c.usesDiskImage() {
		return nil
	}
	if c.ISOPath != "" || c.ISOURL != "" || (c.DiskImage != "" && c.DiskImagePath != "") {
		return errors.New("预装磁盘、现有虚拟磁盘和 ISO 只能选择一种 / choose one boot source")
	}
	if c.DiskImage != "" && (c.DiskImage != UbuntuDesktopDisk || c.GuestOS != GuestUbuntu2404 || c.Generation != 2) {
		return errors.New("官方预装盘需要第二代 Ubuntu 24.04 虚拟机 / the built-in disk requires an Ubuntu 24.04 Generation 2 VM")
	}
	if c.DiskImagePath != "" {
		ext := strings.ToLower(filepath.Ext(c.DiskImagePath))
		if !filepath.IsAbs(c.DiskImagePath) || (ext != ".vhdx" && ext != ".qcow2") {
			return errors.New("请输入 VHDX 或 QCOW2 的绝对路径 / enter an absolute VHDX or QCOW2 path")
		}
	}
	return nil
}

// diskImageSource opens the local source as-is or verifies the official ZIP
// and extracts its disk. The returned cleanup owns only the extracted file.
func diskImageSource(ctx context.Context, c Config, dir string) (string, func(), error) {
	cleanup := func() {}
	if c.DiskImagePath != "" {
		env.ReportProvisionStage(ctx, env.ProvisionCopyDisk)
		st, err := os.Stat(c.DiskImagePath)
		if err != nil || !st.Mode().IsRegular() {
			return "", cleanup, errors.New("找不到虚拟磁盘文件 / virtual disk file is unavailable")
		}
		return c.DiskImagePath, cleanup, nil
	}
	archive, err := cachedDesktopDisk(ctx, c.StoreRoot)
	if err != nil {
		return "", cleanup, err
	}
	file, err := os.CreateTemp(dir, "ubuntu-source-*.vhdx")
	if err != nil {
		return "", cleanup, err
	}
	cleanup = func() { _ = os.Remove(file.Name()) }
	env.ReportProvisionStage(ctx, env.ProvisionPrepareImage)
	env.Logf(ctx, "info", "解压 Ubuntu 预装系统盘 / extracting the Ubuntu system disk")
	err = extractDesktopDisk(ctx, archive, file)
	closeErr := file.Close()
	if err = errors.Join(err, closeErr); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return file.Name(), cleanup, nil
}

func cachedDesktopDisk(ctx context.Context, root string) (string, error) {
	select {
	case diskDownload <- struct{}{}:
		defer func() { <-diskDownload }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	dir := filepath.Join(root, "images")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "20261205-"+ubuntuDesktopDiskName)
	if err := verifyDesktopDisk(ctx, path); err == nil {
		return path, nil
	} else if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	env.ReportProvisionStage(ctx, env.ProvisionDownload)
	env.Logf(ctx, "info", "下载 Ubuntu 预装系统盘 / downloading the Ubuntu system disk")
	if err := downloadFile(ctx, ubuntuDesktopDiskURL, path); err != nil {
		return "", err
	}
	if err := verifyDesktopDisk(ctx, path); err != nil {
		if ctx.Err() == nil {
			_ = os.Remove(path)
		}
		return "", err
	}
	return path, nil
}

func verifyDesktopDisk(ctx context.Context, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	env.ReportProvisionStage(ctx, env.ProvisionVerify)
	env.Logf(ctx, "info", "校验预装系统盘 SHA-256 / verifying system disk SHA-256")
	h := sha256.New()
	if _, err := io.Copy(h, &ctxReader{ctx: ctx, r: file}); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != ubuntuDesktopDiskSHA256 {
		return errors.New("Ubuntu 预装盘 SHA-256 不匹配 / Ubuntu system disk checksum mismatch")
	}
	return nil
}

func extractDesktopDisk(ctx context.Context, path string, dst io.Writer) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()
	var disk *zip.File
	for _, file := range archive.File {
		if file.Mode().IsRegular() && strings.EqualFold(filepath.Ext(file.Name), ".vhdx") {
			if disk != nil {
				return errors.New("Ubuntu 磁盘压缩包包含多个 VHDX / multiple VHDX files in Ubuntu archive")
			}
			disk = file
		}
	}
	if disk == nil || disk.UncompressedSize64 == 0 {
		return errors.New("Ubuntu 磁盘压缩包缺少 VHDX / missing VHDX in Ubuntu archive")
	}
	source, err := disk.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	_, err = io.Copy(dst, &ctxReader{ctx: ctx, r: source})
	return err
}

func copyImportedDisk(ctx context.Context, source, dest string) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), "disk-import-*"+filepath.Ext(dest))
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, &ctxReader{ctx: ctx, r: file})
	if err = errors.Join(err, tmp.Close()); err != nil {
		return fmt.Errorf("复制虚拟磁盘 / copy virtual disk: %w", err)
	}
	return os.Rename(tmp.Name(), dest)
}

func prepareHyperVDisk(ctx context.Context, c Config) error {
	if strings.EqualFold(filepath.Ext(c.DiskImagePath), ".qcow2") {
		return errors.New("Hyper-V 需要 VHDX 格式 / Hyper-V requires a VHDX disk")
	}
	if _, err := os.Stat(c.VHDPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	source, cleanup, err := diskImageSource(ctx, c, filepath.Dir(c.VHDPath))
	if err != nil {
		return err
	}
	defer cleanup()
	if c.DiskImagePath == "" {
		return os.Rename(source, c.VHDPath)
	}
	script := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$disk = Get-VHD -Path '%s'
if ($disk.VhdFormat -ne 'VHDX' -or $disk.ParentPath) { throw 'Expected a standalone VHDX' }
`, escapePS(source))
	if _, err := runner().RunPS(ctx, script); err != nil {
		return fmt.Errorf("检查 VHDX / validate VHDX: %w", err)
	}
	return copyImportedDisk(ctx, source, c.VHDPath)
}

// Reject linked QCOW2 files before opening them with qemu-img.
func checkStandaloneQCOW2(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var header [104]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return err
	}
	version := binary.BigEndian.Uint32(header[4:8])
	if string(header[:4]) != "QFI\xfb" || (version != 2 && version != 3) {
		return errors.New("QCOW2 文件头无效 / invalid QCOW2 header")
	}
	if binary.BigEndian.Uint64(header[8:16]) != 0 || (version == 3 && binary.BigEndian.Uint64(header[72:80])&4 != 0) {
		return errors.New("QCOW2 需要独立磁盘，不可引用外部文件 / QCOW2 must be a standalone disk")
	}
	return nil
}
