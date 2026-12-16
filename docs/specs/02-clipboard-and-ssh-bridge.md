# 클립보드 · SSH 브릿지 · DA2 프로토콜 명세

본 문서는 Python `v1.1.0 (2026.12.14.6 ~ 2026.12.15.3)`에서 다수의 실전 환경(Ubuntu 24.04 GNOME Terminal/Terminator, Konsole, Tabby, Rocky Linux 9/10, 다중 SSH 탭, 재부팅, 공유 계정)을 거치며 확립한 **원격 무팝업 복사 아키텍처와 재발 방지 규격**을 정리한 문서입니다. Go v2.0 구현 시 본 명세를 100% 준수해야 합니다.

---

## 1. 클립보드 복사 채널 우선순위

```mermaid
flowchart LR
    A["복사 요청 (Y/y 또는 Ctrl+드래그 Copy)"] --> B{"로컬 OS CLI 가용?<br>(pbcopy/wl-copy/xclip/xsel/clip.exe)"}
    B -- "성공" --> DONE["완료: [채널명]"]
    B -- "불가" --> C{"로컬 GUI 내장 백엔드?<br>(Go: 순수 X11 xgb)"}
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

보안 원칙: 브릿지 데몬은 **쓰기 전용(Write-Only)** 이며, 로컬 클립보드 읽기 명령을 절대 제공하지 않습니다.

### 프레임 구조
```text
+------------------+--------------------+----------------------------+
| Magic (8 bytes)  | Length (4 bytes)   | Payload (Length bytes)     |
| "DOCKMON1"       | uint32 Big-Endian  | UTF-8 Text (1 .. 2 MiB)    |
+------------------+--------------------+----------------------------+
```
- **최대 크기 제한**: `2 * 1024 * 1024` bytes (2 MiB). `0` 이하 또는 초과 시 즉시 `ERR\n` 반환 후 연결 종료.
- **응답**: 성공 시 `OK\n`, 실패·규격 오류 시 `ERR\n`.
- **바인딩 보안**:
  - TCP 리스너: 반드시 루프백 `127.0.0.1:<port>` (기본 `24891`, `0.0.0.0` 바인딩 절대 금지).
  - Unix 소켓(선택): 부모 디렉토리 `0700`, 소켓 파일 `0600`.
- **타임아웃 계층 정합성 (실전 검증 값)**:
  - 클라이언트 `connect`: `0.4s` (브릿지 미연결 서버에서 지연 없이 빠른 실패)
  - 클라이언트 연결 후 응답 수신: `4.0s` (콜드 스타트·GUI 환경 갱신 재시도 수용)
  - 서버 클라이언트 핸들러 소켓 타임아웃: `5.0s`

---

## 3. 호스트 PC 로컬 클립보드 쓰기 규격 (재발 방지 핵심)

### 3.1 프로세스 누수 원천 차단
- Python v1.1.0에서는 `xclip`/`wl-copy`가 없는 Ubuntu 24.04 기본 데스크톱을 지원하기 위해 GTK3 헬퍼 프로세스를 실행했고, 이전 헬퍼 미종료 시 수백 개(2GB RAM)로 누적되는 이슈가 발생해 직전 헬퍼 즉시 교체 로직을 추가했습니다.
- **Go v2.0 권장 구현**:
  1. `pbcopy` / `wl-copy` / `xclip` / `xsel` / `clip.exe` CLI가 설치되어 있으면 우선 사용.
  2. 미설치 Linux GUI 환경에서는 **순수 Go X11 클라이언트(`github.com/jezek/xgb`)** 를 브릿지 데몬 고루틴 내부에 상주시켜 XWayland/X11 `CLIPBOARD` 셀렉션 소유권을 직접 유지합니다.
     - 외부 헬퍼 프로세스 생성 **0개**, 메모리 ~10MB 고정, `CGO_ENABLED=0` 100% 유지!
     - 새 복사 요청이 들어오면 내부 버퍼 문자열만 원자적으로 교체하면 즉시 반영됩니다.

### 3.2 재부팅 레이스 컨디션 방어 (`systemd --user`)
- **실전 장애 사례**: `WantedBy=default.target`으로 등록하면 재부팅 로그인 시 `graphical-session.target`이 `DISPLAY`·`XAUTHORITY`를 `systemd --user`로 export하기 약 2초 전에 브릿지가 먼저 기동되어 복사가 실패함.
- **필수 이중 안전장치**:
  1. **유닛 정렬**: `systemctl --user is-active --quiet graphical-session.target` 활성 환경에서는 `PartOf=graphical-session.target` + `After=graphical-session.target` + `WantedBy=graphical-session.target` 적용(비활성 경량 WM은 `default.target` 자동 폴백). 갱신 시 `daemon-reload` → `disable`(구 심볼릭 링크 제거) → `enable` → `restart` 순서 준수.
  2. **런타임 동적 동기화**: 브릿지 기동 직후 및 1차 클립보드 쓰기 실패 시 `systemctl --user show-environment`에서 화이트리스트 5개 키(`DISPLAY`, `WAYLAND_DISPLAY`, `XAUTHORITY`, `XDG_SESSION_TYPE`, `DBUS_SESSION_BUS_ADDRESS`)를 읽어 `os.Setenv` 갱신 후 1회 자동 재시도.

---

## 4. `~/.ssh/config` 다중 탭 무경고 `ControlMaster` 규격

- **실전 장애 사례**:
  - 단순 `RemoteForward 127.0.0.1:24891`만 설정하면, 동일 서버에 `#1`, `#2` 탭을 열 때 `#2`에서 `Warning: remote port forwarding failed for listen port 24891`이 발생하고, 이후 `#1`을 닫으면 `#2`의 포워딩이 완전히 소실되어 `[OSC52]`로 추락함.
  - 또한 Git 작업 계정(`git@...`) 및 SaaS Git 호스트(`github.com`, `gitlab.com`, `bitbucket.org`)에 `RemoteForward`가 적용되면 `git push/fetch` 시 경고 발생. 단, `!gitlab.*` 전면 차단 대신 `Match !user git`을 사용해 사내 GitLab 서버의 관리자 SSH 접속(`ymtech@gitlab.example.com` 등)에서는 클립보드 브릿지가 정상 동작하도록 지원.
