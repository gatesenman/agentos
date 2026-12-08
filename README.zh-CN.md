# AgentOS

[English](README.md) · **简体中文** · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

AgentOS — 面向智能体的操作系统与桌面环境

**0.1.22** · 面向智能体的操作系统与桌面环境：管理运行环境、智能体进程、文件与远程桌面，用 Go 实现。

*桌面深色界面 / Desktop, dark theme*

*运行环境列表 / Environment list*

*智能体对话框 / Agent dialog*

*文件管理 / File manager*

- 桌面客户端：环境、智能体、日志、性能与文件管理，支持深色主题与中英文界面。
- 多种环境提供方（含 Docker 桌面镜像）与本地虚拟机相关能力，见 `docs/local-vms.md`。
- HTTP API：环境、会话与智能体联邦等，文档在 `docs/`。
- 可用 Makefile 一键构建桌面端与命令行组件。

- Go 1.27+
- 桌面端（见 `cmd/agentos-desktop`）
- 可选 Docker 环境镜像

源码在仓库根目录。本仓库不包含安装包。

```bash
make
```
更完整的模块与 API 说明见下方文档。

- [REST API](docs/api.md)
- [Server⇄Node 协议](docs/protocol.md)
- [模块划分](docs/modules.md)
- [docs/local-vms.md](docs/local-vms.md)
- [模块说明](docs/modules.md)
- [API](docs/api.md)
- [本地虚拟机](docs/local-vms.md)
- [桌面端](cmd/agentos-desktop/README.md)

欢迎通过 Issue 和 Pull Request 参与，详见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。参与时请遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。

本项目使用 MIT 许可证。详见 [LICENSE](LICENSE) 文件。

## 界面截图

![桌面深色界面](docs/screenshots/desktop-dark.png)

*桌面深色界面*

![运行环境列表](docs/screenshots/desktop-envs.png)

*运行环境列表*

![智能体对话框](docs/screenshots/desktop-agent-dialog.png)

*智能体对话框*

![文件管理](docs/screenshots/desktop-files.png)

*文件管理*

## 功能特性

- 桌面客户端：环境、智能体、日志、性能与文件管理，支持深色主题与中英文界面。
- 多种环境提供方（含 Docker 桌面镜像）与本地虚拟机相关能力，见 `docs/local-vms.md`。
- HTTP API：环境、会话与智能体联邦等，文档在 `docs/`。
- 可用 Makefile 一键构建桌面端与命令行组件。

## 运行环境

- Go 1.27+
- 桌面端（见 `cmd/agentos-desktop`）
- 可选 Docker 环境镜像

## 安装

源码在仓库根目录。本仓库不包含安装包。


## 技术栈

- Go 1.27+
- 桌面端（见 cmd/agentos-desktop）
- 可选 Docker 环境镜像

## 贡献

欢迎通过 Issue 和 Pull Request 参与，详见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。参与时请遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。

## 安全

请通过 [GitHub Security Advisories](https://github.com/gatesenman/agentos/security/advisories/new) 私下报告安全漏洞，不要在公开 Issue 中报告。详见 [SECURITY.md](SECURITY.md)。

## 许可证

本项目使用 MIT 许可证。详见 [LICENSE](LICENSE) 文件。

## 版本检查与更新

- **当前版本**：见本仓库 `package.json` / `VERSION` / 应用关于对话框中的版本号。
- **检查最新版**：打开 [GitHub Releases](https://github.com/gatesenman/agentos/releases/latest)，或在桌面应用中使用 **帮助 → 检查更新…**（若提供）。
- **在线更新**：桌面安装版可从关于/帮助入口下载最新 Release 安装包并打开安装；库与 CLI 请使用对应包管理器或 `git pull` 后按文档重新安装。
- **命令行检查（可选）**：

```bash
curl -s https://api.github.com/repos/gatesenman/agentos/releases/latest | python3 -c "import sys,json; d=json.load(sys.stdin); print(d.get('tag_name'), d.get('html_url'))"
```

## 版权说明

Copyright © 2026 gaosichun540（ken · https://x.com/gaosichun540）

