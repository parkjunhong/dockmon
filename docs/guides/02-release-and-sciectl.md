# 크로스 빌드 · GitHub Releases · `sciectl` 배포 연계 가이드

본 문서는 Go 기반 `dockmon v2.0`을 **단일 정적 바이너리(`CGO_ENABLED=0`)** 로 크로스 컴파일해 GitHub Releases로 자동 배포하고, 기존 `shellscripts` 저장소의 `sciectl` 도구와 매끄럽게 연계하는 전략을 정리합니다.

---

## 1. 로컬 및 CI 크로스 컴파일 규격

모든 타겟 바이너리는 `CGO_ENABLED=0`과 `-trimpath -ldflags="-s -w ..."`를 적용해 외부 라이브러리 의존성을 완전히 제거하고 바이너리 크기를 최적화합니다.

```bash
# 예시: Linux amd64 정적 바이너리 빌드
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath \
  -ldflags="-s -w -X main.Version=v2.1.0 -X main.BuildDate=$(date +%Y.%m.%d)" \
  -o dist/raw/dockmon-linux-amd64 ./src/cmd/dockmon
```

### 표준 릴리스 통합 번들(`.tar.gz`) 매트릭스
| 타겟 OS / 아키텍처 | 산출물 파일명 | 주요 대상 환경 |
|---|---|---|
| `linux/amd64` | `dockmon-linux-amd64.tar.gz` | Ubuntu 18.04~24.04+, Rocky/RHEL 7~10, Alpine (x86_64) |
| `linux/arm64` | `dockmon-linux-arm64.tar.gz` | ARM64 클라우드(Graviton/OCI), Raspberry Pi 64-bit |
| `darwin/arm64` | `dockmon-darwin-arm64.tar.gz` | Apple Silicon macOS |
| `darwin/amd64` | `dockmon-darwin-amd64.tar.gz` | Intel macOS |
| 부트스트랩 설치 | `install-dockmon.sh` | `sciectl` 미설치 환경용 개인 환경 자동 설치 스크립트 |
| 체크섬 | `SHA256SUMS` | 위 5개 배포 파일의 `sha256sum` 무결성 검증용 |

### 번들(`.tar.gz`) 내부 구조 규격
```text
./
├── dockmon                         # 실행 바이너리 (0755)
├── dockmon.completion              # Bash 자동완성 스크립트 (0644)
├── dockmon.post-install            # sciectl 훅 규격 준수 후처리 스크립트 (0755)
└── man/
    ├── man1/
    │   └── dockmon.1               # (0644)
    └── man5/
        └── dockmon.conf.5          # (0644)
```

### 정적 링크 검증 (CI 필수 체크)
```bash
# Linux 바이너리가 동적 공유 라이브러리에 의존하지 않는지 검증
ldd dist/raw/dockmon-linux-amd64 2>&1 | grep -qiE "not a dynamic executable|statically linked"
```

---

## 2. GitHub Actions 자동 릴리스 흐름

태그(`v2.0.0` 등) 푸시 시 `.github/workflows/release.yml`이 자동으로 다음 단계를 수행하도록 설계합니다.

1. `go vet ./...` 및 `go test -race ./...` 전수 통과 검증
2. 4개 타겟(`linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`) `CGO_ENABLED=0` 정적 크로스 빌드 및 `ldd` 정적 링크 검증
3. 플랫폼별 통합 번들(`dockmon-<os>-<arch>.tar.gz`) 패키징 및 내부 파일 구조(`make verify-bundle`) 검증
4. `sha256sum` 기반 `SHA256SUMS` 생성 및 무결성 검증
5. GitHub Releases 자동 생성 및 6개 배포 에셋(4개 `.tar.gz` 번들 + `install-dockmon.sh` + `SHA256SUMS`) 첨부

---

## 3. 기존 `sciectl` (`shellscripts`) 연계 전략

기존 사용자들이 익숙한 `sciectl` 워크플로우를 깨지 않고 Go 바이너리를 설치·업데이트할 수 있도록 **2단계 전환 전략**을 권장합니다.

### 방안 A (권장): `shellscripts`에 `install-dockmon` 래퍼/인스톨러 연계
- `shellscripts/env/installers/`(또는 `docker/dockmon` 릴리스 메타)에서 `parkjunhong/dockmon` GitHub Releases 최신 태그를 조회:
  1. `uname -s` / `uname -m`으로 OS·아키텍처 자동 판별 (`x86_64` → `amd64`, `aarch64`/`arm64` → `arm64`)
  2. `dockmon-<os>-<arch>` + `SHA256SUMS` 다운로드 및 무결성 검증
  3. `~/.local/bin/dockmon` (또는 `/usr/local/bin/dockmon`)에 `0755` 배치 + `dockmon.completion`, `man1`/`man5` 동시 설치
  4. 로컬 데스크톱 호스트인 경우 `dockmon --setup-ssh-bridge` 자동 호출 (원격 SSH 세션에서는 건너뜀)

### 방안 B: 폐쇄망 서버 직접 배포 (무의존 1파일 복사)
- 인터넷이 차단된 폐쇄망 서버에서는 사전에 내려받은 `dockmon-linux-amd64` 파일 1개만 복사하면 즉시 실행됩니다:
  ```bash
  scp dockmon-linux-amd64 user@airgapped-server:~/.local/bin/dockmon
  ssh user@airgapped-server 'chmod +x ~/.local/bin/dockmon && dockmon --version'
  ```
- Python `v1.1.0`의 `DOCKMON1` 브릿지 프로토콜과 100% 호환되므로, **호스트 PC가 Go `v2.0`이고 작업 서버가 Python `v1.1.0`이거나 그 반대인 혼재 전환 기간에도 원격 SSH 클립보드 복사가 끊김 없이 상호 호환**됩니다!
