# Go 전환 심층 기술 분석 보고서 (`Python v1.1.0` → `Go v2.0`)

본 문서는 `dockmon`이 Python 3 표준 라이브러리 단일 스크립트(`v1.1.0`, `12,670줄`)로 고도화된 이후 제기된 핵심 기술 의사결정 질문 3가지를 실측 데이터와 아키텍처 관점에서 심층 정리한 문서입니다.

1. **현행 Python 12,670줄 단일 파일의 성능 및 구조적 한계 진단**
2. **Go 전환 시 설치 대상 서버(작업 서버)에 추가 작업이 필요한지 여부**
3. **Go 전환 시 Python 대비 UI 시인성·디자인 및 런타임 성능 향상 범위**

---

## 1. 현행 Python `v1.1.0 (2026.12.15.3)` 프로파일링 및 전환 배경

### 1.1 실측 규모 및 시작 지연 (2026-12-15 측정, Ubuntu 24.04 / Python 3.12)
- **파일 규모**: `12,670줄` (`514.6 KB`), 최상위 클래스 `43개`, 최상위 함수 `110개`
- **주요 대형 클래스**:
  - `TuiApp`: `3,655줄` (전체의 29%, 이벤트 루프·키/마우스·모달·액션 결합)
  - `PanelRenderer`: `610줄`
  - `MiniTerminalEmulator`: `566줄` (순수 Python 문자 단위 VT100 파서)
  - `CommandStreamModal`: `448줄`, `EmbeddedTerminalPane`: `417줄`, `TerminalWorkspace`: `402줄`
- **AST 파싱 + 바이트코드 컴파일**: `179.0 ms` (AST 파싱 `108.1 ms`, 컴파일 `70.9 ms`)
- **실제 실행 지연 (`dockmon --version`)**: `126 ~ 156 ms`

### 1.2 코드가 12,000줄 이상으로 커진 구조적 이유
`shellscripts` 저장소의 **외부 패키지 무의존(Stdlib-only)** 원칙을 지키기 위해, 통상 라이브러리로 위임할 인프라 계층 약 **65%** 를 직접 구현했습니다.
- **내부 터미널 인프라** (~1,400줄): VT100/ANSI 에뮬레이터 + PTY + BSP 분할/드래그 도킹
- **자체 `curses` UI 프레임워크** (~6,500줄): 테이블 정렬·횡스크롤·10종 모달·마우스 히트테스트/호버/드래그·한글 2벌식 IME·유니코드 폭 계산
- **Docker/systemd/네트워크/클립보드 브릿지** (~3,500줄)

### 1.3 근본 한계 진단
- **파일 라인 수 자체보다 "런타임 핫패스 + 유지보수 복잡도"** 가 문제입니다.
  - 순수 Python 문자 루프 기반 VT100 파서는 대용량 로그 고속 스트림(`cat`, `docker logs -f`)에서 CPU 스파이크 발생 가능.
  - 매 `1~2초`마다 `docker ps`/`inspect`/`images`/`network inspect` CLI 프로세스를 반복 포크(`fork+exec`).
  - `curses` 8/16색 팔레트 제약과 수동 좌표 계산으로 인해 시각적 세련미 및 테마 확장성에 한계.
  - 동적 타이핑 + 12,670줄 단일 파일 구조로 인해 기능 확장 시 회귀 테스트 비용 증가.

---

## 2. 질문 1 심층 답변: Go 개발 시 설치 대상 서버에 추가 작업이 필요한가?

### 결론: **대상 서버(작업 서버)에는 추가 설치나 사전 작업이 전혀 필요 없습니다 (Zero Runtime Dependency).**

### 2.1 대상 서버 측 무의존 실행 원리 (`CGO_ENABLED=0`)
- Go 컴파일러에 `CGO_ENABLED=0` 옵션을 적용해 빌드하면, C 표준 라이브러리(`glibc` / `musl`)를 포함한 **모든 외부 공유 라이브러리(`.so`) 의존성이 0개인 100% 순수 정적 단일 바이너리(Single Static Binary)** 1개 파일(`dockmon`)이 생성됩니다.
- 대상 서버에 **Go, Python, pip, venv, 시스템 공유 라이브러리 등이 아무것도 설치되어 있지 않아도** 바이너리 1개 복사 + 실행 권한(`chmod +x`) 부여만으로 즉시 실행됩니다.
- `glibc` 버전 불일치 오류(`GLIBC_2.34 not found` 등)가 원천 발생하지 않으므로, **RHEL 7 / CentOS 7 / Ubuntu 18.04 같은 구버전 LTS부터 Ubuntu 24.04 / Rocky Linux 9·10 / Alpine Linux까지 동일한 `linux/amd64` 단일 바이너리 1개**로 모두 호환됩니다.
- 인터넷이 차단된 **폐쇄망 서버**에서도 Python 버전 차이(3.6 vs 3.8 vs 3.12)나 누락 모듈 걱정 없이 미리 받아 둔 바이너리 1개만 SCP/USB로 복사하면 즉시 실행되므로, 오히려 Python보다 배포 안정성이 높습니다.