- **확정된 무경고 `~/.ssh/config` 마커 블록 (`0600` 원자적 저장)**:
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
- **검증된 동작**:
  - `-F /dev/null`로 재귀 평가 방지, `-O check`로 죽은 소켓 파일 자동 배제.
  - `#1` 접속 → 마스터 생성 + `RemoteForward` 바인딩 / `#2` 접속 → 경고 0건 + 마스터 공유 / `#1` 종료 → `ControlPersist 60s`로 `#2` 생존 중 `24891` 유지.

---

## 5. `DA2` (`ESC[>c`) 터미널 OSC 52 지원 자동 판별 규격

TUI 시작 직전 1회 표준 Secondary Device Attributes(`ESC[>c`)를 질의해 응답(`ESC[><term_type>;<version>;<fw>c`)을 파싱합니다.

| 터미널 에뮬레이터 | 실제 DA2 응답 예시 | 판별 결과 (`osc52_supported`) | 비고 |
|---|---|---|---|
| Ubuntu 24.04 GNOME Terminal (`libvte 0.76`) | `\x1b[>61;7600;1c` | **`false`** | **주의**: VTE 0.76 기본 ID는 `65`가 아니라 **`61`**! 반드시 `(61, 65)` 둘 다 검사 |
| Terminator (`libvte 0.76`) | `\x1b[>65;7600;1c` / `61;7600;1c` | **`false`** | `version < 7800` → OSC 52 미지원 |
| 최신 GNOME Terminal / Terminator (`libvte 0.78+`) | `\x1b[>61;7800;1c` / `65;7800;1c` | **`true`** | `version >= 7800` → OSC 52 지원 |
| Konsole | `\x1b[>0;115;0c` | **`true`** | 무팝업 `[OSC52]` 지원 |
| Tabby / xterm.js / Kitty / WezTerm / iTerm2 / tmux | `0;...` / `1;...` / `84;...` | **`true`** | 무팝업 `[OSC52]` 지원 |
| 미응답 / 파싱 불가 | `""` | **`nil` (미상)** | `auto` 모드에서 안전 폴백(`COPY VIEW`) 오픈 |
