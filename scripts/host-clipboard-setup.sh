#!/usr/bin/env bash
# =======================================
# @author : parkjunhong77@gmail.com
# @title : 로컬 호스트 PC용 Write-Only SSH 클립보드 브릿지 구성 스크립트
# @license : Apache License 2.0
# @since : 2026-12-15
# @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
# @installation :
# 1. 로컬 데스크톱 PC에서 직접 실행하거나 `sciectl` post-install 훅으로 실행하십시오.
# =======================================
readonly SCRIPT_FILE_VERSION="2026.12.16.2"

set -euo pipefail

BRIDGE_PORT="${DOCKMON_CLIP_PORT:-24891}"
DOCKMON_BIN="${SCIECTL_DEST_BIN:-}"

print_help() {
  cat <<'EOF'
사용법: host-clipboard-setup.sh [옵션]

로컬 데스크톱 PC에서 dockmon Write-Only SSH 클립보드 브릿지(systemd --user)와
~/.ssh/config(ControlMaster + Match !exec + RemoteForward)를 자동 구성합니다.

옵션 (Long Option 전용):
  --port <port>       브릿지 루프백 TCP 포트 (기본값: 24891)
  --bin <path>        사용할 dockmon 바이너리 경로 지정
  --version           스크립트 버전 출력
  --help              도움말 출력
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --help)
      print_help
      exit 0
      ;;
    --version)
      printf "host-clipboard-setup.sh %s\n" "$SCRIPT_FILE_VERSION"
      exit 0
      ;;
    --port)
      if [[ $# -lt 2 ]]; then
        printf "[ERROR] --port 옵션에 포트 번호가 필요합니다.\n" >&2
        exit 1
      fi
      BRIDGE_PORT="$2"
      shift 2
      ;;
    --port=*)
      BRIDGE_PORT="${1#*=}"
      shift
      ;;
    --bin)
      if [[ $# -lt 2 ]]; then
        printf "[ERROR] --bin 옵션에 바이너리 경로가 필요합니다.\n" >&2
        exit 1
      fi
      DOCKMON_BIN="$2"
      shift 2
      ;;
    --bin=*)
      DOCKMON_BIN="${1#*=}"
      shift
      ;;
    *)
      printf "[ERROR] 알 수 없는 옵션입니다: %s (--help 참조)\n" "$1" >&2
      exit 1
      ;;
  esac
done

# 1) 원격 SSH 세션에서는 브릿지 데몬/SSH 클라이언트 설정을 건드리지 않고 종료
if [[ -n "${SSH_CONNECTION:-}" || -n "${SSH_TTY:-}" ]]; then
  printf "[INFO] 원격 SSH 세션이 감지되었습니다. 이 스크립트는 접속하는 로컬 데스크톱 PC에서 실행해 주세요.\n"
  exit 0
fi

# 2) GUI 디스플레이가 없는 헤드리스 Linux 서버에서는 건너뜀
if [[ "${OSTYPE:-}" != "darwin"* ]] && [[ -z "${DISPLAY:-}" && -z "${WAYLAND_DISPLAY:-}" ]]; then
  printf "[INFO] GUI 디스플레이(DISPLAY/WAYLAND_DISPLAY)가 감지되지 않아 브릿지 설정을 건너뜁니다.\n"
  exit 0
fi

# 3) dockmon 바이너리 탐색
if [[ -z "$DOCKMON_BIN" || ! -x "$DOCKMON_BIN" ]]; then
  for cand in \
    "$(command -v dockmon 2>/dev/null || true)" \
    "$HOME/.local/bin/dockmon" \
    "/usr/local/bin/dockmon" \
    "$HOME/bin/dockmon"; do
    if [[ -n "$cand" && -x "$cand" ]]; then
      DOCKMON_BIN="$cand"
      break
    fi
  done
fi

if [[ -z "$DOCKMON_BIN" || ! -x "$DOCKMON_BIN" ]]; then
  printf "[ERROR] 실행 가능한 dockmon 바이너리를 찾을 수 없습니다. 먼저 dockmon을 설치하거나 --bin <경로>를 지정해 주세요.\n" >&2
  exit 1
fi

printf "[INFO] dockmon 바이너리(%s)로 SSH 클립보드 브릿지를 구성합니다 (포트: %s)...\n" "$DOCKMON_BIN" "$BRIDGE_PORT"
exec "$DOCKMON_BIN" --setup-ssh-bridge --bridge-port "$BRIDGE_PORT"
