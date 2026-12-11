# 本机虚拟机（Local VMs）— AgentOS 0.1.5

AgentOS 在 **Windows 宿主**上通过 **Hyper-V**（提供方 `hyperv`）**全自动**创建可直接使用的桌面虚拟机：
自动下载官方镜像 → 生成无人值守应答盘 → 创建 Gen2 VM → 无人值守安装 → 生成登录账户 → 内置终端 / 文件 / 桌面。
在向导的「自动安装系统」选中系统后，点击「安装系统」。

在「设置 → 虚拟化」可为新虚拟机设定默认存储位置。填写管理端 Windows 的本地绝对路径，留空使用系统默认位置。新建向导的「高级选项」可单独指定某台虚拟机的目录。已创建的虚拟机继续使用各自保存的位置。

| | Ubuntu 24.04 桌面 | Windows 11 | Fedora 44 Xfce | macOS |
|---|---|---|---|---|
| 预设 | `hyperv-ubuntu-2404` | `hyperv-windows11` | `hyperv-fedora` | `hyperv-macos`（置灰）→ `ssh-mac` |
| 镜像 | ubuntu-24.04.5.1-desktop-amd64.iso（官方，SHA-256 校验） | Win11 25H2 企业版评估版（微软直链，zh-CN / en-US，90 天评估） | Fedora 44 Everything netinst | 不提供（Apple 许可） |
| 无人值守 | autoinstall（CIDATA 应答盘 + GRUB 键入启动参数） | autounattend.xml（跳过 TPM/联网检查、本地管理员、自动登录） | kickstart（OEMDRV 应答盘） | — |
| 桌面 | 内置桌面页签（x11vnc 仅本机监听，经 SSH 隧道）+ Hyper-V 窗口 | 系统远程桌面（mstsc，已预填账户）+ 内置桌面页签（TightVNC 仅本机，经 SSH 隧道）+ Hyper-V 窗口 | 内置桌面页签（Xfce 和 x11vnc，经 SSH 隧道）+ Hyper-V 窗口 | 远程 Mac：SSH + 屏幕共享 |
| 终端 / 文件 | SSH（生成 ed25519 密钥，主机密钥预置并固定） | OpenSSH Server（管理员 authorized_keys） | SSH | SSH |
| 账户 | `agent` + 随机密码（界面可显示/复制） | 同左（本地管理员） | 同左 | 用户填写 |

## 流程与阶段（`config.phase`）

`download` → `create` → `install` → `configure` → `ready`。进度写入 `/envs/{id}/logs`，界面「概览」显示进度卡片与实时画面（`GET /envs/{id}/screenshot`，来自 Hyper-V 缩略图，安装期间也可用）。

- ISO 缓存：`<store_root>\iso`（默认 `D:\AgentOS-VMs\iso`），断点续传（`.partial` + HTTP Range），校验 SHA-256 后写 `.sha256ok` 标记；删除虚拟机**不会**删除 ISO。
- 应答盘：纯 Go 写出的 ISO 9660 + Joliet（无外部工具），安装完成后弹出并删除。
- 启动顺序：硬盘 → 安装光盘 → 网络。空盘自动落到安装盘；装好后从硬盘启动；中途重启/服务重启可继续（`CreateResumer`，服务重启后自动续跑）。
- 超时：整体 4 小时（`ProvisionTimeouter`）；客户机就绪等待 Ubuntu/Fedora 75 分钟、Windows 90 分钟。
- 配置在每个阶段即时保存（`env.SaveConfig`）。移除环境时，默认关机并保留虚拟机资源。勾选永久删除才会清理残留 VM 和磁盘。

## 网络不好 / 需要代理时

- Ubuntu：autoinstall 设置 `apt.fallback: offline-install`，连不上软件源也能用 ISO 自带软件**离线装完**；需要联网的组件（x11vnc、Hyper-V KVP 工具、中文字体/输入法）由 `agentos-packages.service` 在每次开机联网后自动补装，装好即停用。
- 可选 `install_proxy`（高级设置，如 `http://192.168.1.10:7890`）：Ubuntu 安装器与 apt、Fedora kickstart 软件源都会走该代理（Windows 不需要联网，OpenSSH/TightVNC 安装包随应答盘提供）。

## 能力矩阵（hyperv）

| Capability | 支持 | 说明 |
|---|---|---|
| lifecycle | ✓ | 创建、启动、关机、移除环境。永久删除会移除 VM 及磁盘目录。 |
| exec / files | ✓ | 经客户机 SSH（复用 ssh 提供方） |
| desktop.vnc | ✓ | Ubuntu / Windows / Fedora：SSH 隧道到客户机 127.0.0.1:5900 |
| screenshot | ✓ | `GET /envs/{id}/screenshot?w=` → PNG |
| open native | ✓ | `POST /envs/{id}/open {"kind":"console"|"rdp"}` → vmconnect / mstsc（cmdkey 预填凭据） |
| metrics | ✓ | Hyper-V CPU/内存 + VHDX 占用；连上客户机后补充客户机指标 |
| CapMacGuest | false | Apple 许可：Windows 宿主不能正版运行 macOS |

## 检测与权限

