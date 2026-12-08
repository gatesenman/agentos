# AgentOS

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · **한국어** · [Español](README.es.md) · [Français](README.fr.md) · [Deutsch](README.de.md) · [Português](README.pt.md) · [Русский](README.ru.md)

AI 에이전트를 위한 운영 환경과 데스크톱

**0.1.22** · 에이전트를 위한 실행 환경과 데스크톱: 런타임, 에이전트 프로세스, 파일, 원격 데스크톱을 관리합니다. Go로 구현되었습니다.

*데스크톱(어두운 테마) / Desktop, dark theme*

*실행 환경 목록 / Environment list*

*에이전트 대화 상자 / Agent dialog*

*파일 관리 / File manager*

- 환경, 에이전트, 로그, 성능, 파일을 위한 데스크톱 클라이언트. 어두운 테마와 중국어/영어 UI.
- 여러 환경 공급자(Docker 데스크톱 이미지 포함)와 로컬 VM 지원. `docs/local-vms.md`를 보세요.
- 환경, 세션, 에이전트 연합용 HTTP API. 문서는 `docs/`에 있습니다.
- Makefile 대상으로 데스크톱 앱과 CLI 구성 요소를 빌드합니다.

- Go 1.27+
- 데스크톱 클라이언트(`cmd/agentos-desktop`을 보세요)
- 선택적 Docker 환경 이미지

소스는 저장소 루트에 있습니다. 이 저장소에는 설치 프로그램이 포함되지 않습니다.

```bash
make
```
모듈과 API는 아래 문서를 보세요.

## 스크린샷

![데스크톱, 어두운 테마](docs/screenshots/desktop-dark.png)

*데스크톱, 어두운 테마*

![환경 목록](docs/screenshots/desktop-envs.png)

*환경 목록*

![에이전트 대화 상자](docs/screenshots/desktop-agent-dialog.png)

*에이전트 대화 상자*

![파일 관리자](docs/screenshots/desktop-files.png)

*파일 관리자*

## 기능

- 환경, 에이전트, 로그, 성능, 파일용 데스크톱 클라이언트. 어두운 테마와 중국어 / 영어 UI.
- 여러 환경 제공자(Docker 데스크톱 이미지 포함)와 로컬 VM 지원. `docs/local-vms.md`를 보세요.
- 환경, 세션, 에이전트 연합을 위한 HTTP API. 문서는 `docs/`에 있습니다.
- Makefile 대상으로 데스크톱 앱과 CLI 구성 요소를 빌드합니다.

## 요구 사항

- Go 1.27+
- 데스크톱(`cmd/agentos-desktop` 참조)
- 선택적 Docker 환경 이미지

## 설치

소스는 저장소 루트에 있습니다. 이 저장소에는 설치 프로그램이 포함되지 않습니다.


## 기술 스택

- Go 1.27+
- 데스크톱 클라이언트(cmd/agentos-desktop을 보세요)
- 선택적 Docker 환경 이미지

## 기여

이슈와 풀 리퀘스트를 환영합니다. 자세한 내용은 [CONTRIBUTING.md](CONTRIBUTING.md)를 참고하세요. [SECURITY.md](SECURITY.md)가 있으면 그 안내에 따라 보안 문제를 비공개로 보고하고, 참여 시 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)를 지켜 주세요.

## 라이선스

이 저장소에는 LICENSE 파일이 없어 라이선스가 지정되지 않았습니다.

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

