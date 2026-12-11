# 图形系统镜像目录

AgentOS 的「桌面镜像」用于启动后能操作完整图形界面的环境。首次开机可能需要创建来宾账号。桌面容器从概览页打开应用，虚拟机从桌面页签或宿主控制台打开。桌面容器和虚拟机都可以为各 Bot 分配独立的数据。

## 电脑

| 系统与版本 | 图形镜像来源 | 在 AgentOS 中使用 |
| --- | --- | --- |
| Ubuntu 24.04 LTS Desktop | Canonical 的预装 x86-64 VHDX，包含 GNOME 和首次开机向导。 [官方镜像](https://partner-images.canonical.com/hyper-v/desktop/noble/current/) | 使用「Ubuntu 24.04 桌面 · 预装系统盘」，自动下载校验。Hyper-V 或 Windows 的 WSL/QEMU 从独立副本开机。 |
| Ubuntu 26.04 LTS Desktop | Canonical 的预装 x86-64-v3 VHDX，需兼容的宿主和来宾 CPU 配置。 [官方镜像](https://partner-images.canonical.com/hyper-v/desktop/resolute/current/) | 下载解压后可尝试用通用磁盘导入，选择第二代固件。该版本尚无专用下载预设。 |
| Ubuntu、Debian、Alpine、Fedora | LinuxServer Webtop 提供 `ubuntu-xfce`、`debian-xfce`、`alpine-xfce` 和 `fedora-kde`。 [镜像标签与架构](https://docs.linuxserver.io/images/docker-webtop/#version-tags) | 在「桌面镜像」选对应 Webtop 预设，在 Docker 宿主的浏览器打开。分发标签随上游更新，需要固定版本时记录镜像摘要。 |
| Linux Mint 22 系列 | OSBoxes 提供第三方 Cinnamon 或 XFCE 预装磁盘，按版本提供 VDI 或 VMDK。 [下载页](https://www.osboxes.org/linux-mint/) | 需先转换成独立 VHDX 或 QCOW2。使用通用导入前，确认源盘的固件代数和转换后的启动兼容性。 |
| Windows 11 24H2／25H2／26H2 | 本地用授权的 Windows 安装源装好桌面后，以 Sysprep 制作独立 VHDX 母盘。Azure 也提供符合订阅条件的预装桌面镜像。 [Sysprep](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/sysprep--generalize--a-windows-installation?view=windows-11) · [Azure 客户端镜像](https://learn.microsoft.com/en-us/azure/virtual-machines/windows/client-images) · [Azure 版本公告](https://learn.microsoft.com/en-us/azure/virtual-desktop/whats-new) | 使用「Windows 11 桌面 · 导入系统盘」选择已有母盘。启动克隆前确认磁盘能脱离原 VM 的 TPM 和加密状态。也可连接已有的云桌面。 |
| Windows 10 22H2 | 仅用于有明确需求的旧应用兼容测试，模板需自备。普通 Windows 10 已结束常规支持。 [Microsoft 生命周期](https://www.microsoft.com/en-us/windows/end-of-support) | 优先连接已有 Windows 10 电脑。AgentOS 尚无独立的 Windows 10 镜像预设。 |
| macOS Sonoma 14／Sequoia 15／Tahoe 26 | 在兼容的 Apple Silicon Mac 上，使用 Apple 官方恢复 IPSW 通过 Virtualization.framework 安装，完成设置后保留 VM 模板。可用版本受宿主与恢复镜像兼容性约束。 [Apple 虚拟化文档](https://developer.apple.com/documentation/virtualization/installing-macos-on-a-virtual-machine) · [Apple 许可](https://www.apple.com/legal/sla/) | 当前用「远程 Mac」接入已配置远程登录和屏幕共享的 Mac。AgentOS 尚无 IPSW 下载或 macOS 模板克隆流程。 |

## 手机和平板

| 系统与版本 | 图形系统来源 | 接入要求 |
| --- | --- | --- |
| Android 14／15／16／17 | Google 官方 Android Emulator 系统镜像，可选 Pixel 手机、平板和折叠屏。需要 Play Store 时选带 Google Play 标识的配置。 [AVD 文档](https://developer.android.com/studio/run/managing-avds) | 在 AgentOS 中使用「移动设备 → Android 真机或模拟器」接入已启动的 AVD 或已授权的真机。AOSP Cuttlefish 也提供独立的浏览器串流，需要有 KVM 的 Linux 宿主。 [Cuttlefish](https://source.android.com/docs/devices/cuttlefish/get-started) · [浏览器串流](https://source.android.com/docs/devices/cuttlefish/webrtc) |
| iOS／iPadOS 18、26 等 | 用兼容版本的 Xcode 下载对应 Simulator runtime，启动 iPhone 或 iPad 图形设备。 [Apple Simulator runtimes](https://developer.apple.com/documentation/xcode/downloading-and-installing-additional-xcode-components) | 模拟器需要 Mac。需要 App Store 版应用、真机硬件或真实签名行为时，接入实体 iPhone／iPad 或受支持的真机云。AgentOS 尚无 iOS 提供方。 [Apple 真机和模拟器](https://developer.apple.com/documentation/xcode/running-your-app-on-simulated-or-physical-devices) |

### 接入 Android

1. 在运行 AgentOS 管理服务的电脑上安装 Android SDK Platform-Tools。让管理服务账户能从 `PATH`、`ANDROID_HOME` 或 Android Studio 的默认 SDK 目录找到 `adb`。 [ADB 文档](https://developer.android.com/tools/adb)
2. 在 Android Studio 的设备管理器下载所需版本的系统镜像并启动 AVD，或用 USB 连接真机并在手机上同意调试授权。运行 `adb devices`，复制状态为 `device` 的设备序列号。
3. 在 AgentOS 新建向导选择「移动设备 → Android 真机或模拟器」，填写序列号，创建后打开「桌面」。支持点击、拖动滑动、长按以及工具栏中的返回、主屏幕和最近应用。ASCII 文本可通过粘贴面板输入。

模拟器的镜像下载、创建和开关机在 Android Studio 中完成。删除 AgentOS 环境记录只解除接入。

## 厂商公开的 Bot 电脑环境

- Grok Bot 每位成员使用一台运行 Debian 系 Linux 的 Firecracker microVM。官方说明镜像由 SpaceXSI 自建维护，开通方式为托管电脑。 [Grok Bot 电脑](https://docs.grok.com/grok-bot/security/bot-computers)
- Meta Muse 提供带浏览器的持久 Linux VM，Agent 运行在拥有独立 Debian 根文件系统的 `systemd-nspawn` 容器。官方安全说明没有提供可下载的托管 VM 镜像。 [Muse Secure VM](https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse)
- Devin 的 Linux 默认镜像是 Ubuntu 22.04，另有 24.04 和 26.04 选项，都提供 Chrome 和桌面。Windows、macOS 有各自托管桌面，Android Emulator 和 iOS Simulator 有各自的显示入口。 [Linux 基础镜像](https://docs.devin.ai/onboard-devin/environment/base-images) · [Windows](https://docs.devin.ai/onboard-devin/environment/windows-support) · [macOS 与 iOS](https://docs.devin.ai/onboard-devin/environment/macos-support) · [Android](https://docs.devin.ai/onboard-devin/environment/android-emulation)