1. 探测 `Get-Command Get-VM` + `Get-VMHost`（真正调用一次，确认有权限）。
2. 没有权限：卡片置灰并说明——以管理员运行 AgentOS，或加入「Hyper-V Administrators」组。**0.1.5 安装程序会自动把当前用户加入该组**（重新登录后生效，此后无需管理员运行）。
3. **Windows 预览版过期检测（0.1.5 新增）**：读取 `Kernel-ExpirationDate`；Insider 版本过期后 Hyper-V 无法加载虚拟机固件（`Microsoft Virtual BIOS … 0x80090006 无效签名`），任何 VM 都起不来。此时卡片置灰并提示升级 Windows；`Start-VM` 的此类错误也会翻译成可操作的中文提示。
4. PowerShell 输出强制 UTF-8，本地化错误信息不再乱码；只保留错误正文，去掉「所在位置…」噪音。

Hyper-V 不可用时，AgentOS 会查找装有 `qemu-system-x86_64` 的 WSL 发行版。以 Ubuntu WSL2 为例，可在发行版中安装 `qemu-system-x86 qemu-utils ovmf swtpm`。新建虚拟机将记录所使用的发行版，供后续启动、停止和删除使用。KVM 无法初始化时，QEMU 会使用 TCG 软件模拟。

### 从预装系统盘启动

「Ubuntu 24.04 桌面 · 预装系统盘」下载固定版本的 Canonical VHDX 压缩包，验证 SHA-256 后缓存到 VM 存储根目录下的 `images`。Hyper-V 和 WSL QEMU 都直接从各自的 VHDX 副本开机。首次开机可能出现 Ubuntu 欢迎向导。QEMU 使用软件模拟时，首次账号配置可能耗时较长，可在「桌面」页查看进度。

「从虚拟磁盘创建」可填写宿主绝对路径，使用已有的独立 VHDX，WSL QEMU 也支持独立 QCOW2。选择与源盘匹配的固件代数。AgentOS 保留原盘，管理和删除的是 VM 的副本。导入实例通过 Hyper-V 控制台或 QEMU 的「桌面」页完成来宾初始化。需要终端、文件或安装 AI 工具时，可以在来宾配置 SSH 后把它添加为 SSH 环境。

### 远程桌面与 AI 环境

新建向导的「桌面镜像」提供 Webtop Ubuntu XFCE、Debian XFCE、Alpine XFCE、Fedora KDE，以及预装虚拟磁盘入口。AI 环境分组提供 JupyterLab、PyTorch、TensorFlow、Ollama、vLLM、Open WebUI、n8n 和 ComfyUI。Notebook 的首次访问令牌可在容器终端用 `jupyter server list` 查看。Open WebUI 和 n8n 在首次访问时创建账号。Ollama 可以在容器终端拉取模型，vLLM 会在首次启动时下载预设模型。

Windows、Linux、macOS 和移动设备的版本与宿主要求见[图形系统镜像目录](desktop-images.md)。

应用入口出现在环境概览。Docker 把应用端口映射到宿主的 `127.0.0.1`，请在该宿主的浏览器打开。Webtop 使用浏览器视为安全上下文的本机回环地址。预设的数据卷在同一容器停启后保留。永久删除会清掉这些卷，需要保留的项目请先备份。

带 NVIDIA 标签的预设需要宿主 NVIDIA 驱动和 Docker GPU 支持。用 Windows 时，需要 Docker Desktop 的 WSL2 后端和支持 WSL2 的 NVIDIA 驱动。JupyterLab、TensorFlow 和 Ollama CPU 预设可在没有 GPU 的宿主运行。

QEMU 提供内嵌控制台和安装画面。CPU、内存和磁盘等选项在创建时确定。缺少安装介质时，可从同一环境填写管理端上的 ISO 路径并继续创建。Ubuntu 无人值守安装会先让安装器关机，再从虚拟磁盘启动。软件模拟下安装耗时取决于宿主性能。系统盘启动后可先使用桌面控制台，Ubuntu 联网后会由 `agentos-packages.service` 安装 OpenSSH。

## macOS

Apple 软件许可只允许在 Apple 硬件上虚拟化 macOS：

- **Windows / Linux / Intel Mac / 无嵌套虚拟化的虚拟化 macOS 宿主**：本地 macOS 虚拟机卡片自动置灰并说明原因，提供合规替代 **「远程 Mac（SSH + 屏幕共享）」**（预设 `ssh-mac`，在 Mac 上开启「远程登录」和「屏幕共享」后填写地址即可，桌面走 VNC 5900）。
- **物理 Apple Silicon Mac（`kern.hv_support=1` + Tart）**：通过提供方 `macosvm` 支持「macOS 桌面 · 本地模板克隆」（`macos-vm-template`，APFS 写时复制克隆本地模板）与「本地虚拟机 · macOS（Apple 官方 IPSW）」（`macos-vm-ipsw`，调用 Apple 官方 `VZMacOSRestoreImage`）。严格拒绝任何第三方远程/OCI 预打包 macOS 磁盘，不内置个人凭据。

## 配置字段（摘录）

`guest_os`, `language`（zh-CN|en-US）, `unattended`（默认 true）, `guest_user`, `guest_password`（x-secret）, `ssh_private_key`（x-secret）, `ssh_public_key`, `host_key_private`（x-secret）, `host_key`（指纹）, `hostname`, `mac_address`（静态，便于 ARP 找 IP）, `phase`, `install_seconds`, `guest_address`, `enable_vnc`, `vnc_port`, `store_root`, `switch_name`（默认 Default Switch）。