### 2.2 기능 자체의 전제 조건 (언어와 무관한 기존 동일 항목)
1. **Docker 소켓 접근 권한**: `docker` 그룹 소속 또는 `sudo` 인증 (Rootful/Rootless Docker 자동 감지는 v1.1.0과 동일).
2. **SSH 원격 클립보드 브릿지 설정**: 대상 서버가 아닌 **접속하는 로컬 호스트 PC**에서 1회 수행(`dockmon --setup-ssh-bridge` 또는 `scripts/host-clipboard-setup.sh`).
   - **Go 전환의 추가 이점**: Go로 호스트 브릿지를 구현하면 순수 Go X11 클라이언트(`github.com/jezek/xgb`)를 바이너리 내부에 포함할 수 있어, Ubuntu 24.04(`xclip`/`wl-copy` 미설치 기본 환경)에서도 **별도 Python/GTK3 서브프로세스를 매번 생성하지 않고 단일 상주 데몬(~10MB 고정)으로 XWayland 클립보드를 직접 갱신**할 수 있습니다(v1.1.0에서 겪었던 헬퍼 프로세스 누적 누수를 아키텍처 차원에서 원천 제거).

### 2.3 대신 "개발·배포(빌드) 측"에서 달라지는 점
대상 서버가 완전히 단순해지는 대신, 개발·배포 파이프라인 측에서는 아래 3가지를 구성합니다.

| 구분 | Python (`shellscripts`) | Go (`parkjunhong/dockmon`) |
|---|---|---|
| **타겟 빌드** | 불필요 (소스 1파일이 모든 아키텍처 실행) | OS·CPU별 크로스 컴파일 필요 (`linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`) — Go 기본 내장 크로스 빌드로 1~2분 내 자동화 가능 |
| **배포 저장소** | `shellscripts` Git 본문에 텍스트 파일 직접 커밋 | 전용 GitHub 저장소 + **GitHub Actions → GitHub Releases** 바이너리 첨부 (바이너리 ~8~15MB를 Git 이력에 직접 넣지 않음) |
| **`sciectl` 연계** | `raw.githubusercontent.com`에서 스크립트 직접 다운로드 | `sciectl`이 서버의 `uname -s`/`uname -m`을 판별해 GitHub Releases 최신 바이너리 및 체크섬(`SHA256SUMS`)을 자동 다운로드·검증·설치 |

---

## 3. 질문 2 심층 답변: Go 전환 시 UI 시인성·디자인 및 성능이 향상되는가?

### 결론: **성능은 압도적으로 향상되며, UI 시인성·디자인 역시 Python `curses` 대비 체감될 만큼 크게 업그레이드됩니다.**

### 3.1 UI 시인성 및 디자인 향상 요소

터미널 에뮬레이터의 문자 격자(Cell Grid)라는 물리적 기반은 동일하지만, 구형 `curses` 제약을 벗어남으로써 실무 도구(`lazygit`, `k9s`, `btop` 수준)의 완성도를 확보할 수 있습니다.

1. **24-bit TrueColor (1,670만 색) 기반 현대적 테마**
   - 현행 Python `curses`는 기본 8/16색 원색(Cyan/Yellow/Red) 위주라 시각적 계층 구분이 거칠고 장시간 사용 시 눈의 피로도가 높습니다.
   - Go(`tcell` + `Lip Gloss` + `termenv`)는 **TrueColor RGB**를 기본 지원해 *Tokyo Night / Catppuccin / Nord* 같은 부드러운 다크 팔레트, 활성/비활성 패널 명암 대비, 세련된 상태 배지(Pill), 미세한 경계선 톤 조절을 구현할 수 있습니다.
   - 구형 16색/256색 SSH 터미널 접속 시에는 자동으로 색상을 근사 다운그레이드해 가독성을 유지합니다.
