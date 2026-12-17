# `dockmon` 기술 문서 허브

이 디렉토리는 **Go 단일 정적 바이너리 기반 Docker 모니터링·제어 TUI 도구 `dockmon`** 의 아키텍처, 기능 명세, 프로토콜 규격, UI/UX 설계 및 빌드·릴리스 가이드를 관리하는 공식 문서 저장소입니다.

> 사용자용 빠른 시작·설치 안내·파라미터 표·단축키 요약은 루트 [README.md](../README.md)를 참조해 주세요.

---

## 문서 디렉토리 구조

```text
docs/
├── README.md                                 # 현재 문서 (공식 기술 문서 인덱스)
├── architecture/
│   └── 01-architecture-and-structure.md      # 프로젝트 디렉토리 구조, 패키지 책임 및 단방향 의존성 규약
├── specs/
│   ├── 01-features-and-controls.md           # CLI 14종, 5패널, 11종 모달, 단축키 및 설정 스키마 명세
│   └── 02-clipboard-and-ssh-bridge.md        # Write-Only SSH 클립보드 브릿지(DOCKMON1), X11(xgb), DA2, ControlMaster 명세
├── design/
│   └── 01-ui-theme-and-layout.md             # 24-bit TrueColor 테마 4종, 5패널 레이아웃, 마우스·모달 UX 설계
├── guides/
│   └── 01-build-and-release.md               # 로컬 빌드·테스트, 정적 크로스 컴파일, 통합 번들(.tar.gz) 및 릴리스 가이드
└── migration/                                # [아카이브] 기존 Python v1.1.0 → Go v2.0 전환 이력 문서
    ├── README.md
    ├── 01-go-migration-analysis.md
    ├── 02-python-to-go-mapping.md
    ├── 03-feature-parity-checklist.md
    └── 04-development-roadmap.md
```

---

## 목적별 바로가기

- **프로젝트 구조·패키지 경계 파악**: [architecture/01-architecture-and-structure.md](architecture/01-architecture-and-structure.md)
- **전체 기능·CLI·모달·설정 스키마 확인**: [specs/01-features-and-controls.md](specs/01-features-and-controls.md)
- **원격 SSH 클립보드 브릿지·DA2 프로토콜 확인**: [specs/02-clipboard-and-ssh-bridge.md](specs/02-clipboard-and-ssh-bridge.md)
- **TrueColor 테마·레이아웃·마우스 인터랙션 규격**: [design/01-ui-theme-and-layout.md](design/01-ui-theme-and-layout.md)
- **빌드·품질 검증·크로스 컴파일·GitHub Releases 절차**: [guides/01-build-and-release.md](guides/01-build-and-release.md)
- **과거 Python → Go 전환 이력 참고**: [migration/README.md](migration/README.md)

---

## 문서 관리 원칙

- 모든 기술 문서는 **한국어**로 작성하며, 다이어그램은 Mermaid(`flowchart`, `sequenceDiagram`, `stateDiagram-v2`) 표준 문법을 사용합니다.
- 새로운 기능 추가, CLI 옵션·단축키 변경, 프로토콜 수정 시 관련 `docs/specs/` 및 루트 [README.md](../README.md), [man/man1/dockmon.1](../man/man1/dockmon.1)을 함께 동기화합니다.
