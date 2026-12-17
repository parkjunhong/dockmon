# 프로젝트 아키텍처 · 디렉토리 구조 · 개발 규약

본 문서는 `github.com/parkjunhong/dockmon`의 디렉토리 구조, 패키지별 책임 경계, 단방향 의존성 규칙 및 코딩·품질 검증 규약을 정의합니다.

---

## 1. 전체 디렉토리 구조

```text
dockmon/
├── README.md                                 # 제품 개요, 기능, 옵션·단축키, 설치 및 사용 가이드
├── LICENSE                                   # Apache License 2.0
├── .gitignore                                # Go 표준 및 빌드 산출물(/bin, /dist) 제외
├── go.mod                                    # module github.com/parkjunhong/dockmon
├── go.sum
├── Makefile                                  # build, check, verify-static, bundle, verify-bundle, clean
├── .github/
│   └── workflows/
│       ├── ci.yml                            # 포맷·코딩 규칙·go vet·race 테스트·4타겟 정적 빌드 검증
│       └── release.yml                       # v* 태그 기반 4타겟 통합 번들(.tar.gz)·SHA256SUMS 릴리스
├── src/                                      # Go 소스 루트
│   ├── cmd/
│   │   └── dockmon/                          # CLI 엔트리포인트 (main.go, Long-Option 파서, 실행 모드 분기)
│   └── internal/                             # 내부 도메인·인프라·UI 패키지
│       ├── config/                           # 설정 스키마(GeneralConfig, ColumnSpec), config.json 원자적 저장·핫리로드
│       ├── docker/                           # Rootful/Rootless 감지, Docker Engine API(Unix 소켓), events, systemd/compose 역추적, ContainerRegistry, 이미지 Pull/Load/디렉토리 탐색
│       ├── network/                          # 브릿지 네트워크 모델·CRUD 검증·실행, /proc/net/dev RX/TX 트래픽 계측
│       ├── clipboard/                        # DOCKMON1 Write-Only 브릿지 서버/클라이언트, X11(xgb)/CLI/OSC 52, DA2(61/65), SSH ControlMaster 설정기
│       ├── terminal/                         # PTY(creack/pty), VT100/ANSI 에뮬레이터, BSP 트리(TermLeaf/TermSplit) 분할·드래그 도킹
│       ├── input/                            # 마우스 히트테스트·호버·드래그 상태 머신, 한글 2벌식→영문 단축키 정규화, 키 라우팅
│       ├── ui/                               # tcell/v2 TrueColor 테마 4종, LayoutEngine, 5패널 렌더러, 11종 모달(파일탐색기 포함), CopyBufferView
│       └── app/                              # 메인 이벤트 루프, 상태 관리, 액션 디스패처, 시그널 안전 종료
├── docs/                                     # 기술 문서 허브 (architecture, specs, design, guides, migration)
├── install/                                  # 배포 번들 동반 자산
│   ├── dockmon.completion                    # Bash Long-Option 자동완성 스크립트
│   └── dockmon.post-install                  # 로컬 호스트 PC용 SSH 클립보드 브릿지 후처리 스크립트
├── scripts/                                  # 외부 부트스트랩 설치 도구 (install-dockmon.sh)
└── man/                                      # Unix 매뉴얼 페이지 (man1/dockmon.1, man5/dockmon.conf.5)
```

---

## 2. 패키지 책임 경계 및 단방향 의존성 그래프

관심사 분리와 테스트 용이성을 보장하기 위해 아래와 같이 **엄격한 단방향 의존성(순환 참조 금지)** 을 유지합니다.

```mermaid
flowchart TD
    CMD["src/cmd/dockmon (CLI 진입점)"] --> APP["src/internal/app (이벤트 루프 · 액션 조율)"]
    CMD --> CLIP["src/internal/clipboard (브릿지 데몬 · --setup-ssh-bridge)"]
    CMD --> DOCKER["src/internal/docker (--once 비대화형 스냅샷)"]
    CMD --> CFG["src/internal/config (설정 로더)"]
    APP --> UI["src/internal/ui (tcell · 테마 · 레이아웃 · 패널 · 모달)"]
    APP --> INPUT["src/internal/input (마우스 · 한글 IME · 키 라우팅)"]
    APP --> TERM["src/internal/terminal (PTY · VT100 · BSP 워크스페이스)"]
    APP --> DOCKER
    APP --> NET["src/internal/network (브릿지 CRUD · RX/TX 계측)"]
    APP --> CLIP
    APP --> CFG
    UI --> CFG
    UI --> DOCKER
    UI --> NET
    UI --> TERM
    DOCKER --> NET
    DOCKER --> CFG
    CLIP --> CFG
```

