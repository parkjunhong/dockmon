# `dockmon` Go v2.0 문서 허브 (Handover Guide)

이 디렉토리는 기존 Python 기반 `dockmon v1.1.0 (2026.12.15.3)`에서 **Go 기반 `dockmon v2.0`** 으로 전환 개발하기 위한 아키텍처·명세·디자인·로드맵 문서의 공식 저장소입니다.

---

## 문서 디렉토리 구조

```text
docs/
├── README.md                                 # 현재 문서 (인덱스 및 새 대화방 착수 가이드)
├── architecture/
│   ├── 01-go-migration-analysis.md           # Go 전환 기술 분석 (서버 무의존 배포, UI·성능 향상, 라이브러리 선정)
│   ├── 02-project-structure.md               # Go 프로젝트 디렉토리 구조, 패키지 책임 및 의존성 규칙
│   └── 03-python-to-go-mapping.md            # Python v1.1.0 (43개 클래스) -> Go 패키지 1:1 매핑
├── specs/
│   ├── 01-feature-parity-checklist.md        # v1.1.0 전체 기능·단축키·CLI·설정 패리티 체크리스트
│   └── 02-clipboard-and-ssh-bridge.md        # 원격 SSH 클립보드 브릿지·DA2·ControlMaster·systemd 명세
├── design/
│   └── 01-ui-theme-and-layout.md             # 24-bit TrueColor 테마, 5패널 레이아웃, 마우스·모달 UX 설계
└── guides/
    ├── 01-development-roadmap.md             # Phase 0~6 단계별 개발 마일스톤 및 품질 게이트
    └── 02-release-and-sciectl.md             # GitHub Actions 크로스 빌드·Releases 및 sciectl 연계 가이드
```

---

## 새 대화방 개발 착수 가이드 (Quick Handover)

새로운 대화방에서 Go 버전 `dockmon` 개발을 시작할 때 아래 순서로 문서를 읽으면 기존 논의 배경과 실전 노하우를 100% 복원할 수 있습니다.

1. **배경 및 기술 스택 확인**: [architecture/01-go-migration-analysis.md](architecture/01-go-migration-analysis.md)
2. **디렉토리·패키지 경계 파악**: [architecture/02-project-structure.md](architecture/02-project-structure.md)
3. **구현 단계 선택**: [guides/01-development-roadmap.md](guides/01-development-roadmap.md) (Phase 0 `go.mod` 초기화부터 순차 진행)
4. **기능 구현 시 필수 참조**:
   - Python 원본 로직 참조가 필요할 때: [architecture/03-python-to-go-mapping.md](architecture/03-python-to-go-mapping.md)
   - 기능 누락 여부 점검: [specs/01-feature-parity-checklist.md](specs/01-feature-parity-checklist.md)
   - 클립보드·SSH·DA2 재발 방지 규격: [specs/02-clipboard-and-ssh-bridge.md](specs/02-clipboard-and-ssh-bridge.md)
   - UI 색상·레이아웃·모달 규격: [design/01-ui-theme-and-layout.md](design/01-ui-theme-and-layout.md)

### 이관 기준 스냅샷 정보
- **원본 저장소**: `/home/parkjunhong/dev/bashshell-projects/github/shellscripts/docker/dockmon`
- **원본 최종 버전**: `v1.1.0 (2026.12.15.3)` (커밋 `8249560`, `12,670줄`)
- **호스트 Go 환경**: `go 1.27.4 (linux/amd64)` (프로젝트 `go.mod` 최소 호환 타겟은 `go 1.23+` 권장)
- **CLI 공통 원칙**: **Long Option 전용**(`--help`, `--version`, `--interval` 등 — Short Option `-h`, `-v` 일절 금지), `config.json` v1 스키마 하위 호환 유지
