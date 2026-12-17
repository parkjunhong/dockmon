# Python `v1.1.0` → Go `v2.0` 1:1 아키텍처 매핑표

본 문서는 원본 Python `dockmon v1.1.0 (2026.12.15.3)` (`/home/parkjunhong/dev/bashshell-projects/github/shellscripts/docker/dockmon/dockmon`, 커밋 `8249560`, `12,670줄`)의 **43개 클래스와 핵심 모듈**을 Go `internal/*` 패키지로 1:1 매핑한 이관 가이드입니다.

새 대화방에서 특정 기능의 기존 동작(엣지 케이스, 예외 복구, 포맷 규칙)을 참고할 때 원본 라인 범위를 즉시 찾아볼 수 있습니다.

---

## 1. 데이터 모델 및 설정 (`internal/config`, `internal/docker`, `internal/network`)

| Python 원본 클래스 (라인) | 크기 | Go 이관 패키지 / 파일 (권장) | 비고 |
|---|---:|---|---|
| `ColumnSpec` (`L436-443`) | 8L | `internal/config/schema.go` | 테이블 컬럼 노출·순서·라벨 정의 |
| `GeneralConfig` (`L447-458`) | 12L | `internal/config/schema.go` | `osc52_copy_popup`, `drag_select_action`, 분할 비율 등 v1 스키마 호환 |
| `ColumnManager` (`L736-990`) | 255L | `internal/config/manager.go` | `config.json` 원자적 저장, mtime 기반 다중 인스턴스 핫리로드 |
| `LaunchInfo` (`L462-479`) | 18L | `internal/docker/model.go` | `systemd` / `compose` / `docker-run` 기동 방식 메타 |
| `ContainerRecord` (`L483-524`) | 42L | `internal/docker/model.go` | 컨테이너 상태·포트·마운트·이미지·실행 경로 |
| `ImageRecord` (`L528-551`) | 24L | `internal/docker/model.go` | 이미지 리포지토리·태그·ID·사용 여부(`U`) |
| `ImageDisplayRow` (`L3853-3883`) | 31L | `internal/ui/images_tree.go` | `[2] IMAGES` 트리 그룹/자식 행 변환 (`build_image_display_rows`) |
| `MonitorSnapshot` (`L599-608`) | 10L | `internal/docker/model.go` | 불변 스냅샷(컨테이너·이미지·브릿지·수집 시각·오류) |
| `BridgeContainerEndpoint` (`L555-560`) | 6L | `internal/network/model.go` | 브릿지 연결 컨테이너 IPv4/MAC |
| `BridgeNetworkRecord` (`L564-595`) | 32L | `internal/network/model.go` | 서브넷·게이트웨이·디바이스명·RX/TX 속도 및 누적량 |

---

## 2. Docker 수집 · systemd/compose 역추적 · 네트워크 (`internal/docker`, `internal/network`)

| Python 원본 클래스/함수 (라인) | 크기 | Go 이관 패키지 / 파일 (권장) | Go 전환 핵심 개선점 |
|---|---:|---|---|
| `DockerEnvDetector` (`L1058-1091`) | 34L | `internal/docker/env.go` | Rootful(`/var/run/docker.sock`) / Rootless(`$XDG_RUNTIME_DIR/docker.sock`) 자동 감지 |
| `BridgeTrafficMonitor` (`L1193-1248`) | 56L | `internal/network/traffic.go` | `/proc/net/dev` 직접 파싱(외부 명령 0회), 브릿지별 B/s 및 누적 바이트 |
| `SystemdUnitMeta` (`L1381-1390`), `SystemdUnitIndex` (`L1393-1644`) | 262L | `internal/docker/systemd.go` | system/user 유닛 색인, 래퍼 스크립트·drop-in 파싱, **실시간 `systemctl is-active` 대조** |
| `ContainerRegistry` (`L1920-2153`) | 234L | `internal/docker/registry.go` | compose/systemd 컨테이너 실행 정보 영속화(`registry.json`) 및 다중 인스턴스 동기화 |
| `DockerCollector` (`L2391-2678`) | 288L | `internal/docker/collector.go` | CLI 포크 대신 **Docker Engine API Unix 소켓 직접 호출**로 대체 |
| `DataStore` (`L2681-2769`) | 89L | `internal/docker/store.go` | 고루틴 워커 + **`docker events` 실시간 푸시 구독** + `sync.RWMutex` 스냅샷 |
| `build_container_action_command` (`L1735-1856`) | 122L | `internal/docker/actions.go` | `Start`/`Restart`/`Down`/`Stop` 액션 빌더(systemd·compose·docker 분기) |
| `validate_bridge_form` (`L2200-2307`) | 108L | `internal/network/bridge_ops.go` | 브릿지 생성·수정(연결 컨테이너 별칭·고정 IP 보존 재연결) 및 CIDR 검증 |

