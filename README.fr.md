# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md) · **Français** · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

Un environnement d'exploitation et un bureau pour les agents IA

**0.1.22** · Un environnement d'exécution et un bureau pour agents : gère les runtimes, les processus d'agents, les fichiers et les bureaux distants. Mis en œuvre en Go.

*Bureau, thème sombre / Desktop, dark theme*

*Liste des environnements / Environment list*

*Dialogue de l'agent / Agent dialog*

*Gestionnaire de fichiers / File manager*

- Client de bureau pour les environnements, agents, journaux, performances et fichiers ; thème sombre et interface chinois/anglais.
- Plusieurs fournisseurs d'environnement (y compris des images de bureau Docker) et prise en charge des VM locales ; voir `docs/local-vms.md`.
- APIs HTTP pour les environnements, les sessions et la fédération d'agents ; documentation dans `docs/`.
- Les cibles Makefile construisent l'application de bureau et les composants CLI.

- Go 1.27+
- Client de bureau (voir `cmd/agentos-desktop`)
- Image d'environnement Docker facultative

Les sources sont à la racine du dépôt. Ce dépôt ne contient pas d'installeurs.

```bash
make
```
Voir la documentation ci-dessous pour les modules et les APIs.

## Captures d'écran

![Bureau, thème sombre](docs/screenshots/desktop-dark.png)

*Bureau, thème sombre*

![Liste des environnements](docs/screenshots/desktop-envs.png)

*Liste des environnements*

![Boîte de dialogue de l'agent](docs/screenshots/desktop-agent-dialog.png)

*Boîte de dialogue de l'agent*

![Gestionnaire de fichiers](docs/screenshots/desktop-files.png)

*Gestionnaire de fichiers*

## Fonctionnalités

- Client de bureau pour les environnements, agents, journaux, performances et fichiers ; thème sombre et IU chinois/anglais.
- Plusieurs fournisseurs d'environnement (y compris des images de bureau Docker) et la prise en charge des VM locales ; voir `docs/local-vms.md`.
- API HTTP pour les environnements, les sessions et la fédération d'agents ; la documentation est dans `docs/`.
- Les cibles Makefile construisent l'application bureau et les composants de la CLI.

## Prérequis

- Go 1.27+
- Bureau (voir `cmd/agentos-desktop`)
- Image d'environnement Docker facultative

## Installation

Les sources sont à la racine du dépôt. Ce dépôt ne contient pas d'installeurs.

```bash

## Pile technique

- Go 1.27+
- Client de bureau (voir cmd/agentos-desktop)
- Image d'environnement Docker facultative

## Contribution

Les issues et les pull requests sont les bienvenues. Voir [CONTRIBUTING.md](CONTRIBUTING.md). Si [SECURITY.md](SECURITY.md) existe, signalez les problèmes de sécurité en privé selon ce document, et respectez [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) lorsque vous participez.

## Licence

Ce dépôt n'inclut pas de fichier LICENSE ; la licence n'est donc pas spécifiée.
