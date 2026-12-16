# Go 프로젝트 디렉토리 구조 및 개발·문서 규약

본 문서는 `github.com/parkjunhong/dockmon` (`Go v2.0`)의 표준 디렉토리 구조, 패키지 책임 경계, 의존성 방향 규칙, 문서 체계 및 품질 검증 규약을 정의합니다.

---

## 1. 전체 디렉토리 구조

```text
dockmon/
├── README.md                                 # 프로젝트 개요, 설치·빌드 안내, 문서 진입점
├── LICENSE                                   # Apache License 2.0
├── .gitignore                                # Go 표준 및 빌드 산출물(/dist, /bin) 제외
├── go.mod                                    # module github.com/parkjunhong/dockmon (루트 유지)
├── go.sum
├── Makefile                                  # build, test, race, vet, cross-build, bundle, verify-bundle
├── .github/
│   └── workflows/                            # CI(vet/race/static) 및 태그 릴리스 통합 번들(.tar.gz)
├── src/                                      # Go 개발 소스 루트
│   ├── cmd/
│   │   └── dockmon/                          # CLI 엔트리포인트 (main.go, Long-Option 파서, --once/--clipboard-bridge 분기)
│   └── internal/                             # 내부 도메인·인프라·UI 패키지 (외부 import 차단)
│       ├── config/                           # 설정 스키마(GeneralConfig, ColumnSpec), config.json 원자적 저장/핫리로드
│       ├── docker/                           # Rootful/Rootless 감지, Docker Engine API(Unix 소켓), events 스트림, systemd/compose 역추적, ContainerRegistry
│       ├── network/                          # 브릿지 네트워크 모델/CRUD 검증/실행, /proc/net/dev RX/TX 트래픽 계측
│       ├── clipboard/                        # DOCKMON1 Write-Only 브릿지 서버/클라이언트, X11(xgb)/CLI/OSC 52, DA2(61/65), SSH ControlMaster 설정기
│       ├── terminal/                         # PTY(creack/pty), VT100/ANSI 에뮬레이터, BSP 트리(TermLeaf/TermSplit) 분할·드래그 도킹
│       ├── input/                            # 마우스 히트테스트/호버/드래그 상태 머신, 한글 2벌식→영문 단축키 매핑, 키 라우팅
│       ├── ui/                               # tcell 스크린 추상화, TrueColor 테마, LayoutEngine, 5패널 렌더러, 10종 모달, CopyBufferView
│       └── app/                              # 메인 이벤트 루프, 상태 스토어, 액션 디스패처, 시그널 안전 종료
├── docs/                                     # 설계·아키텍처·명세·디자인·가이드 문서 허브
│   ├── README.md                             # 문서 인덱스 및 새 대화방 착수 가이드
│   ├── architecture/                         # 기술 의사결정(ADR 성격), 구조 설계, Python→Go 매핑
│   ├── specs/                                # 기능 패리티 명세, 프로토콜·인터페이스 명세
│   ├── design/                               # UI 테마, 레이아웃, 인터랙션 UX 설계
│   └── guides/                               # 개발 로드맵, 테스트, 크로스 빌드·릴리스·sciectl 연계 가이드
├── install/                                  # 배포 번들 포함 설치 동반 자산
│   ├── dockmon.completion                    # Bash 자동완성 스크립트
│   └── dockmon.post-install                  # sciectl 훅 규격 준수 호스트 SSH 클립보드 브릿지 구성 스크립트
├── scripts/                                  # 도구 스크립트 (install-dockmon.sh: sciectl 기반 부트스트랩 설치)
└── man/                                      # Unix 매뉴얼 페이지 (man1/dockmon.1, man5/dockmon.conf.5)
```

---

## 2. 패키지 책임 경계 및 단방향 의존성 그래프

기존 Python `TuiApp` (3,655줄)처럼 모든 관심사가 한 클래스에 몰리는 현상을 방지하기 위해, 아래와 같이 **엄격한 단방향 의존성(순환 참조 금지)** 을 유지합니다.

```mermaid
flowchart TD
    CMD["src/cmd/dockmon (CLI 진입점)"] --> APP["src/internal/app (이벤트 루프 · 액션 조율)"]
    CMD --> CLIP["src/internal/clipboard (브릿지 데몬 · --setup-ssh-bridge)"]
    CMD --> DOCKER["src/internal/docker (--once 비대화형 조회)"]
    APP --> UI["src/internal/ui (tcell · 테마 · 레이아웃 · 패널 · 모달)"]
    APP --> INPUT["src/internal/input (마우스 · 한글 IME · 키 라우팅)"]
    APP --> TERM["src/internal/terminal (PTY · VT100 · BSP 워크스페이스)"]
    APP --> DOCKER
    APP --> NET["src/internal/network (브릿지 CRUD · RX/TX 계측)"]
    APP --> CLIP
    APP --> CFG["src/internal/config (config.json · 핫리로드)"]
    UI --> CFG
    UI --> TERM
    DOCKER --> NET
    DOCKER --> CFG
    CLIP --> CFG
```

