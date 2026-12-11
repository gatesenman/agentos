# 图形系统镜像目录

新建向导的「自动安装系统」提供 Ubuntu、Fedora、Windows 11 和 macOS。选系统后点「安装系统」，AgentOS 获取镜像并创建虚拟机。下载中断可在环境概览重试，同一条记录会复用后端镜像缓存。Linux 桌面容器仍可从「桌面镜像」创建，在概览打开应用。已安装的磁盘和 Mac 模板在「导入自己的系统盘或模板」中选择。

## 电脑

| 系统与版本 | 图形镜像来源 | 在 AgentOS 中使用 |
| --- | --- | --- |
| Ubuntu 24.04 LTS Desktop | Canonical 的预装 x86-64 VHDX，包含 GNOME 和首次开机向导。 [官方镜像](https://partner-images.canonical.com/hyper-v/desktop/noble/current/) | 使用「Ubuntu 24.04 桌面 · 预装系统盘」，自动下载校验。Hyper-V 或 Windows 的 WSL/QEMU 从独立副本开机。 |
| Ubuntu 24.04 LTS／Fedora 44 | Canonical 官方桌面 ISO 或 Fedora 官方安装介质和软件包。 [Ubuntu](https://releases.ubuntu.com/noble/) · [Fedora Xfce](https://fedoraproject.org/spins/xfce/) | 在「自动安装系统」选择 Ubuntu GNOME 或 Fedora Xfce 桌面。宿主使用 Hyper-V 或 Windows 的 WSL/QEMU。 |
| Ubuntu 26.04 LTS Desktop | Canonical 的预装 x86-64-v3 VHDX，需兼容的宿主和来宾 CPU 配置。 [官方镜像](https://partner-images.canonical.com/hyper-v/desktop/resolute/current/) | 下载解压后可尝试用通用磁盘导入，选择第二代固件。该版本尚无专用下载预设。 |
| Ubuntu、Debian、Alpine、Fedora | LinuxServer Webtop 提供 `ubuntu-xfce`、`debian-xfce`、`alpine-xfce` 和 `fedora-kde`。 [镜像标签与架构](https://docs.linuxserver.io/images/docker-webtop/#version-tags) | 在「桌面镜像」选对应 Webtop 预设，在 Docker 宿主的浏览器打开。分发标签随上游更新，需要固定版本时记录镜像摘要。 |
| Linux Mint 22 系列 | OSBoxes 提供第三方 Cinnamon 或 XFCE 预装磁盘，按版本提供 VDI 或 VMDK。 [下载页](https://www.osboxes.org/linux-mint/) | 需先转换成独立 VHDX 或 QCOW2。使用通用导入前，确认源盘的固件代数和转换后的启动兼容性。 |
| Windows 11 | Microsoft 官方 Windows 11 25H2 企业评估版，使用期限 90 天。 [Microsoft Evaluation Center](https://www.microsoft.com/en-us/evalcenter/download-windows-11-enterprise) | 选择「本地虚拟机 · Windows 11 桌面」自动下载和安装。已有授权的桌面母盘可继续使用「Windows 11 桌面 · 导入系统盘」。 |
| Windows 10 22H2 | 旧应用兼容测试可使用自备的已安装系统盘。普通 Windows 10 已结束常规支持。 [Microsoft 生命周期](https://www.microsoft.com/en-us/windows/end-of-support) | 使用「Windows 10 桌面 · 导入系统盘」。UEFI 源盘选第二代，旧 BIOS 源盘选第一代。 |
| macOS | Tart 通过 Apple Virtualization.framework 获取宿主兼容的最新官方恢复 IPSW。 [Apple 虚拟化文档](https://developer.apple.com/documentation/virtualization/installing-macos-on-a-virtual-machine) · [Tart 文档](https://tart.run/) | 在支持虚拟化并装有 Tart 的 Apple Silicon Mac 上，选「macOS 桌面 · Apple 官方镜像」。从桌面页完成首次系统设置。指定版本可在自定义配置中填本机 IPSW，也可克隆本地模板。 |

## 智能体工作环境

- **Agent Zero** 自带 XFCE 桌面、浏览器和文件工作区。创建后在概览打开应用，按向导连接模型。 [官方安装文档](https://github.com/agent0ai/agent-zero/blob/main/docs/setup/installation.md)
- **Flowise** 提供可视化智能体和模型工作流。创建后在概览打开应用，创建管理员账号并连接模型。 [官方部署文档](https://docs.flowiseai.com/configuration/deployment)

两个预设都在 Docker 宿主的本地浏览器打开，每次创建使用独立数据卷。已有环境可在「模板」页安装 Claude Code、Codex CLI、Gemini CLI、Aider、Browser Use 和 OpenHands。

## 手机和平板

| 系统与版本 | 图形系统来源 | 接入要求 |
| --- | --- | --- |
| Android 14／15／16 | Google 官方 Android Emulator 系统镜像。AgentOS 提供带主屏幕和 Google APIs 的 Pixel 6 预设。 | 在「移动设备」创建并启停虚拟手机。支持硬件虚拟化的 Windows、Linux 或 macOS 宿主可使用预设。已有真机、平板、折叠屏模拟器及 Google Play 镜像可通过 ADB 接入。 [AVD 文档](https://developer.android.com/studio/run/managing-avds) |
| iOS／iPadOS | 在 Mac 上用 Xcode 安装所需版本的 Simulator runtime，例如 iOS 26.5。 [Apple Simulator runtimes](https://developer.apple.com/documentation/xcode/downloading-and-installing-additional-xcode-components) | 在「移动设备」选择 iPhone 或 iPad 模拟器。AgentOS 会匹配并启动已配置的设备。 |

### 创建 Android 虚拟手机

1. 在运行 AgentOS 管理端的账户下准备 JDK 和 Android SDK。在 SDK Manager 安装 Android SDK Command-line Tools（latest）、Platform-Tools 和 Emulator，并接受 SDK 许可。在默认目录安装 SDK 或为管理服务设置 `ANDROID_HOME`。 [SDK Manager](https://developer.android.com/tools/sdkmanager)
2. 确认宿主提供硬件虚拟化，Windows 使用 WHPX、Linux 使用 KVM、macOS 使用 Hypervisor.framework，可以执行 `emulator -accel-check` 检查。 [加速要求](https://developer.android.com/studio/run/emulator-acceleration)
3. 在 AgentOS 新建向导的「移动设备」选择 Android 14、15 或 16。首次创建会下载对应的 Google APIs 系统镜像。后续设备共用 SDK 镜像，各自保存应用和用户数据。启动后进入「桌面」操作。

虚拟手机可从 AgentOS 启停。普通移除会停止设备并保留其目录，永久删除会清理该设备目录。已下载的 SDK 系统镜像由 SDK Manager 管理。

### 接入现有 Android 设备

1. 在运行 AgentOS 管理服务的电脑上安装 Android SDK Platform-Tools。让管理服务账户能从 `PATH`、`ANDROID_HOME` 或 Android Studio 的默认 SDK 目录找到 `adb`。 [ADB 文档](https://developer.android.com/tools/adb)
2. 在 Android Studio 的设备管理器下载所需版本的系统镜像并启动 AVD，或用 USB 连接真机并在手机上同意调试授权。运行 `adb devices`，复制状态为 `device` 的设备序列号。
3. 在 AgentOS 新建向导选择「移动设备 → Android 真机或模拟器」，填写序列号，创建后打开「桌面」。支持点击、拖动滑动、长按以及工具栏中的返回、主屏幕和最近应用。ASCII 文本可通过粘贴面板输入。

接入现有设备后，由现有工具管理其镜像和启停。删除接入记录会解除 AgentOS 关联。

### 接入 iPhone／iPad 模拟器

1. 在 AgentOS 的 macOS 宿主安装 Xcode 和对应版本的运行时，在 Xcode 中准备要使用的模拟设备。
2. 在「移动设备」选择 iPhone 或 iPad。可在配置中指定设备的 UDID、名称或运行时。
3. 从「桌面」打开屏幕。使用 idb 操作设备，也可点击工具栏的「在宿主 Mac 打开模拟器」并授予运行服务的账户 macOS 辅助功能权限。删除接入记录会保留模拟器及其数据。

### 创建本地 macOS 虚拟机

在支持 Virtualization.framework 的 Apple Silicon Mac 上安装 Tart。新建时可选 `latest` 下载 Apple 官方 IPSW，也可填写特定版本 IPSW 的本机绝对路径。首启完成系统设置后，可将关机的实例作为本地模板，后续从「macOS 桌面 · 本地模板克隆」创建独立 VM。普通移除保留虚拟机，永久删除才移除实例。AgentOS 服务重启后，如内置 VNC 连接已失效，可停止并启动该 VM 以重建连接。

## 厂商公开的 Bot 电脑环境

- Grok Bot 每位成员使用一台运行 Debian 系 Linux 的 Firecracker microVM。官方说明镜像由 SpaceXSI 自建维护，开通方式为托管电脑。 [Grok Bot 电脑](https://docs.grok.com/grok-bot/security/bot-computers)
- Meta Muse 提供带浏览器的持久 Linux VM，Agent 运行在拥有独立 Debian 根文件系统的 `systemd-nspawn` 容器。官方安全说明没有提供可下载的托管 VM 镜像。 [Muse Secure VM](https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse)
- Devin 的 Linux 默认镜像是 Ubuntu 22.04，另有 24.04 和 26.04 选项，都提供 Chrome 和桌面。Windows、macOS 有各自托管桌面，Android Emulator 和 iOS Simulator 有各自的显示入口。 [Linux 基础镜像](https://docs.devin.ai/onboard-devin/environment/base-images) · [Windows](https://docs.devin.ai/onboard-devin/environment/windows-support) · [macOS 与 iOS](https://docs.devin.ai/onboard-devin/environment/macos-support) · [Android](https://docs.devin.ai/onboard-devin/environment/android-emulation)
