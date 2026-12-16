// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon Long Option 전용 CLI 인자 파서, 버전 포맷터 및 도움말 출력기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/parkjunhong/dockmon/src/internal/config"
)

// 아래 빌드 메타데이터 변수는 빌드 시 -ldflags "-X main.Version=... -X main.BuildDate=... -X main.Commit=..."
// 주입 전용으로만 사용하며 런타임 중 변경하지 않습니다.
var (
	Version   = "v2.1.0-dev"
	BuildDate = ""
	Commit    = "unknown"
)

const (
	docsURL   = "https://github.com/parkjunhong/dockmon/blob/main/README.md"
	issuesURL = "https://github.com/parkjunhong/dockmon/issues"
)

// CLI 인자 파싱 및 실행 전제 조건 검증 시 반환되는 센티넬 오류입니다.
var (
	// ErrInvalidOption은 정의되지 않은 옵션, 단일 하이픈 Short Option 또는 위치 인자가 전달되었을 때 반환됩니다.
	ErrInvalidOption = errors.New("알 수 없는 옵션입니다")
	// ErrMissingOptionValue는 값을 필요로 하는 옵션에 인자가 누락되었을 때 반환됩니다.
	ErrMissingOptionValue = errors.New("옵션 값이 누락되었습니다")
	// ErrInvalidOptionValue는 옵션 값의 형식이나 허용 범위가 올바르지 않을 때 반환됩니다.
	ErrInvalidOptionValue = errors.New("옵션 값이 유효하지 않습니다")
	// ErrNotTTY는 대화형 TUI 실행 시 표준 입출력이 TTY가 아닐 때 반환됩니다.
	ErrNotTTY = errors.New("대화형 터미널(TTY)이 아닙니다")
)

// CLIOptions는 Long Option 전용 CLI 파싱 결과를 담는 불변 설정 구조체입니다.
// 불변식: ParseArgs가 nil 오류와 함께 반환한 인스턴스의 모든 수치·열거 필드는 유효 범위 내에 있습니다.
type CLIOptions struct {
	Interval         *float64
	MouseScrollLines *int
	ConfigPath       string
	RunningOnly      bool
	NoDanglingImages bool
	Once             bool
	Format           string
	ClipboardBridge  bool
	BridgePort       *int
	BridgeSocket     string
	SetupSSHBridge   bool
	Verbose          bool
	Version          bool
	Help             bool
}

// FormatVersionTitle은 상단 헤더 및 --version 출력에 사용하는 표준 버전 문자열을 반환합니다.
// BuildDate가 주입되지 않았으면 FileVersion 상수를 기본 날짜 메타로 사용합니다.
func FormatVersionTitle() string {
	meta := strings.TrimSpace(BuildDate)
	if meta == "" {
		meta = FileVersion
	}
	commit := strings.TrimSpace(Commit)
	if commit != "" && commit != "unknown" {
		if meta != "" {
			meta = fmt.Sprintf("%s, %s", meta, commit)
		} else {
			meta = commit
		}
	}
	if meta == "" {
		return fmt.Sprintf("%s %s", config.AppName, Version)
	}
	return fmt.Sprintf("%s %s (%s)", config.AppName, Version, meta)
}

