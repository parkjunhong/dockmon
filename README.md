# dockmon (Go v2.0)

> **Docker 컨테이너 · 이미지 · 브릿지 네트워크 실시간 모니터링/제어 + BSP 분할 내부 터미널 TUI 도구**

`dockmon`은 기존 Python 단일 스크립트(`v1.1.0`, `shellscripts/docker/dockmon`)에서 실전 검증된 UX와 운영 기능을 계승하고, **Go 단일 정적 바이너리(`CGO_ENABLED=0`) · Docker Engine API 직접 연동 · 24-bit TrueColor TUI · 네이티브 VT100 내부 터미널 · 순수 Go X11(`xgb`) SSH 클립보드 브릿지**로 전면 고도화한 차세대 도구입니다.

---

## 주요 기능 (v2.0)

- **대상 서버 추가 설치 0건 (`CGO_ENABLED=0`)**: 외부 공유 라이브러리(`.so`) 의존성 0개인 순수 정적 단일 바이너리 (`linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`)
- **Docker Engine API 직접 연동**: Rootful(`/var/run/docker.sock`) / Rootless(`$XDG_RUNTIME_DIR/docker.sock`) 자동 감지, `/events` 실시간 푸시, `systemd`/`docker compose` 역추적 및 `registry.json` 영속화, `/proc/net/dev` 실시간 RX/TX 트래픽 계측
- **5패널 TrueColor TUI & 10종 모달**: `[1] CONTAINERS`, `[2] IMAGES`(트리 그룹), `[3] BRIDGE NETWORKS`, `[4] NETWORK DETAIL`, `[5] TERMINAL` + 4종 테마(`tokyo-night`, `catppuccin-mocha`, `high-contrast`, `classic`) + 한글 2벌식 단축키 자동 정규화
- **Terminator 스타일 BSP 내부 터미널 (`[5]`)**: `creack/pty` + 네이티브 Go VT100/ANSI 에뮬레이터(TrueColor·전각 한글·`vim`/`htop` 대체 화면·1,000줄 스크롤백), `F4`/`F6`/`F7`/`F8`/`Shift+Alt+방향키`/`Ctrl+]`, 타이틀 드래그 도킹 반투명 프리뷰, `Ctrl + 좌클릭 드래그` 영역 한정 선택 메뉴
- **Write-Only SSH 클립보드 브릿지 (`DOCKMON1`)**: Python `v1.1.0`과 100% 프로토콜 호환, OS CLI + 순수 Go X11(`xgb`) 상주 백엔드(헬퍼 프로세스 0개), `ControlMaster auto` + `Match !exec` 무경고 `~/.ssh/config`, `DA2(61/65)` 자동 판별 및 전체폭 무테두리 `CopyBufferView(F9)`

---

## 빠른 시작 (빌드 · 설치 · 실행)

### 1. 소스에서 빌드
```bash
make build
./bin/dockmon --version
./bin/dockmon                # 대화형 TrueColor TUI 실행
./bin/dockmon --once         # 비대화형 1회 테이블 스냅샷
./bin/dockmon --once --format json
```

### 2. `sciectl` 기반 자동 설치
```bash
./scripts/install-dockmon.sh
```

### 3. 원격 SSH 무팝업 복사 설정 (로컬 데스크톱 PC에서 1회 실행)
```bash
dockmon --setup-ssh-bridge
# 또는
./install/dockmon.post-install
```

### 4. 품질 검증 및 4타겟 정적 통합 번들(`.tar.gz`) 빌드
```bash
make check          # go vet ./... + go test -race -count=1 ./... (9개 패키지)
make bundle         # linux/darwin x amd64/arm64 정적 빌드·검증 + .tar.gz 번들 + SHA256SUMS
make verify-bundle  # 번들 내부 구조(./dockmon, completion, post-install, man) 및 SHA256SUMS 검증
```

> [!NOTE]
> 모든 CLI 옵션은 **Long Option 전용**입니다(`--help`, `--version`, `--once`, `--interval` 등). 단일 하이픈 Short Option(`-h`, `-v`)은 의도적으로 거부됩니다. 전체 옵션과 단축키는 `man man/man1/dockmon.1` 및 `man man/man5/dockmon.conf.5`를 참고하세요.

---

## 프로젝트 문서 허브

| 분류 | 문서 | 설명 |
|---|---|---|
| **진입점** | [docs/README.md](docs/README.md) | 문서 전체 인덱스 및 개발 착수 가이드 |
| **아키텍처** | [docs/architecture/01-go-migration-analysis.md](docs/architecture/01-go-migration-analysis.md) | Go 전환 심층 기술 분석 (무의존 배포, UI/성능 향상, 라이브러리 선정) |
| **아키텍처** | [docs/architecture/02-project-structure.md](docs/architecture/02-project-structure.md) | 디렉토리·패키지 구조, 단방향 의존성 규칙, 개발·문서 규약 |
| **아키텍처** | [docs/architecture/03-python-to-go-mapping.md](docs/architecture/03-python-to-go-mapping.md) | Python `v1.1.0` → Go 패키지 1:1 이관 매핑표 |
| **기능 명세** | [docs/specs/01-feature-parity-checklist.md](docs/specs/01-feature-parity-checklist.md) | v1.1.0 전체 패널·단축키·마우스·모달·CLI·설정 100% 패리티 체크리스트 |
| **기능 명세** | [docs/specs/02-clipboard-and-ssh-bridge.md](docs/specs/02-clipboard-and-ssh-bridge.md) | `DOCKMON1` 프로토콜, `ControlMaster`+`Match !exec`, `DA2(61/65)`, `systemd --user` 명세 |
| **UI 설계** | [docs/design/01-ui-theme-and-layout.md](docs/design/01-ui-theme-and-layout.md) | 24-bit TrueColor 테마 팔레트, 5패널 레이아웃, 호버·드래그·모달 UX 설계 |
| **개발 가이드** | [docs/guides/01-development-roadmap.md](docs/guides/01-development-roadmap.md) | Phase 0 ~ Phase 6 단계별 개발 로드맵 및 검증 기준 |
| **배포 가이드** | [docs/guides/02-release-and-sciectl.md](docs/guides/02-release-and-sciectl.md) | GitHub Actions 크로스 빌드·Releases 자동화 및 `sciectl` 연계 전략 |

---

## 라이선스 및 제작자

- **Author**: `parkjunhong77@gmail.com`
- **License**: Apache License 2.0 ([LICENSE](LICENSE))
- **레거시 Python v1.1.0 원본**: `github.com/parkjunhong/shellscripts` (`docker/dockmon`)