---

## 3. 클립보드 · SSH 브릿지 · DA2 (`internal/clipboard`)

| Python 원본 함수 (라인) | 크기 | Go 이관 파일 (권장) | Go 전환 핵심 개선점 |
|---|---:|---|---|
| `parse_da2_osc52_support` / `detect_terminal_osc52_support` (`L2814-2894`) | 81L | `internal/clipboard/da2.go` | VTE **`(61, 65)`** `< 7800` → `False` 규격 필수 유지 |
| `_write_osc52_clipboard` (`L2896-2920`) | 25L | `internal/clipboard/osc52.go` | tmux 패스스루(`\x1bPtmux;...`) 포함 |
| `_spawn_clipboard_helper` / GTK3 / tkinter (`L2922-3045`) | 124L | `internal/clipboard/local_linux.go` | CLI(`wl-copy`/`xclip`/`xsel`/`pbcopy`) 우선 + **순수 Go X11(`xgb`) 내장**으로 헬퍼 프로세스 0개 |
| `_copy_via_ssh_bridge` / `_send_bridge_payload` (`L3058-3170`) | 113L | `internal/clipboard/bridge_client.go` | `DOCKMON1` + 4B Big-Endian 길이 + UTF-8, `connect 0.4s` / `read 4.0s` |
| `run_clipboard_bridge` / `_handle_bridge_client` / `_refresh_gui_env_from_systemd` (`L3140-3347`) | 208L | `internal/clipboard/bridge_server.go` | `127.0.0.1:24891` + Unix 소켓, `systemctl --user show-environment` 동적 재시도 |
| `setup_local_ssh_bridge` (`L3349-3501`) | 153L | `internal/clipboard/setup_ssh.go` | `ControlMaster auto` + `Match !exec` + `graphical-session.target` 유닛 자동 등록 |

---

## 4. 내부 터미널 (`internal/terminal`)

| Python 원본 클래스 (라인) | 크기 | Go 이관 파일 (권장) | 비고 |
|---|---:|---|---|
| `MiniTerminalEmulator` (`L7080-7645`) | 566L | `internal/terminal/emulator.go` | 네이티브 VT100 파서(`vt10x` 기반 또는 커스텀 확장), `vim`/대체 화면/256·TrueColor/스크롤백 |
| `EmbeddedTerminalPane` (`L7648-8064`) | 417L | `internal/terminal/pane.go` | `creack/pty` + `$SHELL`(macOS login shell `-l` 포함), `exit` 시 즉시 닫기, Bracketed Paste |
| `TermLeaf` (`L8068-8076`), `TermSplit` (`L8080-8089`) | 19L | `internal/terminal/bsp.go` | 이진 분할 트리 노드(`H` 상하 / `V` 좌우, 비율 경계 클램핑) |
| `TerminalWorkspace` (`L8092-8493`) | 402L | `internal/terminal/workspace.go` | `F6`/`F7` 분할, `F8`/`Shift+Alt+방향키` 공간 포커스 이동, 타이틀 드래그 도킹·반투명 드롭 프리뷰 |