2. **선언적 박스 모델 및 정갈한 타이포그래피**
   - 둥근 모서리(`╭─╮╰─╯`), 이중선, 패딩, 정렬, 말줄임 처리를 좌표 수동 계산 대신 선언적 스타일(`Lip Gloss`)로 표현하여 모달·테이블·헤더·상태바의 정렬 품질이 일관됩니다.
3. **깜빡임·찢어짐 없는(Flicker-free) 셀 차분 렌더링 + Synchronized Output (`DEC 2026`)**
   - 이전 프레임과 **변경된 셀만 diff 추출하여 단일 `write()` 호출로 플러시**하며, 최신 터미널의 Synchronized Output(`\x1b[?2026h ... \x1b[?2026l`)을 지원합니다.
   - 마우스 드래그 리사이즈, 고속 로그 팔로우, 내부 터미널 동시 출력 시 화면 깜빡임과 찢어짐(Tearing)이 사라집니다.
4. **한글·이모지·특수문자 폭 계산 정밀도 (`rivo/uniseg`)**
   - Unicode UAX #29 그래핌 클러스터 표준 기반으로 한글 전각, 결합 문자, 아이콘(`✦` 등)의 셀 폭 오차를 최소화해 좁은 터미널에서도 우측 테두리 밀림을 방지합니다.
5. **다중 테마 프리셋 즉시 지원**
   - 스타일 팔레트가 렌더링 로직과 분리되므로 `F3/o` 설정에서 **다크 / 라이트 / 하이콘트라스트 / 클래식 16색** 테마 전환을 손쉽게 제공할 수 있습니다.

### 3.2 런타임 성능 향상 요소 (정량 비교)

| 성능 지표 | 현행 Python `v1.1.0` | 목표 Go `v2.0` | 개선 메커니즘 |
|---|---|---|---|
| **시작 속도** | ~126 ~ 156 ms | **~10 ~ 20 ms** (8~10배↑) | 네이티브 기계어 실행 (AST 파싱·컴파일 0ms) |
| **Docker 상태 반영** | `1.0 ~ 2.0s` 주기 `docker` CLI 다중 포크 | **수 ms 실시간 푸시** + 백그라운드 경량 동기화 | `/var/run/docker.sock` Unix 소켓 직접 HTTP/JSON + **`docker events` 스트림** |
| **평시 CPU 사용률** | 1 ~ 3% (CLI 포크 + 전체 재렌더) | **< 0.5%** | CLI 프로세스 포크 제거 + 변경 시에만 셀 차분 렌더 |
| **내부 터미널 고속 출력** | 대용량 출력 시 프레임 드랍 가능 | **60 FPS 안정 유지** | 컴파일된 네이티브 VT100 파서 + Ring Buffer |
| **메모리 사용량 (RSS)** | 본체 ~35MB + 호스트 헬퍼 ~20MB | **본체 ~15 ~ 25MB 고정** (헬퍼 0개) | GC 기반 저메모리 구조 + 순수 Go X11 브릿지 |
| **동시성 안정성** | GIL + 수동 스레드 락 | **고루틴 + 채널 + `go test -race`** | 컴파일 타임 타입 검증 + 공식 레이스 디텍터 검증 |

---

## 4. Go 핵심 기술 스택 및 라이브러리 선정 전략

`dockmon`은 단순 목록형 TUI가 아니라 **정밀 마우스 드래그/호버/커서 변경 + BSP 분할 내부 터미널 + 반투명 드롭 프리뷰**까지 지원하는 복합 UI이므로, 아키텍처에 맞는 라이브러리 조합 선정이 핵심입니다.

