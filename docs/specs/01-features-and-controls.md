# `dockmon` 기능 · 제어 · 설정 공식 명세

본 문서는 현재 `dockmon`(`v2.0.5`)이 제공하는 CLI 옵션, 데이터 수집 엔진, 5개 대시보드 패널, 11종 모달, 키보드·마우스 제어 및 영속 설정 스키마의 공식 명세입니다.

---

## 1. CLI 인터페이스 명세 (Long Option 전용)

모든 옵션은 `--option` 또는 `--option=value` 형식만 허용하며, 단일 하이픈 Short Option(`-h`, `-v` 등)이나 위치 인자는 즉시 오류(`exit 1`)를 반환합니다.

| 옵션 | 인자 형식 | 기본값 | 설명 |
| :--- | :--- | :---: | :--- |
| `--interval` | `<초>` | `1.0` | 화면 및 데이터 갱신 주기 (`0.5` ~ `60.0`) |
| `--mouse-scroll-lines` | `<줄수>` | `3` | 마우스 휠 1틱당 스크롤 줄 수 (`1` ~ `20`) |
| `--config` | `<경로>` | `~/.config/dockmon/config.json` | 사용자 지정 설정 파일 경로 (`$XDG_CONFIG_HOME` 우선) |
| `--running-only` | 없음 | `false` | 실행 중인 컨테이너만 표시 (기본: 중지 포함 전체 표시) |
| `--no-dangling-images` | 없음 | `false` | `<none>` 중간 레이어 이미지 제외 |
| `--once` | 없음 | `false` | TUI를 열지 않고 현재 스냅샷 1회 출력 후 종료 (stderr TTY 스피너 표시) |
| `--format` | `<table\|json>` | `table` | `--once` 모드 출력 형식 |
| `--clipboard-bridge` | 없음 | `false` | 로컬 호스트 PC용 Write-Only SSH 클립보드 브릿지 데몬 실행 |
| `--bridge-port` | `<포트>` | `24891` | 브릿지 루프백 TCP 포트 (`0`: 비활성, 유효 범위: `1024` ~ `65535`) |
| `--bridge-socket` | `<경로>` | 없음 | 브릿지 Unix 도메인 소켓 경로 (`0600`, 선택) |
| `--setup-ssh-bridge` | 없음 | `false` | 로컬 PC에 `~/.ssh/config` 무경고 `ControlMaster`/`RemoteForward` 및 `systemd --user` 서비스 자동 구성 |
| `--verbose` | 없음 | `false` | 진단용 디버그 로그를 `stderr`로 출력 (TUI 화면 미오염) |
| `--version` | 없음 | - | 버전·빌드일·커밋 정보 출력 후 종료 |
| `--help` | 없음 | - | 사용법 및 TUI 단축키 안내 출력 후 종료 |

---

## 2. Docker 환경 감지 및 실시간 수집 엔진

1. **Rootful / Rootless 자동 감지**: `DOCKER_HOST`, `/var/run/docker.sock`, `$XDG_RUNTIME_DIR/docker.sock` 및 Docker Engine `/info`의 `SecurityOptions`를 검사하여 실행 모드를 자동 판별합니다.
2. **Docker Engine API 직접 통신 + `/events` 푸시**: Unix 도메인 소켓 HTTP 클라이언트로 컨테이너·이미지·네트워크를 직접 조회하고, `/events` 스트림을 구독해 컨테이너 기동·중지·이미지 변경 시 즉각 화면을 갱신합니다.
3. **`systemd` / `docker compose` 실행 방식 역추적 및 `registry.json` 영속화**:
   - system/user systemd 유닛, 래퍼 스크립트, `drop-in` 디렉토리를 색인하고 실시간 `systemctl is-active` 대조로 외부 수동 실행(`docker compose up -d` 등) 전환까지 정확히 반영합니다.
   - `docker compose down` 등으로 제거된 컨테이너의 실행 메타데이터를 `~/.config/dockmon/registry.json`에 보존하여 TUI 내에서 바로 재기동(`Start`)하거나 목록에서 제거(`Forget`)할 수 있습니다.