### 패키지별 세부 책임 및 크기 가이드라인
- **단일 파일 권장 상한**: 가급적 파일당 **300 ~ 600줄** 이내로 유지하고, 역할이 커지면 동일 패키지 내 파일로 분리합니다(예: `internal/ui/panel_containers.go`, `internal/ui/panel_images.go`, `internal/ui/modal_logs.go`).
- **`internal/config`**: 외부 패키지 의존성 0개(표준 라이브러리 전용). 기존 Python `v1.1.0`의 `~/.config/dockmon/config.json` 및 `registry.json` 포맷을 100% 하위 호환으로 읽고 씁니다.
- **`internal/docker`**: UI(`tcell`)를 절대 import하지 않으며, 순수 데이터 모델(`Snapshot`, `ContainerRecord`, `ImageRecord`, `LaunchInfo`)과 `context.Context` 기반 스트림/액션 API만 노출합니다.
- **`internal/terminal`**: PTY 수명주기와 VT100 셀 그리드, BSP 트리 연산만 담당하며, 렌더링 시 `ui`가 읽을 수 있는 불변 셀 인터페이스만 제공합니다.
- **`internal/clipboard`**: TUI와 독립적으로 실행 가능해야 합니다(`dockmon --clipboard-bridge`, `dockmon --setup-ssh-bridge` 모드).
- **`internal/ui`**: 상태 변경(Docker 실행/파일 저장)을 직접 수행하지 않고, 순수 렌더링과 모달 입력 결과(이벤트/콜백 값)만 `internal/app`에 반환합니다.

---

## 3. 코딩 · 인터페이스 · 품질 규약

1. **CLI Long Option 전용 (엄격 준수)**:
   - 모든 CLI 플래그는 이중 하이픈 **Long Option**(`--help`, `--version`, `--interval`, `--once`, `--clipboard-bridge` 등)만 허용합니다.
   - 단일 하이픈 Short Option(`-h`, `-v`, `-i` 등)은 일절 등록하지 않습니다.
2. **동시성 및 안전 종료**:
   - 모든 고루틴은 `context.Context` 취소를 통해 누수 없이 종료되어야 합니다.
   - 테스트 시 `go test -race ./...` 통과를 필수 품질 게이트로 삼습니다.
3. **외부 명령 호출 보안**:
   - `exec.CommandContext(ctx, bin, args...)` 형태로 인자 슬라이스만 전달하며, `sh -c` 문자열 결합(쉘 인젝션 위험)을 금지합니다.
   - 설정 파일(`~/.ssh/config`, `config.json`)은 임시 파일(`0600`) 작성 후 원자적 `os.Rename`으로 교체합니다.
4. **버전 및 메타데이터 관리**:
   - 빌드 시 `-ldflags "-X main.Version=... -X main.BuildDate=... -X main.Commit=..."`로 버전을 주입하고, 상단 헤더 및 `--version` 출력에 일관 표시합니다.

---

## 4. 문서 관리 구조 및 운영 규칙

| 디렉토리 | 용도 | 작성/갱신 시점 |
|---|---|---|
| `docs/architecture/` | 기술 스택 결정, 패키지 경계, 구조 변경 기록 | 구조적 변경 또는 핵심 라이브러리 도입/교체 시 |
| `docs/specs/` | 기능 명세, 프로토콜 규격, 패리티 체크리스트 | 기능 추가·옵션 변경·프로토콜 수정 시 필수 동기화 |
| `docs/design/` | 색상 테마, 레이아웃 규칙, 마우스·모달 UX 명세 | UI/UX 변경 시 |
| `docs/guides/` | 개발 로드맵, 빌드·테스트·릴리스·`sciectl` 운영 절차 | 마일스톤 완료 또는 배포 파이프라인 변경 시 |

- 모든 문서는 **한국어**로 작성하며, Mermaid 다이어그램은 `flowchart` / `sequenceDiagram` / `stateDiagram-v2` 표준 문법을 사용합니다.
- 새 기능 PR 시 관련 `docs/specs/` 체크리스트 항목을 함께 갱신하여 문서와 코드의 괴리를 방지합니다.