### 패키지별 핵심 책임
- **`src/cmd/dockmon`**: Long Option 전용 CLI 파서, 시그널 컨텍스트, 실행 모드(`TUI` / `--once` / `--clipboard-bridge` / `--setup-ssh-bridge`) 분기, `-ldflags` 빌드 메타데이터(`Version`, `BuildDate`, `Commit`) 포맷.
- **`src/internal/config`**: 표준 라이브러리 전용(외부 의존성 0개). `~/.config/dockmon/config.json`의 원자적 저장(`0600`), 파일 락, mtime 기반 다중 인스턴스 핫리로드 담당.
- **`src/internal/docker`**: UI(`tcell`)를 import하지 않는 순수 백엔드 계층. Unix 소켓 기반 Docker Engine API(`containers`, `images`, `networks`, `events`, `logs`, `pull`, `load`, `tag`), Rootful/Rootless 소켓 감지, `systemd`/`docker compose` 역추적, `registry.json` 영속화, 로컬 디렉토리 탐색(`ListLocalDirEntries`) 제공.
- **`src/internal/network`**: `/proc/net/dev`(Rootless 시 `/proc/<pid>/net/dev`) 실시간 RX/TX 트래픽 계측 및 브릿지 네트워크 CIDR·라우팅 중첩 검증, 별칭·고정 IP 보존 재연결 플래너 제공.
- **`src/internal/terminal`**: `creack/pty` 프로세스 수명주기, 네이티브 VT100/ANSI 셀 그리드(TrueColor·전각 한글·대체 화면·스크롤백), BSP 이진 분할 트리 연산 담당.
- **`src/internal/clipboard`**: TUI와 독립 실행 가능한 Write-Only SSH 브릿지 데몬/클라이언트, 순수 Go X11(`xgb`) 셀렉션 소유권 유지, `DA2(61/65)` 판별, `~/.ssh/config` 무경고 `ControlMaster` 구성 담당.
- **`src/internal/input`**: 마우스 호버/드래그 상태 머신, 한글 2벌식 자모·전각 영숫자 단축키 정규화, 키 액션 변환 담당.
- **`src/internal/ui`**: 상태 변경(Docker API 호출/파일 저장)을 직접 수행하지 않고 순수 렌더링과 모달 입력 결과만 `src/internal/app`으로 반환.
- **`src/internal/app`**: 메인 이벤트 루프, 포커스/모달 라우팅, 비동기 Docker 액션·스트리밍 고루틴 생명주기 조율.

---

## 3. 코딩 · 보안 · 품질 규약

1. **CLI Long Option 전용**: 모든 CLI 옵션은 이중 하이픈(`--help`, `--version`, `--interval` 등)만 허용하며 단일 하이픈 Short Option은 거부합니다.
2. **명시적 에러 처리**: `_ = fn()` 형태의 에러 묵살을 금지하고, 모든 반환 에러를 처리하거나 진단 로그로 기록합니다.
3. **동시성 및 안전 종료**: 모든 백그라운드 고루틴은 `context.Context` 취소와 `sync.WaitGroup`으로 누수 없이 종료하며, `go test -race -count=1 ./...` 전 패키지 통과를 필수 품질 게이트로 유지합니다.
4. **외부 명령 및 파일 보안**:
   - 외부 명령 실행 시 `exec.CommandContext(ctx, bin, args...)`로 인자 슬라이스를 직접 전달합니다(`sh -c` 문자열 결합 금지).
   - `config.json`, `registry.json`, `~/.ssh/config`는 임시 파일(`0600`) 작성 후 원자적 `os.Rename`으로 교체합니다.
   - `sudo` 비밀번호는 `[]byte` 버퍼로 관리하며 전달 직후 즉시 0으로 덮어씁니다.
5. **순수 정적 바이너리(`CGO_ENABLED=0`)**: 모든 릴리스 바이너리는 동적 공유 라이브러리 의존성 0개(`ldd` 정적 링크 검증 통과)를 유지합니다.
6. **컴포넌트 경계 원칙**: `dockmon` 본체(`src/**`, `install/dockmon.completion`)는 외부 패키지 설치 도구에 종속되지 않으며, 부트스트랩 설치 스크립트(`scripts/install-dockmon.sh`)는 독립 외부 도구로 분리 유지합니다.
