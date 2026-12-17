# 기능 패리티 체크리스트 (`Python v1.1.0 (2026.12.15.3)` → `Go v2.0`)

`dockmon v2.0`은 기존 Python `v1.1.0 (2026.12.15.3)`에서 실전 검증된 모든 기능을 100% 계승해야 합니다. Phase 0 ~ Phase 6 자동화 테스트 및 품질 게이트 대조 완료 상태를 반영했습니다.

---

## 1. CLI 인터페이스 규격 (Long Option 전용, Short Option 절대 금지)

- [x] `--help`: 사용법 출력 (`-h` 미제공)
- [x] `--version`: 버전 정보 출력 (`v2.x.y (<build-date>)`)
- [x] `--once`: 비대화형 1회 스냅샷 출력 (stderr TTY 스피너 시각화 포함)
- [x] `--interval <sec>`: 갱신 주기 설정 (`0.5 ~ 60.0`, 기본 `1.0`)
- [x] `--config <path>`: 사용자 지정 설정 파일 경로
- [x] `--clipboard-bridge`: 로컬 호스트 PC용 Write-Only SSH 클립보드 브릿지 데몬 실행
- [x] `--bridge-port <port>`: 클립보드 브릿지 루프백 TCP 포트 (기본 `24891`, `0`이면 비활성)
- [x] `--bridge-socket <path>`: 클립보드 브릿지 Unix 도메인 소켓 경로 (`0600`)
- [x] `--setup-ssh-bridge`: 로컬 호스트 PC의 `~/.ssh/config` + `systemd --user` 브릿지 자동 구성
- [x] `--verbose`: 진단 로그 `stderr` 출력 (TUI stdout/화면 미오염)

---

## 2. Docker 환경 감지 및 데이터 수집

- [x] **Rootful / Rootless Docker 자동 감지** (및 소켓 권한 부족 시 안내)
- [x] **systemd 서비스 역추적 (`SystemdUnitIndex`)**:
  - [x] system/user 유닛 스캔, 래퍼 스크립트 및 `drop-in` 디렉토리 파싱
  - [x] 실시간 `systemctl is-active` 대조로 외부 `docker compose up -d` 전환 시 최신 실행 방식 자동 반영
- [x] **`docker compose` 역추적 및 `ContainerRegistry`**:
  - [x] `com.docker.compose.project.working_dir` 등 레이블 기반 compose 경로 감지
  - [x] 종료·삭제 후에도 재시작 가능하도록 `registry.json` 영속 보존 및 다중 인스턴스 mtime 동기화
- [x] **브릿지 네트워크 실시간 트래픽**: `/proc/net/dev` 기반 RX/TX 초당 전송 속도(B/s) 및 누적 바이트

---

## 3. 5개 패널 핵심 기능

### 3.1 상단 탭 `[1] CONTAINERS`
- [x] `[S/s]` Start, `[R/r]` Restart, `[D/d]` Down, `[X/x]` Stop (실행 방식에 따라 `systemctl` / `docker compose` / `docker` 자동 분기 + sudo 마스킹 모달 지원)
- [x] `[L/l]` Logs: ANSI 컬러 실시간 스트리밍(`docker logs -f`), 컨테이너 종료/재시작·재생성 자동 재연결, **좌측 영역(`[1]~[4]`) 경계 내 표시** (`[5]` 침범 금지)
- [x] `[Enter]` Inspect 상세 팝업
- [x] 컬럼 헤더 클릭 정렬(오름/내림차순), 횡스크롤, `F2/c` 컬럼 노출·순서 편집

### 3.2 상단 탭 `[2] IMAGES`
- [x] 트리 그룹 뷰(리포지토리 접기/펼치기, 태그별 디스크 사용량·사용 여부 `U` 배지)
- [x] `[P/p]` Pull (`ImagePullModal`):
  - [x] 마우스 클릭/화살표/`Home`/`End`/`Del`/`Backspace` 중간 커서 편집
  - [x] `docker pull ` 접두어 붙여넣기 시 자동 제거
  - [x] 중복 이미지 확인 모달 및 `:sha256-...` OCI 메타데이터 태그 경고
  - [x] 실시간 레이어 진행률 바(`Downloading [=====> ]`)
  - [x] Pull 실패 시 생성된 더미 이미지 자동 정리
- [x] `[D/d]` Delete (사용 중인 이미지 보호 및 2차 확인 모달)

