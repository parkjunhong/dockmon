# 🐳 dockmon

터미널 분할 환경(Terminator, tmux 등)에서 상시 실행해 두고 **Rootful 및 Rootless Docker** 환경의 컨테이너, 이미지, 브릿지 네트워크 상태와 실시간 `RX / TX` 트래픽을 직관적으로 모니터링·제어할 수 있는 **Go 단일 정적 바이너리(`CGO_ENABLED=0`) 24-bit TrueColor TUI 도구**입니다.

---

## ✨ 주요 특징

1. **Zero-Dependency 단일 정적 바이너리 (`CGO_ENABLED=0`)**
   * 외부 공유 라이브러리(`.so`)나 런타임 의존성이 전혀 없는 단일 실행 파일로 빌드됩니다(`linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`).
   * 인터넷이 차단된 폐쇄망 서버나 구버전 LTS(Ubuntu 18.04+, Rocky/RHEL 7~10, Alpine)에서도 바이너리 1개 복사만으로 즉시 실행됩니다.
2. **Rootful / Rootless Docker 자동 감지 및 Docker Engine API 직접 연동**
   * `DOCKER_HOST` 및 소켓(`/var/run/docker.sock`, `$XDG_RUNTIME_DIR/docker.sock`), `/info`의 `SecurityOptions`를 검사하여 실행 모드를 자동 판별합니다.
   * Docker Engine API Unix 소켓 직접 통신과 `/events` 실시간 푸시 구독으로 빠르고 저부하로 상태를 반영하며, Docker 데몬 중지·재시작 시에도 크래시 없이 오류 상태를 표시하고 자동 재연결합니다.
   * Rootful은 `/proc/net/dev`, Rootless는 `dockerd-rootless/child_pid` 기준 `/proc/<pid>/net/dev`를 직접 읽어 브릿지별 실시간 `↓RX ↑TX` 트래픽(`B/KB/MB/GB/TB/PB` 자동 변환)을 계측합니다.
3. **5-패널 24-bit TrueColor TUI 대시보드 및 4종 테마**
   * 상단 `[1] CONTAINERS` / `[2] IMAGES` 탭 전환, 하단 좌측 `[3] BRIDGE NETWORKS`, 하단 우측 `[4] NETWORK DETAIL`(선택 브릿지 상세 및 연결 컨테이너 IPv4/MAC), 우측 분할 `[5] TERMINAL`을 한 화면에 제공합니다.
   * `F3`/`o` 일반 설정에서 **`tokyo-night`**(기본), **`catppuccin-mocha`**, **`high-contrast`**, **`classic`**(16색 호환) 4종 시맨틱 테마를 실시간 전환·저장할 수 있습니다.
4. **컬럼 폭 최적화, `htop` 스타일 컬럼 설정 및 다중 인스턴스 실시간 동기화**
   * 고정형 컬럼에 상한 폭을 적용하고 여분 폭을 가변 핵심 컬럼(`IMAGE`, `PORTS`, `NAMES`, `MOUNTS`, `REPOSITORY`)에 집중 배분하는 Water-filling 엔진과 `@sha256:...` 꼬리 생략(Inspect에서는 원문 유지)으로 가독성을 높였습니다.
   * `F2` 또는 `c` 키로 `[1]`, `[2]`, `[3]` 테이블의 컬럼 표시 여부와 순서를 편집(마우스 좌/우클릭 지원)하고 `~/.config/dockmon/config.json`에 원자적 저장(`0600`)하며, 동일 서버의 다중 `dockmon` 인스턴스 간 `config.json`·`registry.json` 변경 사항을 실시간 동기화합니다.