### 4.1 TUI 렌더링 엔진 비교: `tcell` 중심 vs `Bubble Tea`
- **`gdamore/tcell/v2` (권장 핵심 백엔드) + `charmbracelet/lipgloss` (스타일링 보조)**:
  - **선정 이유**: 셀 `(x, y)` 단위 직접 좌표 제어, 정밀 마우스 모션(`EnableMouse(MouseMotionEvents)`), 커스텀 셀 버퍼 오버레이(반투명 드롭 프리뷰·패널 영역 한정 `Ctrl+드래그` 반전 하이라이트·내부 터미널 셀 직접 합성)에 최적화되어 있습니다.
  - `Bubble Tea`의 문자열 기반 `View() string` 합성 방식은 BSP 분할 내부 터미널과 다중 레이어 마우스 히트테스트/오버레이를 겹칠 때 오히려 ANSI 문자열 재파싱 비용과 좌표 불일치가 발생하기 쉽습니다.
  - 반면 **`tcell` 셀 버퍼 + `Lip Gloss` 색상/테마/박스 스타일 유틸리티** 조합은 현행 `dockmon`의 정밀한 마우스·BSP·오버레이 UX를 100% 이상으로 구현하면서도 깜빡임 없는 초고속 diff 렌더링을 보장합니다.

### 4.2 영역별 권장 Go 패키지 목록 (모두 `CGO_ENABLED=0` 순수 Go 호환)

| 영역 | 권장 패키지 | 역할 및 선정 사유 |
|---|---|---|
| **TUI 화면·입력** | `github.com/gdamore/tcell/v2` | 크로스플랫폼 터미널 제어, TrueColor, 마우스 모션·드래그, 셀 차분 렌더 |
| **스타일·유니코드 폭** | `github.com/rivo/uniseg`, `github.com/mattn/go-runewidth` | 한글 전각·이모지·그래핌 클러스터 정밀 셀 폭 계산 |
| **Docker 연동** | `github.com/docker/docker/client` (또는 경량 stdlib `net/http` over Unix socket) | Rootful/Rootless Unix 소켓 직접 API 호출 + `Events()` 실시간 스트림 + `ContainerLogs()` 스트리밍 |
| **내부 터미널 PTY** | `github.com/creack/pty` | Linux/macOS PTY 생성 및 `TIOCSWINSZ` 실시간 리사이즈 |
| **VT100/ANSI 파서** | `github.com/hinshun/vt10x` (또는 자체 확장 VT100 파서) | 순수 Go VT100 에뮬레이터, `vim`/`htop`/256색/TrueColor/대체 화면 버퍼 지원 |
| **호스트 X11 클립보드** | `github.com/jezek/xgb` (+ `wl-copy`/`xclip`/`pbcopy` CLI 우선 폴백) | `CGO_ENABLED=0` 순수 Go X11 프로토콜로 XWayland 클립보드 직접 제어 (헬퍼 프로세스 0개) |
| **CLI 파싱** | `github.com/spf13/pflag` 또는 표준 `os.Args` 커스텀 파서 | **Long Option 전용**(`--help` 허용, Short Option `-h` 원천 차단) 규격 엄격 준수 |

---

## 5. 전환 시 유의사항 (리스크 및 대응)

1. **초기 패리티 이식 비용**: Python `v1.1.0`에 축적된 세밀한 운영 노하우(systemd 래퍼 스크립트·drop-in 역추적, `docker compose` 영속 레지스트리, 한글 2벌식 매핑, `DA2 61/65` 판별, `ControlMaster + Match !exec`)가 누락되지 않도록 [01-feature-parity-checklist.md](../specs/01-feature-parity-checklist.md) 와 [02-clipboard-and-ssh-bridge.md](../specs/02-clipboard-and-ssh-bridge.md) 를 기준으로 단계별 검증을 수행합니다.
2. **Docker SDK 바이너리 크기 관리**: 공식 `docker/docker/client`는 의존성이 커서 바이너리가 20MB+로 커질 수 있습니다. 필요한 엔드포인트가 제한적(`/containers/json`, `/containers/{id}/json`, `/images/json`, `/networks`, `/events`, `/containers/{id}/logs` 등 15개 내외)이므로 **Go 표준 `net/http` + Unix 도메인 소켓 경량 클라이언트**를 직접 구현하면 바이너리 크기를 **6~10MB 수준**으로 유지하면서 의존성 취약점(CVE) 표면적까지 최소화할 수 있습니다.
3. **VT100 `vim`/마우스/대체 화면 호환성**: Python v1.1.0에서 해결한 `TERM=xterm-256color`, 대체 화면 버퍼(`?1049h`/`?1049l`), `ESC[2J` 클리어, `Ctrl+]`/`F4`/`F6`/`F7`/`F8`/`Shift+Alt+방향키` 최우선 가로채기, `exit` 시 즉시 패인 닫기 규칙을 Go `internal/terminal` 테스트 스위트로 의무 검증합니다.
