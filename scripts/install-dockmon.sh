#!/usr/bin/env bash
# =======================================
# @author : parkjunhong77@gmail.com
# @title : dockmon v2.0 GitHub Releases 정적 바이너리 설치 및 sciectl 연계 스크립트
# @license : Apache License 2.0
# @since : 2026-12-15
# @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
# @installation :
# 1. 직접 실행 또는 `sciectl` 인스톨러에서 호출하여 OS/아키텍처별 정적 바이너리를 설치합니다.
# =======================================
readonly SCRIPT_FILE_VERSION="2026.12.15.8"

set -euo pipefail

REPO="${DOCKMON_REPO:-parkjunhong/dockmon}"
TARGET_VERSION="latest"
PREFIX="${DOCKMON_PREFIX:-$HOME/.local}"
BRIDGE_PORT="${DOCKMON_CLIP_PORT:-24891}"
SETUP_BRIDGE="true"

print_help() {
  cat <<'EOF'
사용법: install-dockmon.sh [옵션]

GitHub Releases에서 현재 OS/아키텍처용 dockmon 정적 바이너리(CGO_ENABLED=0)와
동반 파일(completion, man1/man5)을 내려받아 SHA256 무결성 검증 후 설치합니다.

옵션 (Long Option 전용):
  --version <tag>       설치할 릴리스 태그 (예: v2.0.0, 기본값: latest)
  --prefix <dir>        설치 루트 디렉토리 (기본값: ~/.local -> bin/dockmon)
  --repo <owner/repo>   GitHub 저장소 지정 (기본값: parkjunhong/dockmon)
  --bridge-port <port>  로컬 PC 브릿지 설정 시 사용할 포트 (기본값: 24891)
  --no-bridge-setup     로컬 PC 자동 --setup-ssh-bridge 호출 건너뛰기
  --script-version      설치 스크립트 버전 출력
  --help                도움말 출력
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --help)
      print_help
      exit 0
      ;;
    --script-version)
      printf "install-dockmon.sh %s\n" "$SCRIPT_FILE_VERSION"
      exit 0
      ;;
    --version)
      TARGET_VERSION="${2:?--version 값이 필요합니다}"
      shift 2
      ;;
    --version=*)
      TARGET_VERSION="${1#*=}"
      shift
      ;;
    --prefix)
      PREFIX="${2:?--prefix 값이 필요합니다}"
      shift 2
      ;;
    --prefix=*)
      PREFIX="${1#*=}"
      shift
      ;;
    --repo)
      REPO="${2:?--repo 값이 필요합니다}"
      shift 2
      ;;
    --repo=*)
      REPO="${1#*=}"
      shift
      ;;
    --bridge-port)
      BRIDGE_PORT="${2:?--bridge-port 값이 필요합니다}"
      shift 2
      ;;
    --bridge-port=*)
      BRIDGE_PORT="${1#*=}"
      shift
      ;;
    --no-bridge-setup)
      SETUP_BRIDGE="false"
      shift
      ;;
    *)
      printf "[ERROR] 알 수 없는 옵션입니다: %s (--help 참조)\n" "$1" >&2
      exit 1
      ;;
  esac
done

detect_platform() {
  local raw_os raw_arch os arch
  raw_os="$(uname -s)"
  raw_arch="$(uname -m)"

  case "$raw_os" in
    Linux)  os="linux" ;;
    Darwin) os="darwin" ;;
    *)
      printf "[ERROR] 지원하지 않는 OS입니다: %s\n" "$raw_os" >&2
      exit 1
      ;;
  esac

  case "$raw_arch" in
    x86_64|amd64)   arch="amd64" ;;
    aarch64|arm64)  arch="arm64" ;;
    *)
      printf "[ERROR] 지원하지 않는 CPU 아키텍처입니다: %s\n" "$raw_arch" >&2
      exit 1
      ;;
  esac

  printf "%s-%s" "$os" "$arch"
}

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --connect-timeout 10 -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    printf "[ERROR] curl 또는 wget이 필요합니다.\n" >&2
    exit 1
  fi
}

verify_sha256() {
  local file_path="$1"
  local sums_path="$2"
  local asset_name="$3"
  local expected actual

  expected="$(awk -v name="$asset_name" '$2 == name || $2 == ("*" name) {print $1; exit}' "$sums_path")"
  if [[ -z "$expected" ]]; then
    printf "[ERROR] SHA256SUMS에서 %s 항목을 찾을 수 없습니다.\n" "$asset_name" >&2
    exit 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file_path" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file_path" | awk '{print $1}')"
  else
    printf "[ERROR] sha256sum 또는 shasum 도구가 필요합니다.\n" >&2
    exit 1
  fi

  if [[ "$actual" != "$expected" ]]; then
    printf "[ERROR] SHA256 무결성 검증 실패 (%s): expected=%s actual=%s\n" "$asset_name" "$expected" "$actual" >&2
    exit 1
  fi
  printf "[OK] SHA256 무결성 검증 통과: %s\n" "$asset_name"
}

PLATFORM="$(detect_platform)"
ASSET="dockmon-${PLATFORM}"

if [[ "$TARGET_VERSION" == "latest" ]]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${TARGET_VERSION}"
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

printf "[INFO] 다운로드 시작: %s (%s)\n" "$ASSET" "$BASE_URL"
download_file "${BASE_URL}/${ASSET}" "${TMP_DIR}/${ASSET}"
download_file "${BASE_URL}/SHA256SUMS" "${TMP_DIR}/SHA256SUMS"
verify_sha256 "${TMP_DIR}/${ASSET}" "${TMP_DIR}/SHA256SUMS" "$ASSET"

BIN_DIR="${PREFIX}/bin"
MAN1_DIR="${PREFIX}/share/man/man1"
MAN5_DIR="${PREFIX}/share/man/man5"
COMP_DIR="${PREFIX}/share/bash-completion/completions"

mkdir -p "$BIN_DIR" "$MAN1_DIR" "$MAN5_DIR" "$COMP_DIR"
install -m 0755 "${TMP_DIR}/${ASSET}" "${BIN_DIR}/dockmon"
printf "[OK] 바이너리 설치 완료: %s/dockmon\n" "$BIN_DIR"

# 동반 파일(completion, man1/man5) 선택 다운로드 (존재 시 설치)
if download_file "${BASE_URL}/dockmon.completion" "${TMP_DIR}/dockmon.completion" 2>/dev/null; then
  install -m 0644 "${TMP_DIR}/dockmon.completion" "${COMP_DIR}/dockmon"
  printf "[OK] Bash 자동완성 설치 완료: %s/dockmon\n" "$COMP_DIR"
fi
if download_file "${BASE_URL}/dockmon.1" "${TMP_DIR}/dockmon.1" 2>/dev/null; then
  install -m 0644 "${TMP_DIR}/dockmon.1" "${MAN1_DIR}/dockmon.1"
fi
if download_file "${BASE_URL}/dockmon.conf.5" "${TMP_DIR}/dockmon.conf.5" 2>/dev/null; then
  install -m 0644 "${TMP_DIR}/dockmon.conf.5" "${MAN5_DIR}/dockmon.conf.5"
fi

"${BIN_DIR}/dockmon" --version

if [[ "$SETUP_BRIDGE" == "true" ]]; then
  "${BIN_DIR}/dockmon" --setup-ssh-bridge --bridge-port "$BRIDGE_PORT" || true
fi