5. **실시간 리소스 제어, `down` 상태 영속 관리, 파일탐색기형 이미지 등록 및 로그+터미널 병행 작업**
   * **`[1] CONTAINERS` 제어 및 자동 재연결 실시간 로그**: `systemd`(system/user 유닛·래퍼 스크립트·drop-in·실시간 `systemctl is-active` 대조) / `docker compose` / `docker` 실행 방식을 자동 감지하며, `down` 상태를 `~/.config/dockmon/registry.json`에 영속 관리합니다. `systemd` 관리자 권한은 인-TUI 마스킹 `sudo` 비밀번호 모달로 안전하게 인증합니다. `[L/l]` ANSI 컬러 실시간 로그는 재시작/재생성 시 자동 재연결되며, **좌측 로그 창을 열어 둔 채 우측 `[5]` 내부 터미널로 포커스를 전환해 명령을 병행 실행**할 수 있습니다.
   * **`[2] IMAGES` 트리 시각화, 원격 Pull 및 로컬 파일탐색기 Load**: 동일 Repository의 다중 태그를 계층형 트리로 시각화(`t` 토글, `Space` 접기/펼치기, `Enter` 그룹 Inspect)합니다.
     * `[P/p]` **Pull**: 중간 커서 편집, `docker pull ` 접두어 자동 제거, 중복·`:sha256-...` OCI 메타데이터 태그 경고, 실시간 레이어 진행률 바 및 실패 시 더미 이미지 자동 정리를 지원합니다.
     * `[L/l]` **로컬 아카이브 Load (TUI 파일탐색기)**: 로컬 `.tar`/`.tar.gz`/`.tgz`/`.tar.xz`/`.tar.bz2`/`.tar.zst`/`.oci` 아카이브를 직관적인 파일탐색기(`[↑/↓]`, `[Enter]`, `[Backspace]` 상위 이동 및 직전 폴더 커서 복원, `[.]` 숨김 토글, `[/]` 실시간 이름 필터, `[a]` 아카이브 파일만 보기, `[~]` 홈 이동, `[p]` 직접 경로 입력/`docker load -i ...` 붙여넣기, 마우스 휠·클릭·재클릭)로 탐색·선택해 Docker Engine API(`/images/load`)로 스트리밍 등록하고 선택적 `Repository:Tag`를 함께 부여합니다.
     * `[D/d]` **Delete**: 사용 중인 이미지(`EXTRA=U`)를 보호하고 미사용 이미지를 2차 확인 후 삭제합니다.
   * **`[3] BRIDGE NETWORKS` CRUD**: `[N/n]` New, `[E/e]` Edit(연결 컨테이너 별칭 `--alias` 및 호환 고정 IP `--ip` 보존 재연결), `[D/d]` Delete 및 IPv4/CIDR·시스템 라우팅 대역 중첩(Overlap) 사전 검증을 제공합니다.
6. **Terminator 스타일 BSP 내부 터미널(`[5] TERMINAL`) 및 안전한 `Ctrl+C` 격리**
   * `creack/pty` + 네이티브 Go VT100/ANSI 에뮬레이터(TrueColor·전각 한글·`vim`/`htop` 대체 화면·1,000줄 스크롤백) 기반으로 `F4` 토글, `F6`(상/하 가로분할)·`F7`(좌/우 세로분할)·`F8`(순환 포커스)·`Shift+Alt+방향키`(공간 이동)·타이틀바 드래그 5영역 도킹(반투명 프리뷰)·`exit` 즉시 닫기·Keep-Alive Auto-Hide를 지원합니다.
   * `Ctrl+C`는 컨텍스트별로 안전하게 격리됩니다(`[5]` 터미널에서는 쉘 프로세스로만 `SIGINT` 전달, 모달에서는 모달만 닫기, 대시보드에서는 종료 확인 모달 표시).
7. **원격 SSH 무팝업 즉시 복사 (`DOCKMON1` 브릿지 + 순수 Go X11 `xgb` + `DA2`)**
   * 로컬 OS CLI(`pbcopy`/`wl-copy`/`xclip`/`xsel`/`clip.exe`), 순수 Go X11(`xgb`) 내장 상주 백엔드(외부 헬퍼 프로세스 0개), Write-Only SSH 브릿지(`127.0.0.1:24891` + `ControlMaster auto` + `Match !user git` 무경고 다중 탭), `DA2(61/65)` 기반 자동 OSC 52 판별 및 `F9` 전체폭 무테두리 `COPY VIEW`로 모든 터미널 환경에서 편리하게 복사할 수 있습니다.

---

## ⚙️ 파라미터 명세

모든 옵션은 **Long Option 전용**으로 동작합니다 (`-h`, `-v` 등 단일 하이픈 단축 옵션 미지원).

