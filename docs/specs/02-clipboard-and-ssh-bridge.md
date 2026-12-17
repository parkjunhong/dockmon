# 클립보드 · SSH 브릿지 · DA2 프로토콜 명세

본 문서는 `dockmon`이 로컬 데스크톱(Linux/macOS/WSL) 및 원격 SSH 작업 서버(Ubuntu, Rocky Linux, 다중 SSH 탭, 재부팅, 공유 계정 환경)에서 **무팝업 즉시 복사**를 안정적으로 제공하기 위해 구현한 클립보드 채널, `DOCKMON1` 브릿지 프로토콜, 순수 Go X11(`xgb`) 백엔드, `~/.ssh/config` 무경고 `ControlMaster` 및 `DA2(61/65)` 판별 규격을 정의합니다.

---

## 1. 클립보드 복사 채널 우선순위

```mermaid
flowchart LR
    A["복사 요청 (Y/y 또는 Ctrl+드래그 Copy)"] --> B{"로컬 OS CLI 가용?<br>(pbcopy/wl-copy/xclip/xsel/clip.exe)"}
    B -- "성공" --> DONE["완료: [채널명]"]
    B -- "불가" --> C{"로컬 GUI 내장 백엔드?<br>(순수 Go X11 xgb)"}
    C -- "성공" --> DONE
    C -- "불가" --> D{"원격 SSH 세션?<br>(SSH_CONNECTION/SSH_TTY)"}
    D -- "예" --> E["SSH 브릿지 전송<br>(Unix 소켓 -> 127.0.0.1:24891)"]
    E -- "OK" --> DONE2["완료: [ssh-bridge]"]
    E -- "실패" --> F["OSC 52 전송"]
    D -- "아니오" --> F
    F --> G{"osc52_copy_popup 정책<br>& DA2 판별"}
    G -- "지원 터미널 또는 off" --> DONE3["완료: [OSC52]"]
    G -- "미지원(VTE<0.78) 또는 on" --> H["전체폭 무테두리 COPY VIEW 오픈"]
```

---

## 2. `DOCKMON1` Write-Only 바이너리 프로토콜

보안 원칙: 브릿지 데몬은 **쓰기 전용(Write-Only)** 으로만 동작하며, 로컬 클립보드 읽기 명령을 제공하지 않습니다.

### 프레임 구조
```text
+------------------+--------------------+----------------------------+
| Magic (8 bytes)  | Length (4 bytes)   | Payload (Length bytes)     |
| "DOCKMON1"       | uint32 Big-Endian  | UTF-8 Text (1 .. 2 MiB)    |
+------------------+--------------------+----------------------------+
```
- **최대 크기 제한**: `2 * 1024 * 1024` bytes (2 MiB). `0` 이하 또는 초과 시 즉시 `ERR\n` 반환 후 연결을 종료합니다.
- **응답**: 성공 시 `OK\n`, 실패·규격 오류 시 `ERR\n`.
- **바인딩 보안**:
  - TCP 리스너: 루프백 `127.0.0.1:<port>` (기본 `24891`, `0.0.0.0` 바인딩 금지).
  - Unix 소켓(선택): 부모 디렉토리 `0700`, 소켓 파일 `0600`.
- **타임아웃 계층 정합성**:
  - 클라이언트 `connect`: `0.4s` (브릿지 미연결 서버에서 지연 없는 빠른 폴백)
  - 클라이언트 연결 후 응답 수신: `4.0s` (콜드 스타트·GUI 환경 갱신 재시도 수용)
  - 서버 클라이언트 핸들러 타임아웃: `5.0s`

---

## 3. 호스트 PC 로컬 클립보드 백엔드 및 `systemd --user` 복원력

### 3.1 순수 Go X11(`xgb`) 상주 백엔드 (외부 헬퍼 프로세스 0개)
1. `pbcopy` / `wl-copy` / `xclip` / `xsel` / `clip.exe` CLI가 설치되어 있으면 우선 사용합니다.
2. CLI가 없는 Linux GUI(X11/XWayland) 환경에서는 **순수 Go X11 클라이언트(`github.com/jezek/xgb`)** 를 브릿지 데몬 내부 고루틴으로 상주시켜 `CLIPBOARD` 셀렉션 소유권을 직접 유지합니다.
   - 외부 헬퍼 프로세스를 생성하지 않아 프로세스·메모리 누수가 원천 차단되며, `CGO_ENABLED=0` 정적 빌드를 그대로 유지합니다.
   - 새 복사 요청 수신 시 내부 버퍼만 원자적으로 교체하여 즉시 반영합니다.