// ParseArgs는 Long Option 전용 규격으로 argv를 파싱하고 값의 형식 및 허용 범위를 검증합니다.
// 단일 하이픈 Short Option(-h, -v 등)이나 위치 인자가 포함되면 ErrInvalidOption을,
// 값이 누락되면 ErrMissingOptionValue를, 범위·형식 위반 시 ErrInvalidOptionValue를 래핑해 반환합니다.
func ParseArgs(argv []string) (*CLIOptions, error) {
	opts := &CLIOptions{
		Format: "table",
	}

	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if !strings.HasPrefix(arg, "--") || arg == "--" {
			return nil, fmt.Errorf("%w: %s", ErrInvalidOption, arg)
		}

		name := arg
		var val string
		hasEq := false
		if eqIdx := strings.IndexByte(arg, '='); eqIdx >= 0 {
			name = arg[:eqIdx]
			val = arg[eqIdx+1:]
			hasEq = true
		}

		nextValue := func() (string, error) {
			if hasEq {
				if val == "" {
					return "", fmt.Errorf("%s 옵션에 값이 필요합니다: %w", name, ErrMissingOptionValue)
				}
				return val, nil
			}
			if i+1 >= len(argv) || strings.HasPrefix(argv[i+1], "--") {
				return "", fmt.Errorf("%s 옵션에 값이 필요합니다: %w", name, ErrMissingOptionValue)
			}
			i++
			return argv[i], nil
		}

		requireNoValue := func() error {
			if hasEq {
				return fmt.Errorf("%s 옵션은 값을 받지 않습니다: %w", name, ErrInvalidOptionValue)
			}
			return nil
		}

		switch name {
		case "--help":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.Help = true
		case "--version":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.Version = true
		case "--verbose":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.Verbose = true
		case "--running-only":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.RunningOnly = true
		case "--no-dangling-images":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.NoDanglingImages = true
		case "--once":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.Once = true
		case "--clipboard-bridge":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.ClipboardBridge = true
		case "--setup-ssh-bridge":
			if err := requireNoValue(); err != nil {
				return nil, err
			}
			opts.SetupSSHBridge = true
		case "--interval":
			raw, err := nextValue()
			if err != nil {
				return nil, err
			}
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("--interval 값은 %.1f ~ %.1f 초 사이의 숫자여야 합니다: %w", config.MinRefreshInterval, config.MaxRefreshInterval, ErrInvalidOptionValue)
			}
			opts.Interval = &v
		case "--mouse-scroll-lines":
			raw, err := nextValue()
			if err != nil {
				return nil, err
			}
			v, err := strconv.Atoi(raw)
			if err != nil {
				return nil, fmt.Errorf("--mouse-scroll-lines 값은 %d ~ %d 사이 정수여야 합니다: %w", config.MinMouseScrollLines, config.MaxMouseScrollLines, ErrInvalidOptionValue)
			}
			opts.MouseScrollLines = &v
		case "--config":
			raw, err := nextValue()
			if err != nil {
				return nil, err
			}
			opts.ConfigPath = raw
		case "--format":
			raw, err := nextValue()
			if err != nil {
				return nil, err
			}
			opts.Format = strings.ToLower(strings.TrimSpace(raw))
		case "--bridge-port":
			raw, err := nextValue()
			if err != nil {
				return nil, err
			}
			v, err := strconv.Atoi(raw)
			if err != nil {
				return nil, fmt.Errorf("--bridge-port 값은 0(비활성) 또는 1024 ~ 65535 사이 정수여야 합니다: %w", ErrInvalidOptionValue)
			}
			opts.BridgePort = &v
		case "--bridge-socket":
			raw, err := nextValue()
			if err != nil {
				return nil, err
			}
			opts.BridgeSocket = raw
		default:
			return nil, fmt.Errorf("%w: %s", ErrInvalidOption, arg)
		}
	}

	if opts.Help || opts.Version {
		return opts, nil
	}

	if opts.Interval != nil && (*opts.Interval < config.MinRefreshInterval || *opts.Interval > config.MaxRefreshInterval) {
		return nil, fmt.Errorf("--interval 값은 %.1f ~ %.1f 초 사이여야 합니다: %w", config.MinRefreshInterval, config.MaxRefreshInterval, ErrInvalidOptionValue)
	}
	if opts.MouseScrollLines != nil && (*opts.MouseScrollLines < config.MinMouseScrollLines || *opts.MouseScrollLines > config.MaxMouseScrollLines) {
		return nil, fmt.Errorf("--mouse-scroll-lines 값은 %d ~ %d 사이 정수여야 합니다: %w", config.MinMouseScrollLines, config.MaxMouseScrollLines, ErrInvalidOptionValue)
	}
	if opts.BridgePort != nil && !config.IsValidBridgePort(*opts.BridgePort) {
		return nil, fmt.Errorf("--bridge-port 값은 0(비활성) 또는 1024 ~ 65535 사이 정수여야 합니다: %w", ErrInvalidOptionValue)
	}
	if opts.Format != "table" && opts.Format != "json" {
		return nil, fmt.Errorf("--format 값은 'table' 또는 'json' 이어야 합니다 (%s): %w", opts.Format, ErrInvalidOptionValue)
	}

	return opts, nil
}