| 옵션 | 인자 형식 | 기본값 | 설명 |
| :--- | :--- | :---: | :--- |
| `--interval` | `<초>` | `1.0` | 화면 및 데이터 갱신 주기 지정 (허용 범위: `0.5` ~ `60.0`) |
| `--mouse-scroll-lines` | `<줄수>` | `3` | 마우스 휠 1틱당 상/하 스크롤 이동 줄 수 지정 (허용 범위: `1` ~ `20`) |
| `--config` | `<경로>` | `~/.config/dockmon/config.json` | 사용자 지정 설정 파일(`config.json`) 경로 지정 |
| `--running-only` | 없음 | `false` | 실행 중인 컨테이너만 표시 (기본: 중지 포함 전체 표시) |
| `--no-dangling-images` | 없음 | `false` | `<none>` 중간 레이어 이미지 제외 (기본: 전체 이미지 표시) |
| `--once` | 없음 | `false` | TUI를 열지 않고 현재 스냅샷을 1회 출력 후 종료 |
| `--format` | `<table\|json>` | `table` | `--once` 모드 실행 시 출력 형식 지정 |
| `--clipboard-bridge` | 없음 | `false` | 로컬 호스트 PC용 Write-Only SSH 클립보드 브릿지 데몬 실행 |
| `--bridge-port` | `<포트>` | `24891` | 클립보드 브릿지 루프백 TCP 포트 지정 (`0`: 비활성, 범위: `1024` ~ `65535`) |
| `--bridge-socket` | `<경로>` | 없음 | 클립보드 브릿지 Unix 도메인 소켓 경로 지정 (`0600`, 선택) |
| `--setup-ssh-bridge` | 없음 | `false` | 로컬 호스트 PC에 `systemd --user` 브릿지 및 `~/.ssh/config` 무경고 `ControlMaster`/`RemoteForward` 자동 설정 |
| `--verbose` | 없음 | `false` | 진단용 디버그 로그를 표준 에러(`stderr`)로 출력 |
| `--version` | 없음 | - | 버전·빌드일·커밋 정보 출력 후 종료 |
| `--help` | 없음 | - | 도움말 메시지 출력 후 종료 |

---

## ⌨️ TUI 주요 단축키

