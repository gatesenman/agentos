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

```bash

## Stack tecnológica

- Go 1.27+
- Cliente de ambiente de trabalho (ver cmd/agentos-desktop)
- Imagem de ambiente Docker opcional

## Contribuir

Issues e pull requests são bem-vindos. Consulte [CONTRIBUTING.md](CONTRIBUTING.md). Se existir [SECURITY.md](SECURITY.md), reporte problemas de segurança em privado conforme esse ficheiro, e siga [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) ao participar.

## Licença

Este repositório não inclui um ficheiro LICENSE, pelo que a licença não está especificada.
