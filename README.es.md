# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · **Español** · [Français](README.fr.md) · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

Un entorno de operación y un escritorio para agentes de IA

**0.1.22** · Un entorno de ejecución y un escritorio para agentes: gestiona tiempos de ejecución, procesos de agentes, archivos y escritorios remotos. Implementado en Go.

*Escritorio, tema oscuro / Desktop, dark theme*

*Lista de entornos / Environment list*

*Diálogo del agente / Agent dialog*

*Gestor de archivos / File manager*

- Cliente de escritorio para entornos, agentes, registros, rendimiento y archivos; tema oscuro e interfaz en chino/inglés.
- Varios proveedores de entorno (incluidas imágenes de escritorio Docker) y compatibilidad con VM locales; véase `docs/local-vms.md`.
- APIs HTTP para entornos, sesiones y federación de agentes; documentación en `docs/`.
- Los objetivos del Makefile construyen la aplicación de escritorio y los componentes CLI.

- Go 1.27+
- Cliente de escritorio (véase `cmd/agentos-desktop`)
- Imagen de entorno Docker opcional

El código está en la raíz del repositorio. Este repositorio no incluye instaladores.

```bash
make
```
Consulte la documentación siguiente para módulos y APIs.

## Capturas de pantalla

![Escritorio, tema oscuro](docs/screenshots/desktop-dark.png)

*Escritorio, tema oscuro*

![Lista de entornos](docs/screenshots/desktop-envs.png)

*Lista de entornos*

![Cuadro de diálogo del agente](docs/screenshots/desktop-agent-dialog.png)

*Cuadro de diálogo del agente*

![Administrador de archivos](docs/screenshots/desktop-files.png)

*Administrador de archivos*

## Funciones

- Cliente de escritorio para entornos, agentes, registros, rendimiento y archivos; tema oscuro e IU en chino/inglés.
- Varios proveedores de entorno (incluidas imágenes de escritorio Docker) y compatibilidad con VM locales; véase `docs/local-vms.md`.
- API HTTP para entornos, sesiones y federación de agentes; la documentación está en `docs/`.
- Los destinos de Makefile construyen la aplicación de escritorio y los componentes de la CLI.

## Requisitos

- Go 1.27+
- Escritorio (véase `cmd/agentos-desktop`)
- Imagen de entorno Docker opcional

## Instalación

El código está en la raíz del repositorio. Este repositorio no incluye instaladores.


## Stack tecnológico

- Go 1.27+
- Cliente de escritorio (véase cmd/agentos-desktop)
- Imagen de entorno Docker opcional

## Contribuir

Se aceptan incidencias y solicitudes de incorporación. Consulte [CONTRIBUTING.md](CONTRIBUTING.md). Si existe [SECURITY.md](SECURITY.md), informe los problemas de seguridad en privado según ese documento, y siga [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) al participar.

## Licencia

Este repositorio no incluye un archivo LICENSE, por lo que la licencia no está especificada.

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

