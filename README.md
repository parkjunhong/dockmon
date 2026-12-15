# dockmon (Go v2.0)

> **Docker 컨테이너 · 이미지 · 브릿지 네트워크 실시간 모니터링/제어 + BSP 분할 내부 터미널 TUI 도구**

`dockmon`은 기존 Python 단일 스크립트(`v1.1.0`, `shellscripts/docker/dockmon`)에서 실전 검증된 UX와 운영 기능을 계승하고, **Go 단일 정적 바이너리(`CGO_ENABLED=0`) · Docker Engine API 직접 연동 · 24-bit TrueColor TUI · 네이티브 VT100 내부 터미널**로 전면 고도화하는 차세대 프로젝트입니다.

---

## 핵심 목표 (v2.0)

- **대상 서버 추가 설치 0건**: `CGO_ENABLED=0` 순수 정적 단일 바이너리로 RHEL 7 ~ Rocky 10, Ubuntu 18.04 ~ 24.04+, Alpine, macOS 및 폐쇄망 서버에서 런타임·라이브러리 의존성 없이 즉시 실행
- **압도적 런타임 성능**: 시작 ~15ms, Docker Unix 소켓 + `docker events` 실시간 푸시(CLI 포크 제거), 네이티브 VT100 파서 60 FPS 내부 터미널
- **TrueColor 모던 TUI**: 24-bit RGB 테마(Tokyo Night / Catppuccin / 16-color 폴백), 셀 단위 차분 렌더링 & Synchronized Output(`DEC 2026`)
- **Python v1.1.0 (2026.12.15.3) 100% 기능 패리티**: Rootful/Rootless + systemd/compose 자동 감지, 5패널 레이아웃, BSP 분할 터미널·드래그 도킹, 한글 2벌식 단축키, Write-Only SSH 클립보드 브릿지(`DOCKMON1` + `ControlMaster`)

---

## 프로젝트 문서 허브

새 대화방이나 개발 착수 시 **[docs/README.md](docs/README.md)** 부터 순서대로 확인해 주세요.

| 분류 | 문서 | 설명 |
|---|---|---|
| **진입점** | [docs/README.md](docs/README.md) | 문서 전체 인덱스 및 새 대화방 개발 착수(Handover) 가이드 |
| **아키텍처** | [docs/architecture/01-go-migration-analysis.md](docs/architecture/01-go-migration-analysis.md) | Go 전환 심층 기술 분석 (대상 서버 무의존 배포, UI 시인성·디자인·성능 향상, 라이브러리 선정) |
| **아키텍처** | [docs/architecture/02-project-structure.md](docs/architecture/02-project-structure.md) | 디렉토리·패키지 구조, 단방향 의존성 규칙, 개발·문서 규약 |
| **아키텍처** | [docs/architecture/03-python-to-go-mapping.md](docs/architecture/03-python-to-go-mapping.md) | Python `v1.1.0` (12,670줄, 43개 클래스) → Go 패키지 1:1 이관 매핑표 |
| **기능 명세** | [docs/specs/01-feature-parity-checklist.md](docs/specs/01-feature-parity-checklist.md) | v1.1.0 전체 패널·단축키·마우스·모달·CLI·설정 100% 패리티 체크리스트 |
| **기능 명세** | [docs/specs/02-clipboard-and-ssh-bridge.md](docs/specs/02-clipboard-and-ssh-bridge.md) | `DOCKMON1` 프로토콜, `ControlMaster`+`Match !exec`, `DA2(61/65)`, `systemd --user` 명세 |
| **UI 설계** | [docs/design/01-ui-theme-and-layout.md](docs/design/01-ui-theme-and-layout.md) | 24-bit TrueColor 테마 팔레트, 5패널 레이아웃, 호버·드래그·모달 UX 설계 |
| **개발 가이드** | [docs/guides/01-development-roadmap.md](docs/guides/01-development-roadmap.md) | Phase 0 ~ Phase 6 단계별 개발 로드맵 및 검증 기준 |
| **배포 가이드** | [docs/guides/02-release-and-sciectl.md](docs/guides/02-release-and-sciectl.md) | GitHub Actions 크로스 빌드·Releases 자동화 및 `sciectl` 연계 전략 |

---

## 라이선스 및 제작자

- **Author**: `parkjunhong77@gmail.com`
- **License**: Apache License 2.0 ([LICENSE](LICENSE))
- **레거시 Python v1.1.0 원본**: `github.com/parkjunhong/shellscripts` (`docker/dockmon`)