### 3.3 하단 좌측 `[3] BRIDGE NETWORKS` & 우측 `[4] NETWORK DETAIL`
- [x] 브릿지 목록(인터페이스, IPv4, 실시간 RX/TX 속도) 및 선택 브릿지 상세(Driver, Scope, Subnet, Gateway, Bridge Dev, 누적 트래픽, 연결 컨테이너 IPv4/MAC)
- [x] `[N/n]` New, `[E/e]` Edit (연결 컨테이너 별칭 `--alias` 및 호환 고정 IP `--ip` 보존 재연결 + 경고 2차 확인), `[D/d]` Delete

### 3.4 우측 분할 `[5] TERMINAL`
- [x] `[F4]` 열기/닫기 (폭 부족 시 자동 숨김 + 쉘 세션 유지, 폭 회복 시 자동 복원)
- [x] 호스트 `$SHELL` 실행 (macOS `bash` login shell `-l` 적용으로 사용자 프롬프트 보존)
- [x] `exit` 입력 시 안내 대기 없이 즉시 패인 닫기 (마지막 패인이면 `[5]` 영역 닫기)
- [x] **Terminator 스타일 BSP 분할 및 이동**:
  - [x] `[F6]` 가로 분할(상하), `[F7]` 세로 분할(좌우), `[F8]` 순환 포커스
  - [x] `[Shift + Alt + 방향키]` 공간 기반 포커스 이동 (`terminator` 단축키 비충돌)
  - [x] `[Ctrl+]]` 대시보드 포커스 복귀
  - [x] 타이틀 바 마우스 호버 안내 + 드래그로 위치 이동 및 **반투명 드롭 프리뷰**
- [x] `vim` / `vi` / `htop` 정상 동작 (대체 화면 버퍼 `?1049h`/`?1049l`, `F5` 수동 화면 강제 갱신 포함)

---

## 4. 공통 UX · 마우스 · 단축키 · 설정

- [x] **한글 2벌식 단축키 자동 정규화**: 텍스트 입력 모달과 `[5]` 쉘 입력을 제외한 모든 컨텍스트에서 한글 자모 입력 시 영문 단축키로 자동 변환
- [x] **패널 리사이즈**:
  - [x] 키보드: `[1]`/`[2]` `Shift` 높이·`Ctrl` 좌우 분할 폭, `[3]`/`[4]` `Shift` 높이/넓이·`Ctrl` 좌우 분할 폭, `[w/W]` 리사이즈 모드
  - [x] 마우스: 경계선 호버 시 노란색 하이라이트 + 포인터 커서 변경(`ew-resize`/`ns-resize`), 드래그로 실시간 비율 조절 및 `config.json` 저장
- [x] **텍스트 선택 및 복사**:
  - [x] `[Y/y]` 현재 포커스 패널 선택 항목/팝업 즉시 복사
  - [x] `Ctrl + 좌클릭 드래그`: 모든 패널(`[1]`~`[5]`) 내부 경계 한정 반전 선택(`Shift + 드래그` 제거)
  - [x] 드래그 중 하단 상태바 안내 문구 동적 표기 (`menu` → `— 놓으면 선택 메뉴`, `auto_copy` → `— 놓으면 복사`)
  - [x] 릴리즈 시 미니 선택 메뉴(`[Enter/Y] Copy`, `[P] Paste to [5.x]` — 단일행 개행 제거 / 다중행 Bracketed Paste, `[Esc] Cancel`)
  - [x] `[F9]` 전체폭 무테두리 `COPY VIEW` (마우스 캡처 일시 해제)
  - [x] 우클릭 컨텍스트 메뉴 (`[5]` 우클릭 좌표 정확도 보장)
- [x] **헤더 & 푸터**:
  - [x] 우측 상단 빨간색 강조 `Issues` 배지 클릭 시 모든 환경(데스크톱/SSH 동일)에서 통합 `Issues` 안내 모달 표시 (URL → 이슈/버그 작성 안내 + 실행 환경 자동 요약 → 안내 순)
  - [x] 하단 상태바 우측 제작자 배지(`✦ parkjunhong77@gmail.com`) — 터미널 폭 부족 시 제작자 배지부터 우선 축소·생략
- [x] **설정 (`F3/o`) 및 다중 인스턴스 동기화**:
  - [x] `refresh_interval_sec`, `show_all_containers`, `show_all_images`, `split_ratio_*`, `terminal_min_cols`, `osc52_copy_popup`(`auto`/`off`/`on`), `clipboard_bridge_port`, `drag_select_action`(`menu`/`auto_copy`), + **v2.0 신규 `theme`**
  - [x] 동일 호스트에서 여러 `dockmon` 인스턴스 실행 시 `config.json` mtime 감지로 자동 동기화
