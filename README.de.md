# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md) · [Français](README.fr.md) · **Deutsch** · [Português](README.pt.md) · [Русский](README.ru.md)

Eine Betriebsumgebung und ein Desktop für KI-Agenten

**0.1.22** · Eine Laufumgebung und ein Desktop für Agenten: verwaltet Laufzeiten, Agentenprozesse, Dateien und entfernte Desktops. In Go umgesetzt.

*Desktop, dunkles Thema / Desktop, dark theme*

*Umgebungsliste / Environment list*

*Agentendialog / Agent dialog*

*Dateimanager / File manager*

- Desktop-Client für Umgebungen, Agenten, Protokolle, Leistung und Dateien; dunkles Thema und chinesische/englische Oberfläche.
- Mehrere Umgebungsanbieter (einschließlich Docker-Desktop-Images) und lokale VM-Unterstützung; siehe `docs/local-vms.md`.
- HTTP-APIs für Umgebungen, Sitzungen und Agentenföderation; Dokumentation in `docs/`.
- Makefile-Ziele bauen die Desktop-App und die CLI-Komponenten.

- Go 1.27+
- Desktop-Client (siehe `cmd/agentos-desktop`)
- Optionales Docker-Umgebungsimage

Der Quellcode liegt im Wurzelverzeichnis des Repositories. Dieses Repository enthält keine Installer.

```bash
make
```
Module und APIs stehen in der Dokumentation darunter.

## Screenshots

![Desktop, dunkles Thema](docs/screenshots/desktop-dark.png)

*Desktop, dunkles Thema*

![Umgebungsliste](docs/screenshots/desktop-envs.png)

*Umgebungsliste*

![Agentendialog](docs/screenshots/desktop-agent-dialog.png)

*Agentendialog*

![Dateimanager](docs/screenshots/desktop-files.png)

*Dateimanager*

## Funktionen

- Desktop-Client für Umgebungen, Agenten, Protokolle, Leistung und Dateien; dunkles Thema und chinesische/englische Oberfläche.
- Mehrere Umgebungsanbieter (einschließlich Docker-Desktop-Abbildern) und lokale VM-Unterstützung; siehe `docs/local-vms.md`.
- HTTP-APIs für Umgebungen, Sitzungen und Agentenföderation; Dokumentation in `docs/`.
- Makefile-Ziele bauen die Desktop-App und die CLI-Komponenten.

## Voraussetzungen

- Go 1.27+
- Desktop (siehe `cmd/agentos-desktop`)
- Optionales Docker-Umgebungsimage

## Installation

Der Quellcode liegt im Wurzelverzeichnis des Repositories. Dieses Repository enthält keine Installer.


## Technik

- Go 1.27+
- Desktop-Client (siehe cmd/agentos-desktop)
- Optionales Docker-Umgebungsimage

## Mitwirken

Issues und Pull Requests sind willkommen. Siehe [CONTRIBUTING.md](CONTRIBUTING.md). Falls [SECURITY.md](SECURITY.md) vorhanden ist, melden Sie Sicherheitsprobleme vertraulich gemäß dieser Datei, und halten Sie sich beim Mitwirken an [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Lizenz

Dieses Repository enthält keine LICENSE-Datei; die Lizenz ist daher nicht angegeben.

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

