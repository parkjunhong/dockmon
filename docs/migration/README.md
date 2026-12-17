# Python → Go 이관 아카이브 (`docs/migration`)

이 디렉토리는 `dockmon`을 기존 Python 3 단일 스크립트(`v1.1.0`, `shellscripts/docker/dockmon`)에서 **Go 단일 정적 바이너리(`v2.0+`)** 로 전환 개발할 당시 작성된 기술 분석·매핑·패리티 체크리스트·로드맵 문서를 보존하는 이력 아카이브입니다.

> [!NOTE]
> 최신 `dockmon`의 사용법·아키텍처·기능 명세·빌드/릴리스 가이드는 상위 [docs/README.md](../README.md) 및 루트 [README.md](../../README.md)를 참조해 주세요.

## 수록 문서

| 번호 | 문서 | 설명 |
| :---: | :--- | :--- |
| 01 | [01-go-migration-analysis.md](01-go-migration-analysis.md) | Python `v1.1.0` (`12,670줄`) 프로파일링, `CGO_ENABLED=0` 무의존 배포 분석 및 Go 라이브러리 선정 배경 |
| 02 | [02-python-to-go-mapping.md](02-python-to-go-mapping.md) | Python `v1.1.0` 43개 클래스·핵심 모듈 → Go `src/internal/*` 패키지 1:1 이관 매핑표 |
| 03 | [03-feature-parity-checklist.md](03-feature-parity-checklist.md) | Python `v1.1.0` → Go `v2.0` 전체 기능·단축키·CLI·설정 패리티 검증 체크리스트 |
| 04 | [04-development-roadmap.md](04-development-roadmap.md) | Phase 0 ~ Phase 6 단계별 Go 전환 개발 로드맵 및 마일스톤 기록 |