| 단축키 | 동작 |
| :--- | :--- |
| `Tab` / `Shift+Tab` | 패널 포커스 정방향 / 역방향 전환 (`[1/2]` ↔ `[3]` ↔ `[4]`) |
| `1` / `2` / `3` / `4` / `5` | `[1] CONTAINERS` / `[2] IMAGES` / `[3] BRIDGE NETWORKS` / `[4] NETWORK DETAIL` / `[5] TERMINAL` 즉시 이동 (`[1]` 로그 창 오픈 중 `5`로 `[5]` 병행 전환 가능) |
| `마우스 좌클릭` | 패널·탭·행 선택, 컬럼 헤더 클릭 정렬 토글(`▲/▼`), 컬럼 설정 모달(`F2`/`c`) 좌/우 선택, 최상단 버전 타이틀 클릭 시 문서 안내 / 우측 `Issues` 배지 클릭 시 통합 이슈 안내 팝업 |
| `마우스 휠 상/하` | 커서 위치 패널(`[1]`~`[5]`) 및 모달(파일탐색기·로그·Inspect·설정·컬럼 포함) 상/하 스크롤 |
| `마우스 우클릭` | `[1]`~`[5]` 컨텍스트 메뉴(제어 및 세부 텍스트 복사 — 이름·ID·이미지·Subnet/GW·연결 컨테이너 IP·터미널 화면/스크롤백) 열기, 컬럼 설정 모달(`F2`/`c`) 좌측 해제·우측 설정 (터미널 기본 메뉴: `Shift+우클릭`) |
| `↑` / `↓` / `PgUp` / `PgDn` | 행 선택 및 상세 패널·모달 스크롤 |
| `←` / `→` | `[1]`/`[2]` 포커스 시 탭 전환 / `[3]` 포커스 시 브릿지 목록 넓이 조절 |
| `Shift+↑` / `Shift+↓` | `[1]`~`[4]` 상/하 패널 높이 조절 (`config.json` 자동 저장) |
| `Shift+←` / `Shift+→` | `[3]`, `[4]` 하단 브릿지/상세 패널 넓이 조절 |
| `Ctrl+←` / `Ctrl+→` | `[1]`~`[4]` 전체 좌/우 분할에서 왼쪽 대시보드 공간 넓이 조절 |
| `마우스 드래그` | 패널·터미널 경계선 좌클릭 드래그 리사이즈(호버 하이라이트·커서 변경), 내부 터미널 타이틀 드래그 5영역 도킹(반투명 프리뷰), **`Ctrl + 좌클릭 드래그`** 시 `[1]`~`[5]` 영역 한정 텍스트 선택 후 미니 컨텍스트 메뉴(`Copy` / `Paste to [5.x]` / `Cancel`, `F3/o`에서 즉시 복사 전환 가능) |
| `w` | 리사이즈 모드 토글 (일반 방향키 `↑/↓/←/→`로 높이·넓이·터미널 비율 조절, `Esc`/`w` 종료) |
| `[` / `]` (또는 `h` / `l`) | 현재 포커스 테이블(`[1]`, `[2]`, `[3]`) 가로 스크롤 |
| `Enter` | 선택된 컨테이너·이미지(그룹 헤더 포함)·브릿지 네트워크 전체 필드 Inspect 팝업 열기 |
| `y` / `Y` (한글 `ㅛ`) | 현재 포커스 패널(`[1]`~`[4]`) 선택 항목 또는 팝업(`Inspect`/`Issues`/`Logs`) 텍스트 복사 (로컬 CLI·내장 X11 `xgb`·원격 SSH 브릿지·`DA2` 자동 판별 `[OSC52]` 순으로 무팝업 복사, 미지원 터미널에서는 안전 폴백 `COPY VIEW`) |
| `F9` | 현재 포커스 패널(`[1]`~`[5]`)의 순수 텍스트를 전체폭 무테두리 `COPY VIEW`로 열어 공백·테두리 오염 없이 자유 드래그 복사 (`F9`/`Esc`/`Enter`/`q` 복귀) |
| `F2` 또는 `c` | `htop` 스타일 컬럼 표시/순서 설정 모달 열기 (`[1]`, `[2]`, `[3]` 공통, 마우스 좌/우클릭 지원) |
| `F3` 또는 `o` | 프로그램 전체 설정 모달 열기 (테마 4종·마우스 휠 줄 수·갱신 주기·필터·분할 비율·내부 터미널 최소 폭·복사 정책 편집 및 `config.json` 저장) |
| `F4` / `Ctrl+]` | 우측 내부 터미널 창(`[5] TERMINAL`) 열기·숨김 토글(`exit` 시 즉시 닫기) / 터미널 포커스 중 대시보드(또는 열려 있는 로그 뷰) 복귀 |
| `F6` / `F7` (`[─]`/`[│]`) | 내부 터미널 상/하 가로분할(`F6`) 및 좌/우 세로분할(`F7`) |
| `Shift+Alt+↑↓←→` / `F8` | 다중 분할된 내부 터미널 패인 간 방향 포커스 이동(`Shift+Alt+방향키`) 및 순환 이동(`F8`) |
| `[1] S/s`, `R/r`, `D/d`, `X/x`, `L/l` | 선택 컨테이너 Start(`down` 재기동 포함) / Restart / Down·Forget / Stop(인-TUI `sudo` 모달) / ANSI 컬러 실시간 로그(재시작 자동 재연결 + `[5]` 터미널 병행 작업) |
| `[2] P/p`, `L/l`, `D/d`, `t`, `Space` | 원격 이미지 Pull / **로컬 아카이브 파일탐색기 Load (`[.]` 숨김, `[/]` 필터, `[a]` 아카이브만, `[~]` 홈, `[p]` 직접입력, 선택적 태그)** / 미사용 이미지(`EXTRA!=U`) 삭제 / 트리·플랫 뷰 전환 / 그룹 접기·펼치기 |
| `[3] N/n`, `E/e`, `D/d` | 브릿지 네트워크 Create / Edit(별칭·고정 IP 보존 재연결) / Delete(연결 컨테이너 2단계 확인) 및 CIDR·라우팅 중첩 검증 |
| `+` / `-` | 실시간 갱신 주기 증가 / 감소 |
| `Space` (또는 `[1/3/4]` `p`) | 백그라운드 갱신 일시정지 / 재개 (`[2]` 그룹 헤더에서는 `Space`가 접기/펼치기) |
| `F5` (또는 `[2]`~`[4]` `r`) | 즉시 수동 새로고침 |
| `q` / `Ctrl+C` | 대시보드 종료 확인 팝업 열기 (`Ctrl+C`는 `[5]` 터미널에서는 쉘로 전달, 모달에서는 모달만 닫기) |