---

## 5. 레이아웃 · 렌더링 · 모달 · 메인 앱 (`src/internal/ui`, `src/internal/input`, `src/internal/app`, `src/cmd/dockmon`)

| Python 원본 클래스 (라인) | 크기 | Go 이관 패키지 / 파일 (권장) | 비고 |
|---|---:|---|---|
| `PanelRect`, `DashboardLayout`, `LayoutEngine` (`L4091-4241`) | 151L | `internal/ui/layout.go` | 5패널 반응형 계산, 폭 부족 시 `[5]` 자동 숨김(세션 유지) |
| `ScreenTextBuffer` (`L4248-4338`) | 91L | `internal/ui/screen_buffer.go` | `tcell` 셀 버퍼 자체 미러링으로 `[1]`~`[4]` 영역 한정 `Ctrl+드래그` 텍스트 추출 |
| `PanelRenderer` (`L4430-5039`) | 610L | `internal/ui/panel_*.go` | `header.go`, `footer.go`(제작자 배지 우선 축소), `panel_containers.go`, `panel_images.go`, `panel_bridges.go`로 분리 |
| `CopyBufferView` (`L5046-5169`) | 124L | `internal/ui/copy_view.go` | 전체폭 무테두리 복사 뷰(마우스 캡처 임시 해제) |
| `InspectModal` (`L5172-5275`) | 104L | `internal/ui/modal_inspect.go` | 상세 보기 및 `Issues` 안내 모달(모든 환경 통일) |
| `ColumnConfigModal` (`L5278-5549`) | 272L | `internal/ui/modal_columns.go` | `F2/c` htop 스타일 컬럼 노출·순서 편집 |
| `ConfirmActionModal`, `ConfirmQuitModal` (`L5552-5642`) | 89L | `internal/ui/modal_confirm.go` | 위험 작업 2차 확인 모달 |
| `BridgeFormModal` (`L5645-5763`) | 119L | `internal/ui/modal_bridge.go` | 브릿지 생성/수정 입력 폼 |
| `CommandStreamModal`, `ContainerLogModal` (`L5766-6307`) | 540L | `internal/ui/modal_stream.go` | `docker logs -f` 자동 재연결 + `docker pull` PTY 실시간 진행률 바 |
| `SudoPasswordModal` (`L6370-6484`) | 115L | `internal/ui/modal_sudo.go` | 마스킹 입력(`*`) 보안 인증 모달 |
| `ImagePullModal` (`L6487-6631`) | 145L | `internal/ui/modal_pull.go` | 커서 이동/마우스 클릭 편집, `docker pull` 접두어 자동 제거, `:sha256-` 경고, 실패 더미 정리 |
| `GeneralSettingsModal` (`L6634-6827`) | 194L | `internal/ui/modal_settings.go` | `F3/o` 일반 설정 + v2.0 테마 선택 확장 |
| `ContextMenuItem`, `ContextMenuModal` (`L6831-6971`) | 139L | `internal/ui/modal_context.go` | 패널 우클릭 메뉴 및 `Ctrl+드래그` 선택 액션 메뉴(`Copy`/`Paste to [5]`/`Cancel`) |
| `TuiApp` (`L8702-12356`) | **3,655L** | `internal/app/` + `internal/input/` | **역할별 분해 대상**: `app.go`(루프), `actions.go`(도커·복사 액션), `input/mouse.go`(호버·드래그·커서), `input/keymap.go`(한글 2벌식·단축키) |
| `Colors`, `StepSpinner`, `render_once_output`, `print_help`, `main` | ~300L | `src/cmd/dockmon/` | `--once`, `--version`, `--help`, `--clipboard-bridge`, `--setup-ssh-bridge` 분기 |
