#!/usr/bin/env bash
# =======================================
# @author : parkjunhong77@gmail.com
# @title : sciectl 기반 dockmon 개인 환경 자동 설치 스크립트
# @license : Apache License 2.0
# @since : 2026-12-15
# @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
# @installation :
# 1. `sciectl` 미설치 환경에서 직접 실행하여 `sciectl` 기반으로 dockmon(바이너리·자동완성·man 페이지·post-install)을 설치합니다.
# =======================================
readonly SCRIPT_FILE_VERSION="2026.12.16.4"

set -euo pipefail

SCIECTL_URL="${DOCKMON_SCIECTL_URL:-https://raw.githubusercontent.com/parkjunhong/shellscripts/refs/heads/main/env/sciectl/sciectl}"
TOOL_NAME="${DOCKMON_SCIECTL_TOOL:-docker/dockmon}"
TARGET_SCOPE="${DOCKMON_TARGET_SCOPE:-local}"

print_help() {
  cat <<'EOF'
사용법: install-dockmon.sh [옵션]

sciectl을 임시 다운로드하여 dockmon(실행 바이너리, Bash 자동완성, man 페이지 및
post-install 훅)을 개인 환경(~/.local/bin) 또는 시스템 전역에 설치합니다.

옵션 (Long Option 전용):
  --target <local|global>   sciectl 설치 대상 범위 (기본값: local)
  --tool <tool-path>        sciectl 도구 경로 (기본값: docker/dockmon)
  --sciectl-url <url>       sciectl 다운로드 URL 재정의
  --script-version          설치 스크립트 버전 출력
  --help                    도움말 출력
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
    --target)
      TARGET_SCOPE="${2:?--target 값이 필요합니다 (local 또는 global)}"
      shift 2
      ;;
    --target=*)
      TARGET_SCOPE="${1#*=}"
      shift
      ;;
    --tool)
      TOOL_NAME="${2:?--tool 값이 필요합니다}"
      shift 2
      ;;
    --tool=*)
      TOOL_NAME="${1#*=}"
      shift
      ;;
    --sciectl-url)
      SCIECTL_URL="${2:?--sciectl-url 값이 필요합니다}"
      shift 2
      ;;
    --sciectl-url=*)
      SCIECTL_URL="${1#*=}"
      shift
      ;;
    *)
      printf "[ERROR] 알 수 없는 옵션입니다: %s (--help 참조)\n" "$1" >&2
      exit 1
      ;;
  esac
done

case "$TARGET_SCOPE" in
  local|global) ;;
  *)
    printf "[ERROR] --target 값은 'local' 또는 'global'이어야 합니다: %s\n" "$TARGET_SCOPE" >&2
    exit 1
    ;;
esac

if ! command -v curl >/dev/null 2>&1; then
  printf "[ERROR] curl 명령이 필요합니다.\n" >&2
  exit 1
fi

download_dir="/tmp/sciectl-init"
cleanup() {
  rm -rf "${download_dir}"
}
trap cleanup EXIT

mkdir -p "${download_dir}"

# 1) sciectl 다운로드 및 실행 권한 부여
curl -sfLo "${download_dir}/sciectl" "${SCIECTL_URL}"
chmod +x "${download_dir}/sciectl"

# 2) sciectl 기반으로 개인 환경 설치 (~/.local/bin, 사용자 자동완성 및 man 페이지 등록)
"${download_dir}/sciectl" install --tool "${TOOL_NAME}" --yes --target "${TARGET_SCOPE}" --force --no-update