---

## 🚀 사용 예시

```bash
# 1) 기본 실시간 TrueColor TUI 대시보드 실행 (갱신 주기 1.0초)
dockmon

# 2) 2초 주기로 실행 중인 컨테이너만 모니터링
dockmon --interval 2.0 --running-only

# 3) 사용자 지정 설정 파일로 실행
dockmon --config ~/my-dockmon.json

# 4) 비대화형 1회 스냅샷 출력 (테이블 / JSON)
dockmon --once
dockmon --once --format json
```

---

## 💻 설치 안내

### 1. 자동 설치 스크립트 사용 (`install-dockmon.sh`)

```bash
curl -sfL https://github.com/parkjunhong/dockmon/releases/latest/download/install-dockmon.sh | bash
```

또는 저장소 클론 후 직접 실행할 수 있습니다.

```bash
./scripts/install-dockmon.sh
```

> 이미 `sciectl`이 설치된 환경에서는 `sciectl install --tool docker/dockmon --target local` (또는 `--target global`)로 바이너리·Bash 자동완성·`man` 페이지(`man1`, `man5`) 및 후처리 훅을 일괄 설치할 수 있습니다.

### 2. GitHub Releases 통합 번들(`.tar.gz`) 직접 설치 (폐쇄망 서버 포함)

