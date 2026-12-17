# 빌드 · 테스트 · 통합 번들 릴리스 가이드

본 문서는 `dockmon`의 로컬 개발 빌드, 품질 검증, 4개 플랫폼 정적 크로스 컴파일, 통합 번들(`.tar.gz`) 패키징 및 GitHub Actions 자동 릴리스 파이프라인을 정리합니다.

---

## 1. 로컬 빌드 및 품질 검증 (`Makefile`)

`Makefile`의 `VERSION`은 `git describe --tags` 기반으로 자동 산출됩니다(릴리스 태그 커밋은 `v2.0.5`, 태그 이후 개발 커밋은 `v2.0.5-dev` 형식).

```bash
# 1) 로컬 실행 바이너리 빌드 (CGO_ENABLED=0 정적 바이너리 -> ./bin/dockmon)
make build
./bin/dockmon --version

# 2) 정적 링크 검증 (외부 공유 라이브러리 .so 의존성 0건 확인)
make verify-static

# 3) 전체 품질 게이트 (go vet ./... + go test -race -count=1 ./...)
make check

# 4) 4개 플랫폼 통합 번들(.tar.gz) 패키징 및 무결성(SHA256SUMS·버전 일치) 검증
make bundle
make verify-bundle

# 5) 빌드 산출물 정리
make clean
```

---

## 2. 정적 크로스 컴파일 및 통합 번들 규격

모든 릴리스 바이너리는 `CGO_ENABLED=0`과 `-trimpath -ldflags="-s -w -X main.Version=... -X main.BuildDate=... -X main.Commit=..."`로 빌드되어, 외부 공유 라이브러리(`glibc`/`musl` 포함) 의존성이 전혀 없는 단일 정적 실행 파일로 생성됩니다.

### GitHub Releases 배포 에셋 매트릭스 (총 6종)
| 산출물 파일명 | 대상 환경 | 설명 |
| :--- | :--- | :--- |
| `dockmon-linux-amd64.tar.gz` | Linux x86_64 (Ubuntu 18.04+, Rocky/RHEL 7~10, Alpine) | 실행 바이너리 + 자동완성 + 후처리 + man 페이지 통합 번들 |
| `dockmon-linux-arm64.tar.gz` | Linux ARM64 (Graviton, OCI, Raspberry Pi 64-bit) | 실행 바이너리 + 자동완성 + 후처리 + man 페이지 통합 번들 |
| `dockmon-darwin-arm64.tar.gz` | Apple Silicon macOS | 실행 바이너리 + 자동완성 + 후처리 + man 페이지 통합 번들 |
| `dockmon-darwin-amd64.tar.gz` | Intel macOS | 실행 바이너리 + 자동완성 + 후처리 + man 페이지 통합 번들 |
| `install-dockmon.sh` | Linux / macOS | 부트스트랩 자동 설치 스크립트 |
| `SHA256SUMS` | 공통 | 위 5개 배포 파일의 `sha256sum` 체크섬 검증 파일 |

### 통합 번들(`.tar.gz`) 내부 구조
```text
./
├── dockmon                         # 정적 실행 바이너리 (0755)
├── dockmon.completion              # Bash Long-Option 자동완성 스크립트 (0644)
├── dockmon.post-install            # 로컬 PC용 SSH 클립보드 브릿지 후처리 스크립트 (0755)
└── man/
    ├── man1/
    │   └── dockmon.1               # 사용자 매뉴얼 (0644)
    └── man5/
        └── dockmon.conf.5          # 설정 파일 매뉴얼 (0644)
```

> 번들 패키징 시 동반 파일(`dockmon.completion`, `dockmon.post-install`, `man1/dockmon.1`, `man5/dockmon.conf.5`)의 버전 메타데이터에도 릴리스 태그 버전이 자동 주입되며, `make verify-bundle`에서 구조·권한·버전 일치 및 `SHA256SUMS`를 검증합니다.

---

## 3. GitHub Actions CI & Release 파이프라인

### 3.1 CI (`.github/workflows/ci.yml`)
- `main` 대상 PR 및 `main` 푸시 시 실행됩니다.
- `gofmt -l src` 포맷 검사, `_ =` 에러 묵살 차단 검사, `go vet ./...`, `go test -race -count=1 ./...` 및 4타겟 정적 크로스 빌드·`ldd` 정적 링크 검증을 수행합니다.

### 3.2 Release (`.github/workflows/release.yml`)
- `v*` Annotated 태그 푸시 시 자동 실행됩니다.
  ```bash
  git tag -a v2.0.x main -m "release(dockmon): v2.0.x - <요약>"
  git push origin v2.0.x
  ```
- 실행 단계:
  1. 품질 게이트(`gofmt`, `_ =` 검사, `go vet`, `go test -race`) 검증
  2. 4개 플랫폼 `CGO_ENABLED=0` 정적 크로스 빌드 및 `ldd` 정적 링크 확인
  3. 통합 번들(`.tar.gz`) 패키징, 동반 파일 릴리스 버전 주입, `SHA256SUMS` 생성 및 `make verify-bundle` 검증
  4. GitHub Release 자동 생성 및 6개 에셋 업로드

---

## 4. 폐쇄망(Air-Gapped) 서버 배포 방법

인터넷이 차단된 폐쇄망 서버에서는 사전에 내려받은 플랫폼별 번들에서 `dockmon` 단일 바이너리만 복사해 실행 권한을 부여하면 별도 런타임이나 라이브러리 설치 없이 즉시 동작합니다.

```bash
tar -xzf dockmon-linux-amd64.tar.gz ./dockmon
scp dockmon user@airgapped-server:~/.local/bin/dockmon
ssh user@airgapped-server 'chmod +x ~/.local/bin/dockmon && dockmon --version'
```
