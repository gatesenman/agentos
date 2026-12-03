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

```bash

## Technik

- Go 1.27+
- Desktop-Client (siehe cmd/agentos-desktop)
- Optionales Docker-Umgebungsimage

## Mitwirken

Issues und Pull Requests sind willkommen. Siehe [CONTRIBUTING.md](CONTRIBUTING.md). Falls [SECURITY.md](SECURITY.md) vorhanden ist, melden Sie Sicherheitsprobleme vertraulich gemäß dieser Datei, und halten Sie sich beim Mitwirken an [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Lizenz

Dieses Repository enthält keine LICENSE-Datei; die Lizenz ist daher nicht angegeben.