[GitHub Releases](https://github.com/parkjunhong/dockmon/releases/latest)에서 OS·아키텍처에 맞는 번들(`dockmon-linux-amd64.tar.gz`, `dockmon-linux-arm64.tar.gz`, `dockmon-darwin-arm64.tar.gz`, `dockmon-darwin-amd64.tar.gz`)과 `SHA256SUMS`를 내려받아 압축 해제 후 배치합니다.

```bash
# 예시: Linux x86_64
curl -sfLO https://github.com/parkjunhong/dockmon/releases/latest/download/dockmon-linux-amd64.tar.gz
curl -sfLO https://github.com/parkjunhong/dockmon/releases/latest/download/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing

tar -xzf dockmon-linux-amd64.tar.gz
install -m 0755 ./dockmon ~/.local/bin/dockmon
dockmon --version
```

### 3. 소스에서 직접 빌드

```bash
make build          # CGO_ENABLED=0 정적 바이너리 빌드 -> ./bin/dockmon
make check          # go vet ./... + go test -race -count=1 ./...
make bundle         # 4개 플랫폼 정적 크로스 빌드 + .tar.gz 번들 + SHA256SUMS
make verify-bundle  # 번들 구조·버전·SHA256SUMS 무결성 검증
```

### 4. 복사 기능 지원 적용 (원격 SSH 무팝업 복사)

> [!IMPORTANT]
> **반드시 `dockmon`이 설치된 원격 서버/장비가 아니라, 해당 서버에 SSH로 접속하는 '로컬 호스트(내 PC/워크스테이션) 환경'에서 실행해야 합니다.**

로컬 호스트 PC에 `dockmon`이 설치되어 있다면 아래 명령 1회로 Write-Only SSH 클립보드 브릿지(`127.0.0.1:24891`)와 `~/.ssh/config` 무경고 `ControlMaster`/`RemoteForward` 설정을 자동 적용할 수 있습니다.

```bash
dockmon --setup-ssh-bridge
```

**원격 작업 서버에만 `dockmon`을 설치하고, 접속하는 로컬 호스트 PC에는 `dockmon`을 설치하지 않은 경우**에는 아래 스크립트를 **로컬 호스트 PC**에서 1회 실행해 클립보드 브릿지 설정만 단독으로 적용할 수 있습니다.

```bash
download_dir="/tmp/dockmon-clipboard-init"
mkdir -p "${download_dir}"

# 1) dockmon.post-install 다운로드 및 실행 권한 부여
curl -sfLo "${download_dir}/dockmon.post-install" https://raw.githubusercontent.com/parkjunhong/dockmon/refs/heads/main/install/dockmon.post-install
chmod +x "${download_dir}/dockmon.post-install"

# 2) 로컬 호스트(접속 클라이언트 PC) 환경에 원격 복사 브릿지 적용 후 임시 파일 정리
"${download_dir}/dockmon.post-install"
rm -rf "${download_dir}"
```

* 적용 완료 후 **새 SSH 세션**으로 작업 서버에 접속하면, 기본 `console` · `Konsole` · `Terminator` · `Tabby` 등 호스트 터미널 종류와 무관하게 `dockmon`에서 `[Y/y]` / 우클릭 복사 / `Ctrl + 좌클릭 드래그` 시 복사 팝업 없이 로컬 호스트 클립보드로 즉시 복사됩니다.
* 원격 SSH 세션이나 GUI가 없는 헤드리스 서버에서 실수로 실행하더라도 자동으로 감지하여 아무 설정도 변경하지 않고 안전하게 종료됩니다.

---

## 📚 프로젝트 문서

| 분류 | 문서 | 설명 |
| :--- | :--- | :--- |
| **문서 허브** | [docs/README.md](docs/README.md) | 공식 기술 문서 인덱스 |
| **아키텍처** | [docs/architecture/01-architecture-and-structure.md](docs/architecture/01-architecture-and-structure.md) | 디렉토리·패키지 구조, 단방향 의존성 규칙, 코딩·품질 규약 |
| **기능 명세** | [docs/specs/01-features-and-controls.md](docs/specs/01-features-and-controls.md) | CLI 14종, 5패널, 11종 모달(파일탐색기 포함), 설정 스키마 공식 명세 |
| **프로토콜 명세** | [docs/specs/02-clipboard-and-ssh-bridge.md](docs/specs/02-clipboard-and-ssh-bridge.md) | `DOCKMON1` 브릿지, 순수 Go X11(`xgb`), `ControlMaster`+`Match !user git`, `DA2(61/65)` 명세 |
| **UI/UX 설계** | [docs/design/01-ui-theme-and-layout.md](docs/design/01-ui-theme-and-layout.md) | 24-bit TrueColor 4종 테마, 5패널 레이아웃, 마우스·모달 UX 규격 |
| **빌드·릴리스** | [docs/guides/01-build-and-release.md](docs/guides/01-build-and-release.md) | 로컬 빌드·검증, 4타겟 정적 통합 번들(`.tar.gz`), GitHub Actions 및 폐쇄망 배포 |
| **이관 아카이브** | [docs/migration/README.md](docs/migration/README.md) | 기존 Python `v1.1.0` → Go `v2.0` 전환 분석·매핑·패리티·로드맵 기록 |

전체 옵션과 설정 파일 매뉴얼은 설치 후 `man dockmon`, `man dockmon.conf` (또는 저장소 내 `man man/man1/dockmon.1`, `man man/man5/dockmon.conf.5`)에서도 확인할 수 있습니다.

---

## 🐛 이슈 리포트 및 개선 요청

버그 제보 및 기능 개선 요청은 [GitHub Issues](https://github.com/parkjunhong/dockmon/issues) (또는 TUI 최상단 헤더 우측 `Issues` 배지 클릭 — 데스크톱 GUI 및 SSH 모든 환경에서 `Issues URL`·`이슈/버그 작성 안내`(현재 실행 환경 자동 요약 포함)·`안내` 팝업 통합 표시)로 등록해 주세요.

> **한글/비영문 키보드 단축키 지원**: 한글 2벌식 자모(`ㅂ`=`q`, `ㄱ`=`r`, `ㄴ`=`s`, `ㅇ`=`d`, `ㅌ`=`x`, `ㅣ`=`l`, `ㅐ`=`o`, `ㅊ`=`c`, `ㅛ`=`y`, `ㅁ`=`a`, `ㅔ`=`p` 등) 및 전각 영숫자 입력 상태에서도 대시보드·모달 단축키가 자동으로 동작하며, `[5] TERMINAL` 내부 쉘과 텍스트 입력 필드에서는 한글 UTF-8 입력이 원본 그대로 전달됩니다.

---

## 📄 라이선스 및 제작자

- **Author**: `parkjunhong77@gmail.com`
- **License**: Apache License 2.0 ([LICENSE](LICENSE))
