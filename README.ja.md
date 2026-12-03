# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · **日本語** · [한국어](README.ko.md) · [Español](README.es.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

AI エージェント向けの運用環境とデスクトップ

**0.1.22** · エージェント向けの実行環境とデスクトップ：ランタイム、エージェントプロセス、ファイル、リモートデスクトップを管理します。Go で実装されています。

*デスクトップ（ダークテーマ） / Desktop, dark theme*

*実行環境一覧 / Environment list*

*エージェントダイアログ / Agent dialog*

*ファイル管理 / File manager*

- 環境、エージェント、ログ、性能、ファイル向けのデスクトップクライアント。ダークテーマと中国語 / 英語 UI。
- 複数の環境プロバイダー（Docker デスクトップイメージを含む）とローカル VM 対応。`docs/local-vms.md` を参照。
- 環境、セッション、エージェント連携向けの HTTP API。文書は `docs/`。
- Makefile のターゲットでデスクトップアプリと CLI コンポーネントを構築します。

- Go 1.27+
- デスクトップ端（`cmd/agentos-desktop` を参照）
- 任意の Docker 環境イメージ

ソースはリポジトリのルートにあります。本リポジトリにインストーラーは含まれません。

```bash
make
```
モジュールと API は下記の文書を参照してください。

## スクリーンショット

![デスクトップ、ダークテーマ](docs/screenshots/desktop-dark.png)

*デスクトップ、ダークテーマ*

![環境一覧](docs/screenshots/desktop-envs.png)

*環境一覧*

![エージェントダイアログ](docs/screenshots/desktop-agent-dialog.png)

*エージェントダイアログ*

![ファイルマネージャ](docs/screenshots/desktop-files.png)

*ファイルマネージャ*

## 機能

- 環境、エージェント、ログ、性能、ファイル向けのデスクトップクライアント。ダークテーマと中国語 / 英語 UI。
- 複数の環境プロバイダ（Docker デスクトップイメージを含む）とローカル VM のサポート。`docs/local-vms.md` を参照。
- 環境、セッション、エージェント連携向けの HTTP API。文書は `docs/` にあります。
- Makefile のターゲットでデスクトップアプリと CLI 部品を構築します。

## 動作環境

- Go 1.27 以降
- デスクトップ（`cmd/agentos-desktop` を参照）
- 任意の Docker 環境イメージ

## インストール

ソースはリポジトリのルートにあります。本リポジトリにインストーラーは含まれません。

```bash

## 技術スタック

- Go 1.27+
- デスクトップ端（cmd/agentos-desktop を参照）
- 任意の Docker 環境イメージ

## 貢献

Issue とプルリクエストを歓迎します。詳細は [CONTRIBUTING.md](CONTRIBUTING.md) を参照してください。 [SECURITY.md](SECURITY.md) がある場合は、その手順に従ってセキュリティ問題を非公開で報告し、参加時は [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) を守ってください。

## ライセンス

このリポジトリには LICENSE ファイルがなく、ライセンスは未指定です。
