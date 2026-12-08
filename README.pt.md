# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · **Português** · [Русский](README.ru.md)

Um ambiente de operação e um ambiente de trabalho para agentes de IA

**0.1.22** · Um ambiente de execução e um ambiente de trabalho para agentes: gere tempos de execução, processos de agentes, ficheiros e ambientes de trabalho remotos. Implementado em Go.

*Ambiente de trabalho, tema escuro / Desktop, dark theme*

*Lista de ambientes / Environment list*

*Diálogo do agente / Agent dialog*

*Gestor de ficheiros / File manager*

- Cliente de ambiente de trabalho para ambientes, agentes, registos, desempenho e ficheiros; tema escuro e interface em chinês/inglês.
- Vários fornecedores de ambiente (incluindo imagens de ambiente de trabalho Docker) e suporte a VMs locais; ver `docs/local-vms.md`.
- APIs HTTP para ambientes, sessões e federação de agentes; documentação em `docs/`.
- Os alvos do Makefile compilam a aplicação de ambiente de trabalho e os componentes CLI.

- Go 1.27+
- Cliente de ambiente de trabalho (ver `cmd/agentos-desktop`)
- Imagem de ambiente Docker opcional

O código está na raiz do repositório. Este repositório não inclui instaladores.

```bash
make
```
Consulte a documentação abaixo para módulos e APIs.

## Capturas de ecrã

![Ambiente de trabalho, tema escuro](docs/screenshots/desktop-dark.png)

*Ambiente de trabalho, tema escuro*

![Lista de ambientes](docs/screenshots/desktop-envs.png)

*Lista de ambientes*

![Caixa de diálogo do agente](docs/screenshots/desktop-agent-dialog.png)

*Caixa de diálogo do agente*

![Gestor de ficheiros](docs/screenshots/desktop-files.png)

*Gestor de ficheiros*

## Funcionalidades

- Cliente de ambiente de trabalho para ambientes, agentes, registos, desempenho e ficheiros; tema escuro e IU em chinês/inglês.
- Vários fornecedores de ambiente (incluindo imagens de ambiente de trabalho Docker) e suporte a VM locais; ver `docs/local-vms.md`.
- API HTTP para ambientes, sessões e federação de agentes; a documentação está em `docs/`.
- Os alvos do Makefile compilam a aplicação de ambiente de trabalho e os componentes da CLI.

## Requisitos

- Go 1.27+
- Ambiente de trabalho (ver `cmd/agentos-desktop`)
- Imagem de ambiente Docker opcional

## Instalação

O código está na raiz do repositório. Este repositório não inclui instaladores.


## Stack tecnológica

- Go 1.27+
- Cliente de ambiente de trabalho (ver cmd/agentos-desktop)
- Imagem de ambiente Docker opcional

## Contribuir

Issues e pull requests são bem-vindos. Consulte [CONTRIBUTING.md](CONTRIBUTING.md). Se existir [SECURITY.md](SECURITY.md), reporte problemas de segurança em privado conforme esse ficheiro, e siga [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) ao participar.

## Licença

Este repositório não inclui um ficheiro LICENSE, pelo que a licença não está especificada.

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