4. **실시간 브릿지 트래픽 계측**: Rootful은 `/proc/net/dev`, Rootless는 `dockerd-rootless/child_pid` 기준 `/proc/<pid>/net/dev`를 직접 읽어 브릿지별 실시간 `↓RX ↑TX` 속도(B/s)와 누적 바이트를 표시합니다.

---

## 3. 5개 패널 기능 명세

### 3.1 `[1] CONTAINERS`
- **제어 단축키**: `[S/s]` Start(`down` 가상 항목 재기동 포함), `[R/r]` Restart, `[D/d]` Down/Forget, `[X/x]` Stop. 실행 방식(`systemd` / `docker compose` / `docker`)에 따라 최적 명령을 자동 분기하며, `systemd` 권한이 필요하면 인-TUI 마스킹 비밀번호 모달(`SudoPasswordModal`)로 안전하게 인증합니다.
- **실시간 로그 (`[L/l]`)**:
  - Docker Engine `/containers/{id}/logs` 스트림의 8바이트 멀티플렉스 프레임 헤더를 자동 디멀티플렉싱하고 ANSI SGR 컬러(16/256/TrueColor)를 렌더링합니다.
  - 컨테이너 중지/재생성 시 `[WAITING]` 상태로 대기하다 재기동 즉시 자동 재연결합니다.
  - **우측 `[5] TERMINAL` 병행 작업 지원**: 좌측 대시보드 영역(`areaW`) 내부에만 로그 뷰를 표시하며, 로그 창을 열어 둔 채 `5` / `F4` 키나 마우스 클릭으로 우측 `[5]` 터미널로 포커스를 전환해 명령을 실행하고 `Ctrl+]` 또는 좌측 클릭으로 로그 뷰에 복귀할 수 있습니다.
- **테이블 기능**: Water-filling 고정/가변 컬럼 폭 분배, `@sha256:...` 꼬리 생략(Inspect에서는 원문 유지), 컬럼 헤더 클릭 정렬(`▲/▼`), `[` / `]` 횡스크롤, `[Enter]` 전체 필드 Inspect.

### 3.2 `[2] IMAGES`
- **트리/플랫 뷰 (`t`, `Space`)**: 동일 Repository에 2개 이상 태그가 있으면 계층형 트리로 그룹화하며(`Space` 접기/펼치기, `Enter` 그룹/태그 Inspect), `EXTRA=U` 배지로 컨테이너 사용 여부를 표시합니다.
- **원격 이미지 Pull (`[P/p]`)**: `ImagePullModal`에서 중간 커서 편집, `docker pull ` 접두어 붙여넣기 자동 제거, 중복 태그 확인, `:sha256-...` OCI 메타데이터 태그 경고, 실시간 레이어 진행률 바 표시 및 Pull 실패 시 더미 이미지 자동 정리를 제공합니다.
- **로컬 이미지 아카이브 등록 (`[L/l]`)**:
  - **TUI 파일탐색기형 `ImageLoadModal`** 로 로컬 `.tar`/`.tar.gz`/`.tgz`/`.tar.xz`/`.txz`/`.tar.bz2`/`.tbz2`/`.tar.zst`/`.oci` 아카이브를 탐색해 Docker Engine API(`POST /images/load`)로 스트리밍 등록합니다.
  - **탐색기 조작**: `[↑/↓/PgUp/PgDn/Home/End]` 이동, `[Enter/→]` 디렉토리 진입 및 파일 선택, `[Backspace/←]` 상위 디렉토리 이동(직전 디렉토리 위치 커서 자동 복원), `[.]` 숨김 파일 토글, `[/]` 실시간 이름 필터, `[a]` 아카이브 파일만 보기, `[~]` 홈 이동, `[p]` 직접 경로 입력(`docker load -i ...` 붙여넣기 및 `[Tab]` 경로 자동완성), 마우스 휠 스크롤 및 클릭/재클릭 지원.
  - **선택 확인 & 선택적 태그**: 파일 선택 후 `Tag (Option)`을 비워두고 `[Enter]`를 누르면 아카이브 내장 태그를 유지해 즉시 등록하고, `repo:tag`를 입력하면 로드 직후 자동 태깅(중복 태그 시 2차 확인)합니다. 세션 내 마지막 탐색 디렉토리(`LastImageLoadDir`)를 기억합니다.
