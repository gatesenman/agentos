# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · **繁體中文** · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

AgentOS — 面向智能體的操作系統與桌面環境

**0.1.22** · 面向智能體的操作系統與桌面環境：管理運行環境、智能體處理程序、文件與遠程桌面，用 Go 實現。

*桌面深色介面 / Desktop, dark theme*

*運行環境列表 / Environment list*

*智能體對話框 / Agent dialog*

*文件管理 / File manager*

- 桌面客戶端：環境、智能體、日誌、性能與文件管理，支持深色主題與中英文介面。
- 多種環境提供方（含 Docker 桌面鏡像）與本地虛擬機相關能力，見 `docs/local-vms.md`。
- HTTP API：環境、會話與智能體聯邦等，文檔在 `docs/`。
- 可用 Makefile 一鍵構建桌面端與命令行元件。

- Go 1.27+
- 桌面端（見 `cmd/agentos-desktop`）
- 可選 Docker 環境鏡像

源碼在倉庫根目錄。本倉庫不包含安裝包。

```bash
make
```
更完整的模塊與 API 說明見下方文檔。

- [REST API](docs/api.md)
- [Server⇄Node 協議](docs/protocol.md)
- [模塊劃分](docs/modules.md)
- [docs/local-vms.md](docs/local-vms.md)
- [模塊說明](docs/modules.md)
- [API](docs/api.md)
- [本地虛擬機](docs/local-vms.md)
- [桌面端](cmd/agentos-desktop/README.md)

歡迎通過 Issue 和 Pull Request 參與，詳見 [CONTRIBUTING.md](CONTRIBUTING.md)。安全問題請按 [SECURITY.md](SECURITY.md) 私下報告。參與時請遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。

本專案使用 MIT 授權條款。詳見 [LICENSE](LICENSE) 檔案。

## 介面截圖

![桌面深色介面](docs/screenshots/desktop-dark.png)

*桌面深色介面*

![運行環境列表](docs/screenshots/desktop-envs.png)

*運行環境列表*

![智能體對話框](docs/screenshots/desktop-agent-dialog.png)

*智能體對話框*

![文件管理](docs/screenshots/desktop-files.png)

*文件管理*

## 功能特色

- 桌面客戶端：環境、智能體、日誌、性能與文件管理，支持深色主題與中英文介面。
- 多種環境提供方（含 Docker 桌面鏡像）與本地虛擬機相關能力，見 `docs/local-vms.md`。
- HTTP API：環境、會話與智能體聯邦等，文檔在 `docs/`。
- 可用 Makefile 一鍵構建桌面端與命令行元件。

## 執行環境

- Go 1.27+
- 桌面端（見 `cmd/agentos-desktop`）
- 可選 Docker 環境鏡像

## 安裝

源碼在倉庫根目錄。本倉庫不包含安裝包。


## 技術棧

- Go 1.27+
- 桌面端（見 cmd/agentos-desktop）
- 可選 Docker 環境鏡像

## 貢獻

歡迎透過 Issue 和 Pull Request 參與，詳見 [CONTRIBUTING.md](CONTRIBUTING.md)。安全問題請按 [SECURITY.md](SECURITY.md) 私下回報。參與時請遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。

## 安全性

請透過 [GitHub Security Advisories](https://github.com/gatesenman/agentos/security/advisories/new) 私下回報安全漏洞，不要在公開 Issue 中回報。詳見 [SECURITY.md](SECURITY.md)。

## 授權條款

本專案使用 MIT 授權條款。詳見 [LICENSE](LICENSE) 檔案。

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

