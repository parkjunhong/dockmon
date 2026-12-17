# Go `dockmon v2.0` 단계별 개발 로드맵

새 대화방에서 단계적으로 안전하게 개발·검증할 수 있도록 전체 구현을 **7개 Phase (Phase 0 ~ Phase 6)** 로 분할했습니다. 각 Phase는 독립적으로 컴파일 및 `go test -race ./...` 통과가 가능하도록 설계되었습니다.

---

## Phase 0: 프로젝트 부트스트랩 및 기반 인프라
- [x] `go mod init github.com/parkjunhong/dockmon` (최소 `go 1.23`, 로컬 `go 1.27.4` 검증)
- [x] `Makefile` 작성 (`build`, `test`, `race`, `vet`, `cross-build`, `clean`)
- [x] `src/cmd/dockmon/main.go`: Long Option 전용 CLI 파서 (`--help`, `--version`, `--once`, `--interval`, `--config`, `--clipboard-bridge`, `--bridge-port`, `--bridge-socket`, `--setup-ssh-bridge`, `--verbose` + `--mouse-scroll-lines`, `--running-only`, `--no-dangling-images`, `--format`)
- [x] `internal/config`: `GeneralConfig`, `ColumnSpec`, `config.json` v1 호환 로더/원자적 저장(`0600`)/mtime 핫리로드 + 단위 테스트

## Phase 1: Docker Engine API · systemd/compose · 브릿지 네트워크 백엔드
- [x] `internal/docker/env.go`: Rootful / Rootless Docker 소켓 자동 감지
- [x] `internal/docker/client.go`: 표준 `net/http` over Unix 소켓 경량 Docker Engine API 클라이언트 (`containers`, `images`, `networks`, `events`, `logs`, `pull`)
- [x] `internal/docker/systemd.go` & `registry.go`: system/user systemd 유닛·래퍼·drop-in 색인, 실시간 `is-active` 대조, `registry.json` 영속화
- [x] `internal/network/`: `/proc/net/dev` 실시간 RX/TX 계측 + 브릿지 생성/수정(별칭·고정 IP 복원)/삭제 + CIDR 검증
- [x] `internal/docker/store.go`: `docker events` 실시간 푸시 + 주기적 정합성 보정 백그라운드 스토어
- [x] `--once` 비대화형 스냅샷 출력 + stderr TTY 스피너 완성 및 단위 테스트

## Phase 2: TUI 엔진 · TrueColor 테마 · 4패널 대시보드 (`[1]`~`[4]`)
- [x] `internal/ui/theme.go`: 24-bit TrueColor 테마 4종(`tokyo-night`, `catppuccin-mocha`, `high-contrast`, `classic`) + 16/256색 자동 폴백
- [x] `internal/ui/layout.go`: `LayoutEngine` + 반응형 비율 계산 + `[5]` 자동 숨김 판정
- [x] `internal/ui/`: 헤더(`Issues` 빨간 배지), 푸터(제작자 배지 우선 축소), `[1] CONTAINERS`, `[2] IMAGES`(트리 그룹), `[3] BRIDGE NETWORKS`, `[4] NETWORK DETAIL`
- [x] `internal/input/keymap.go`: 한글 2벌식 자모 → 영문 단축키 정규화 + 키 라우팅
- [x] `internal/app/`: 이벤트 루프, Dirty-flag 렌더링, 정렬/횡스크롤/행 선택

## Phase 3: 모달 시스템 10종 및 Docker 제어 액션
- [x] `InspectModal` + 통합 `Issues` 안내 모달(모든 환경 통일)
- [x] `ConfirmActionModal` / `ConfirmQuitModal` / `SudoPasswordModal`(마스킹 입력)
- [x] `CommandStreamModal` / `ContainerLogModal`: `docker logs -f` ANSI 스트리밍·자동 재연결 + `docker pull` 실시간 진행률 바 (모달 좌측 경계 엄수)
- [x] `ImagePullModal` (마우스·커서 편집, `docker pull` 접두어 제거, `:sha256-` 경고, 실패 더미 정리)
- [x] `BridgeFormModal`, `ColumnConfigModal`(`F2/c`), `GeneralSettingsModal`(`F3/o`, 테마 포함), `ContextMenuModal`
- [x] 컨테이너 `[S/s]`, `[R/r]`, `[D/d]`, `[X/x]` 제어 액션 연동

## Phase 4: BSP 분할 내부 터미널 (`[5] TERMINAL`) 및 정밀 마우스 UX
- [x] `internal/terminal/`: `creack/pty` + 네이티브 VT100 파서(`vim`/`htop`/256·TrueColor/대체 화면) + `$SHELL`(macOS `-l`) + `exit` 즉시 닫기
- [x] BSP 분할 트리(`F6` 가로, `F7` 세로, `F8` 순환, `Shift+Alt+방향키` 공간 이동, `Ctrl+]` 복귀)
- [x] `internal/input/mouse.go`: 경계선 호버(노란색 + OSC 22 커서), 드래그 리사이즈 지시자, 타이틀 바 우선순위 히트테스트 + 드래그 도킹 반투명 프리뷰
- [x] 전 패널(`[1]`~`[5]`) 영역 한정 `Ctrl + 좌클릭 드래그` 반전 선택 + 미니 선택 메뉴(`Copy` / `Paste to [5.x]` / `Cancel`)

## Phase 5: 클립보드 · Write-Only SSH 브릿지 · DA2 (`61/65`)
- [x] `internal/clipboard/`: `DOCKMON1` 브릿지 서버·클라이언트 (프로토콜 100% 호환 — 기존 Python/Go 혼용 가능!)
- [x] 로컬 OS CLI + **순수 Go X11(`xgb`)** 클립보드 백엔드 (헬퍼 프로세스 0개)
- [x] `systemctl --user show-environment` 동적 GUI 환경변수 갱신·재시도 + `graphical-session.target` 유닛 생성
- [x] `--setup-ssh-bridge`: `ControlMaster auto` + `Match !exec` 무경고 `~/.ssh/config` 블록 (`0600`)
- [x] `DA2` (`ESC[>c`) 파서 (`term_type` `61`/`65` + `< 7800`) + `CopyBufferView`(`F9`)

## Phase 6: 품질 검증 · 크로스 빌드 · 릴리스 · `sciectl` 연계
- [x] 전체 테스트 스위트 `go test -race -cover ./...` 통과 (9개 패키지)
- [x] 크로스 컴파일 검증 (`linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`, `CGO_ENABLED=0`, `verify-static`)
- [ ] 실서버 통합 테스트 (Ubuntu 24.04 GNOME Terminal/Terminator, Rocky Linux 9/10, 다중 SSH 탭 1~6 시나리오, `vim` 편집 — 현장 수동 확인 대상)
- [x] `install/dockmon.completion`, `install/dockmon.post-install`, `man/man1/dockmon.1`, `man/man5/dockmon.conf.5`, `scripts/install-dockmon.sh` 정비 및 플랫폼별 통합 번들(`.tar.gz`) 패키징 전환
- [x] `.github/workflows/ci.yml` 및 `release.yml` 구축 완료 *(정식 `v2.0.0` 태그 발행은 최종 확인 후 수행)*