- **이미지 삭제 (`[D/d]`)**: 사용 중인 이미지(`EXTRA=U`) 삭제를 차단하고 미사용 이미지에 대해 2차 확인 후 삭제합니다.

### 3.3 `[3] BRIDGE NETWORKS` & `[4] NETWORK DETAIL`
- 브릿지 목록(인터페이스, IPv4, 실시간 `↓RX ↑TX` 속도)과 선택 브릿지 상세(Driver, Scope, Subnet, Gateway, Bridge Dev, 누적 트래픽, 연결 컨테이너 IPv4/MAC)를 실시간 표시합니다.
- `[N/n]` Create, `[E/e]` Edit(연결 컨테이너 별칭 `--alias` 및 호환 고정 IP `--ip` 자동 보존 재연결 + 경고 2차 확인), `[D/d]` Delete(연결 컨테이너 존재 시 2단계 확인 후 분리·삭제) 및 IPv4/CIDR·시스템 라우팅 대역 중첩 검증을 제공합니다.

### 3.4 `[5] TERMINAL`
- `creack/pty` + 네이티브 Go VT100/ANSI 에뮬레이터(24-bit TrueColor, 전각 한글, `vim`/`htop` 대체 화면 `?1049h`/`?1049l`, 1,000줄 스크롤백) 기반으로 동작합니다.
- `[F4]` 열기/숨김(폭이 `terminal_min_cols` 미만이면 Keep-Alive Auto-Hide 후 폭 회복 시 자동 복원), `[F6]` 상/하 가로분할, `[F7]` 좌/우 세로분할, `[F8]` 순환 포커스, `[Shift+Alt+방향키]` 공간 이동, `[Ctrl+]]` 대시보드 복귀, 타이틀 드래그 5영역 도킹(반투명 프리뷰), `exit` 입력 시 즉시 패인 닫기를 지원합니다.

---

## 4. 모달 시스템(11종) 및 `Ctrl+C` 안전 격리

1. **지원 모달 목록**: `InspectModal`(통합 `Issues` 안내 포함), `ConfirmActionModal` / `ConfirmQuitModal`, `SudoPasswordModal`, `StreamModal`(컨테이너 로그·Pull·Load 진행률), `ImagePullModal`, `ImageLoadModal`(TUI 파일탐색기), `BridgeFormModal`, `ColumnConfigModal`(`F2/c`), `GeneralSettingsModal`(`F3/o`), `ContextMenuModal`(우클릭·드래그 선택 메뉴), `CopyBufferView`(`F9`).
2. **`Ctrl+C` 컨텍스트 격리**:
   - `[5] TERMINAL` 포커스 중: 쉘 프로세스에만 `SIGINT`(`0x03`) 전달 (`dockmon` 유지).
   - 모달 오픈 중: 해당 모달만 안전하게 취소·닫기.
   - 대시보드 일반 포커스 중: 즉시 종료하지 않고 `ConfirmQuitModal` 표시(`y` 확정 시 정상 종료).

---

## 5. 설정 및 영속 파일 스키마

- **`~/.config/dockmon/config.json`** (`0600`, 다중 인스턴스 mtime 자동 동기화):
  - `refresh_interval_sec` (`0.5` ~ `60.0`), `mouse_scroll_lines` (`1` ~ `20`), `show_all_containers`, `show_all_images`
  - `split_ratio_v`, `split_ratio_h`, `split_ratio_term`, `terminal_min_cols`
  - `osc52_copy_popup` (`auto` / `off` / `on`), `clipboard_bridge_port`, `drag_select_action` (`menu` / `auto_copy`)
  - `theme` (`tokyo-night` / `catppuccin-mocha` / `high-contrast` / `classic`)
  - `columns` (`containers`, `images`, `bridges` 테이블별 표시 여부·순서)
- **`~/.config/dockmon/registry.json`** (`0600`): `compose`/`systemd` 컨테이너의 기동 메타데이터 영속 저장소.
