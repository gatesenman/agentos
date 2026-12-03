# AgentOS

**English** · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

An operating environment and desktop for AI agents

**0.1.22** · An operating environment and desktop for agents: manage runtimes, agent processes, files, and remote desktops. Implemented in Go.

*桌面深色界面 / Desktop, dark theme*

*运行环境列表 / Environment list*

*智能体对话框 / Agent dialog*

*文件管理 / File manager*

- Desktop client for environments, agents, logs, performance, and files; dark theme and Chinese/English UI.
- Multiple environment providers (including Docker desktop images) and local VM support; see `docs/local-vms.md`.
- HTTP APIs for environments, sessions, and agent federation; docs in `docs/`.
- Makefile targets build the desktop app and CLI components.

- Go 1.27+
- Desktop client (see cmd/agentos-desktop)
- Optional Docker environment image

Source is at the repository root. This repository does not include installers.

```bash
make
```
See the docs below for modules and APIs.

## Screenshots

![Desktop, dark theme](docs/screenshots/desktop-dark.png)

*Desktop, dark theme*

![Environment list](docs/screenshots/desktop-envs.png)

*Environment list*

![Agent dialog](docs/screenshots/desktop-agent-dialog.png)

*Agent dialog*

![File manager](docs/screenshots/desktop-files.png)

*File manager*

## Features

- Desktop client for environments, agents, logs, performance, and files; dark theme and Chinese/English UI.
- Multiple environment providers (including Docker desktop images) and local VM support; see `docs/local-vms.md`.
- HTTP APIs for environments, sessions, and agent federation; docs in `docs/`.
- Makefile targets build the desktop app and CLI components.

## Requirements

- Go 1.27+
- Desktop (see `cmd/agentos-desktop`)
- Optional Docker environment image

## Installation

Source is at the repository root. This repository does not include installers.

```bash

## Tech stack

- Go 1.27+
- Desktop client (see cmd/agentos-desktop)
- Optional Docker environment image

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md). Please report security issues privately as described in [SECURITY.md](SECURITY.md), and follow [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) when participating.

## Security

Please report vulnerabilities privately via [GitHub Security Advisories](https://github.com/gatesenman/agentos/security/advisories/new). Do not open public issues for security reports. See [SECURITY.md](SECURITY.md).

## License

This project is licensed under the MIT license. See the [LICENSE](LICENSE) file for details.