### 3.2 재부팅 레이스 컨디션 방어 (`systemd --user`)
재부팅 직후 로그인 시 `graphical-session.target`이 `DISPLAY`·`XAUTHORITY`를 `systemd --user`로 export하기 전에 서비스가 먼저 기동되는 레이스 컨디션을 이중으로 방어합니다.
1. **유닛 정렬**: `systemctl --user is-active --quiet graphical-session.target` 활성 환경에서는 `PartOf=graphical-session.target`, `After=graphical-session.target`, `WantedBy=graphical-session.target`을 적용합니다(비활성 경량 WM은 `default.target` 자동 폴백).
2. **런타임 동적 동기화**: 브릿지 기동 직후 및 1차 클립보드 쓰기 실패 시 `systemctl --user show-environment`에서 화이트리스트 5개 키(`DISPLAY`, `WAYLAND_DISPLAY`, `XAUTHORITY`, `XDG_SESSION_TYPE`, `DBUS_SESSION_BUS_ADDRESS`)를 읽어 프로세스 환경을 갱신한 뒤 1회 자동 재시도합니다.

---

## 4. `~/.ssh/config` 무경고 다중 탭 `ControlMaster` 규격

`dockmon --setup-ssh-bridge` 또는 `install/dockmon.post-install` 실행 시 `~/.ssh/config`에 아래 마커 블록을 `0600` 권한으로 원자적 적용합니다.

```sshconfig
# >>> sciectl:tool:dockmon-ssh-clipboard >>>
Match !user git !host github.com,*.github.com,gitlab.com,*.gitlab.com,bitbucket.org
    ControlMaster auto
    ControlPath ~/.ssh/cm-%C
    ControlPersist 60s
Match !user git !host github.com,*.github.com,gitlab.com,*.gitlab.com,bitbucket.org !exec "ssh -F /dev/null -O check -S ~/.ssh/cm-%C %h >/dev/null 2>&1"
    RemoteForward 127.0.0.1:24891 127.0.0.1:24891
# <<< sciectl:tool:dockmon-ssh-clipboard <<<
```

- **다중 탭 무경고 동작**:
  - 첫 번째 탭 접속 시 마스터 연결을 생성하고 `127.0.0.1:24891` `RemoteForward`를 바인딩합니다.
  - 두 번째 이후 탭 접속 시 `!exec "ssh -F /dev/null -O check ..."`가 기존 마스터를 감지해 중복 `RemoteForward`를 건너뛰므로 `Warning: remote port forwarding failed` 경고가 발생하지 않습니다.
  - 첫 번째 탭을 닫아도 `ControlPersist 60s` 및 활성 슬레이브 세션 동안 마스터가 유지되어 포워딩이 끊어지지 않습니다.
- **Git 작업 및 사내 GitLab 관리 SSH 양립**:
  - `git@...` 계정 및 SaaS Git 호스트(`github.com`, `gitlab.com`, `bitbucket.org`)에서는 포워딩을 자동 제외해 `git push/fetch` 시 경고를 차단합니다.
  - `!user git` 조건을 사용하므로 사내 GitLab 호스트에 관리자 계정(`admin@gitlab.example.com` 등)으로 SSH 접속할 때도 클립보드 브릿지가 정상 동작합니다.

---

## 5. `DA2` (`ESC[>c`) 터미널 OSC 52 자동 판별 규격

TUI 시작 직전 1회 표준 Secondary Device Attributes(`ESC[>c`)를 질의해 응답(`ESC[><term_type>;<version>;<fw>c`)을 파싱합니다. (`poll`/`select` 타임아웃 대기 및 잔여 바이트 드레인으로 종료 후 쉘 프롬프트 오염을 원천 차단합니다.)

| 터미널 에뮬레이터 | 실제 DA2 응답 예시 | 판별 결과 (`osc52_supported`) | 비고 |
| :--- | :--- | :---: | :--- |
| Ubuntu 24.04 GNOME Terminal (`libvte 0.76`) | `\x1b[>61;7600;1c` | **`false`** | VTE `61` / `65` 중 `version < 7800` → OSC 52 미지원 |
| Terminator (`libvte 0.76`) | `\x1b[>65;7600;1c` / `61;7600;1c` | **`false`** | `auto` 모드에서 안전 폴백 `COPY VIEW` 오픈 |
| 최신 GNOME Terminal / Terminator (`libvte 0.78+`) | `\x1b[>61;7800;1c` / `65;7800;1c` | **`true`** | 무팝업 `[OSC52]` 즉시 복사 |
| Konsole | `\x1b[>0;115;0c` | **`true`** | 무팝업 `[OSC52]` 즉시 복사 |
| Tabby / xterm.js / Kitty / WezTerm / iTerm2 / tmux | `0;...` / `1;...` / `84;...` | **`true`** | 무팝업 `[OSC52]` 즉시 복사 (`tmux` 패스스루 포함) |
| 미응답 / 파싱 불가 | `""` | **`nil` (미상)** | `auto` 모드에서 안전 폴백 `COPY VIEW` 오픈 |