// WriteHelp는 표준 Long Option 사용법 및 TUI 단축키 안내를 출력 대상 w에 기록합니다.
func WriteHelp(w io.Writer) {
	fmt.Fprintf(w, `사용법: %s [OPTIONS]

설명:
  터미널 분할 환경(Terminator, tmux 등)에서 Rootful 및 Rootless Docker의
  컨테이너, 이미지, 브릿지 네트워크(실시간 RX/TX 및 연결 컨테이너)를
  실시간으로 모니터링·제어하는 Go 단일 정적 바이너리 TUI 도구입니다.

옵션 (Long Option 전용):
  --interval <초>          화면 및 데이터 갱신 주기 지정 (기본값: 1.0, 범위: 0.5 ~ 60.0)
  --mouse-scroll-lines <N> 마우스 휠 1틱당 스크롤 줄 수 지정 (기본값: 3, 범위: 1 ~ 20)
  --config <경로>          사용자 지정 설정 파일(config.json) 경로 지정
                           (기본값: $XDG_CONFIG_HOME/dockmon/config.json 또는 ~/.config/dockmon/config.json)
  --running-only           실행 중인 컨테이너만 표시 (기본값: 중지 포함 전체 컨테이너 표시)
  --no-dangling-images     중간 레이어(<none>) 이미지 제외 (기본값: 전체 이미지 표시)
  --once                   TUI를 열지 않고 현재 스냅샷을 1회 출력 후 종료
  --format <table|json>    --once 모드 출력 형식 지정 (기본값: table)
  --clipboard-bridge       로컬 데스크톱용 Write-Only SSH 클립보드 브릿지 데몬 실행
  --bridge-port <PORT>     클립보드 브릿지 루프백 TCP 포트 지정 (기본값: 24891, 0: 비활성)
  --bridge-socket <PATH>   클립보드 브릿지 Unix 소켓 경로 지정 (선택)
  --setup-ssh-bridge       로컬 PC에 systemd --user 브릿지 및 ~/.ssh/config RemoteForward 설정
  --verbose                진단용 상세 로그를 표준 에러(stderr)로 출력
  --version                버전 정보 출력 후 종료
  --help                   이 도움말을 출력하고 종료

TUI 단축키:
  Tab / Shift+Tab          패널 포커스 정방향 / 역방향 전환 ([1/2] <-> [3] <-> [4] <-> [5])
  1 / 2 / 3 / 4 / 5        [1] 컨테이너 / [2] 이미지 / [3] 브릿지 / [4] 상세 / [5] 내부 터미널 이동
  마우스 좌클릭             패널·탭·행 선택, 컬럼 헤더 클릭 정렬 토글(▲/▼), Issues 배지 클릭 안내
  마우스 휠 상/하           커서 위치 패널·내부 터미널 및 모달 상/하 스크롤 (기본 3줄, 포커스 변경 없음)
  마우스 우클릭             [1]~[5] 컨텍스트 메뉴 열기, 컬럼 설정(F2/c) 좌측 해제·우측 설정
  ↑ / ↓ / PgUp / PgDn      행 선택 및 스크롤 이동
  Shift+방향키 / Ctrl+←→   패널 상하 높이 및 좌우 분할 폭 조절 (config.json 자동 저장)
  Ctrl + 좌클릭 드래그     [1]~[5] 영역 한정 텍스트 선택 (선택 메뉴 / 자동 복사)
  Enter / y / F9           Inspect 상세 팝업 / 즉시 복사 / 전체폭 무테두리 COPY VIEW
  F2 (c) / F3 (o)          htop 스타일 컬럼 설정 / 프로그램 일반 설정(테마 포함)
  F4 / F6 / F7 / F8        내부 터미널([5]) 토글 / 가로분할 / 세로분할 / 순환 이동 (Ctrl+] 탈출)
  [1] S/R/D/X/L            컨테이너 Start / Restart / Down / Stop / 실시간 로그
  [2] P/D/t/Space          이미지 Pull / Delete / 트리·플랫 전환 / 그룹 접기·펼치기
  [3] N/E/D                브릿지 네트워크 Create / Modify / Delete
  q                        종료 확인 팝업 열기

예시:
  %s
  %s --interval 2.0 --running-only
  %s --once --format json

문서 및 이슈/개선 요청:
  README : %s
  Issues : %s
`, config.AppName, config.AppName, config.AppName, config.AppName, docsURL, issuesURL)
}
