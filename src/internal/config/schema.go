// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon 설정 스키마, 기본값, 유효성 검증 및 경로 해석 정의
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

// Package config는 dockmon 설정 스키마, Python v1.1.0 하위 호환 로드·마이그레이션,
// 0600 권한 원자적 저장 및 다중 인스턴스 mtime 핫리로드를 제공합니다.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.15.3"

// ErrInvalidConfigFormat은 설정 파일의 최상위 JSON 구조가 객체가 아닐 때 반환됩니다.
var ErrInvalidConfigFormat = errors.New("설정 파일 최상위 구조는 JSON 객체여야 합니다")

// 애플리케이션 식별자 및 설정 스키마 메타데이터 상수입니다.
const (
	AppName       = "dockmon"
	AuthorEmail   = "parkjunhong77@gmail.com"
	SchemaVersion = 1
)

// 갱신 주기, 마우스 스크롤 및 내부 터미널 최소 폭의 허용 범위·기본값 상수입니다.
const (
	MinRefreshInterval     = 0.5
	MaxRefreshInterval     = 60.0
	DefaultRefreshInterval = 1.0

	MinMouseScrollLines     = 1
	MaxMouseScrollLines     = 20
	DefaultMouseScrollLines = 3

	MinTerminalSafeCols    = 90
	MaxTerminalMinCols     = 300
	DefaultTerminalMinCols = 140
)

// 패널 분할 비율의 허용 범위·기본값 상수입니다.
const (
	MinSplitVertical     = 0.25
	MaxSplitVertical     = 0.80
	DefaultSplitVertical = 0.55

	MinSplitHorizontal     = 0.25
	MaxSplitHorizontal     = 0.75
	DefaultSplitHorizontal = 0.44

	MinSplitTerminal     = 0.35
	MaxSplitTerminal     = 0.75
	DefaultSplitTerminal = 0.56
)

// 원격 SSH 클립보드 브릿지 TCP 포트 허용 범위·기본값 상수입니다.
const (
	MinBridgePort              = 1024
	MaxBridgePort              = 65535
	DefaultClipboardBridgePort = 24891
)

// OSC 52 복사 팝업 정책, 드래그 선택 액션, 테마 프리셋 및 테이블 식별자 상수입니다.
const (
	OSC52PopupAuto = "auto"
	OSC52PopupOff  = "off"
	OSC52PopupOn   = "on"

	DragSelectMenu     = "menu"
	DragSelectAutoCopy = "auto_copy"

	ThemeTokyoNight      = "tokyo-night"
	ThemeCatppuccinMocha = "catppuccin-mocha"
	ThemeHighContrast    = "high-contrast"
	ThemeClassic         = "classic"
	DefaultTheme         = ThemeTokyoNight

	TableContainers = "containers"
	TableImages     = "images"
	TableBridges    = "bridges"
)

// ColumnSpec은 테이블 컬럼의 표시 여부, 정렬 순서, 폭 비율을 정의합니다.
// 불변식: MinWidth >= 4, MaxWidth == 0 || MaxWidth >= MinWidth, Order >= 1.
// Python v1.1.0 config.json 스키마와 1:1 호환되며 순수 값 타입으로 복사 안전합니다.
type ColumnSpec struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Visible  bool    `json:"visible"`
	Order    int     `json:"order"`
	MinWidth int     `json:"min_width"`
	Weight   float64 `json:"weight"`
	MaxWidth int     `json:"max_width"`
}

// GeneralConfig는 프로그램 전역 설정을 정의합니다.
// 불변식: 모든 수치 필드는 상수로 정의된 허용 범위로 클램핑되며,
// 열거형 문자열 필드는 허용된 정책·테마 값 중 하나를 유지합니다.
// Python v1.1.0의 11개 키를 100% 계승하고 v2.0 신규 theme 키를 확장합니다.
type GeneralConfig struct {
	RefreshIntervalSec   float64 `json:"refresh_interval_sec"`
	ShowAllContainers    bool    `json:"show_all_containers"`
	ShowAllImages        bool    `json:"show_all_images"`
	SplitRatioVertical   float64 `json:"split_ratio_vertical"`
	SplitRatioHorizontal float64 `json:"split_ratio_horizontal"`
	MouseScrollLines     int     `json:"mouse_scroll_lines"`
	TerminalMinCols      int     `json:"terminal_min_cols"`
	SplitRatioTerminal   float64 `json:"split_ratio_terminal"`
	OSC52CopyPopup       string  `json:"osc52_copy_popup"`
	ClipboardBridgePort  int     `json:"clipboard_bridge_port"`
	DragSelectAction     string  `json:"drag_select_action"`
	Theme                string  `json:"theme"`
}

// DefaultGeneralConfig는 모든 필드가 표준 기본값으로 채워진 GeneralConfig를 반환합니다.
func DefaultGeneralConfig() GeneralConfig {
	return GeneralConfig{
		RefreshIntervalSec:   DefaultRefreshInterval,
		ShowAllContainers:    true,
		ShowAllImages:        true,
		SplitRatioVertical:   DefaultSplitVertical,
		SplitRatioHorizontal: DefaultSplitHorizontal,
		MouseScrollLines:     DefaultMouseScrollLines,
		TerminalMinCols:      DefaultTerminalMinCols,
		SplitRatioTerminal:   DefaultSplitTerminal,
		OSC52CopyPopup:       OSC52PopupAuto,
		ClipboardBridgePort:  DefaultClipboardBridgePort,
		DragSelectAction:     DragSelectMenu,
		Theme:                DefaultTheme,
	}
}

// DefaultContainerColumns는 [1] CONTAINERS 기본 컬럼 정의의 새 복사본을 반환합니다.
func DefaultContainerColumns() []ColumnSpec {
	return []ColumnSpec{
		{Key: "NAMES", Label: "NAMES", Visible: true, Order: 1, MinWidth: 18, Weight: 2.2, MaxWidth: 0},
		{Key: "STATUS", Label: "STATUS", Visible: true, Order: 2, MinWidth: 16, Weight: 0.6, MaxWidth: 26},
		{Key: "IMAGE", Label: "IMAGE", Visible: true, Order: 3, MinWidth: 24, Weight: 3.2, MaxWidth: 0},
		{Key: "PORTS", Label: "PORTS", Visible: true, Order: 4, MinWidth: 20, Weight: 2.8, MaxWidth: 0},
		{Key: "ID", Label: "CONTAINER ID", Visible: true, Order: 5, MinWidth: 12, Weight: 0.0, MaxWidth: 14},
		{Key: "COMMAND", Label: "COMMAND", Visible: false, Order: 6, MinWidth: 16, Weight: 1.8, MaxWidth: 0},
		{Key: "CREATED", Label: "CREATED", Visible: false, Order: 7, MinWidth: 13, Weight: 0.2, MaxWidth: 16},
		{Key: "NETWORKS", Label: "NETWORKS", Visible: false, Order: 8, MinWidth: 16, Weight: 1.6, MaxWidth: 0},
		{Key: "MOUNTS", Label: "MOUNTS", Visible: false, Order: 9, MinWidth: 18, Weight: 2.5, MaxWidth: 0},
		{Key: "SIZE", Label: "SIZE", Visible: false, Order: 10, MinWidth: 12, Weight: 0.3, MaxWidth: 22},
		{Key: "LAUNCH", Label: "LAUNCH", Visible: false, Order: 11, MinWidth: 9, Weight: 0.0, MaxWidth: 10},
	}
}

// DefaultImageColumns는 [2] IMAGES 기본 컬럼 정의의 새 복사본을 반환합니다.
func DefaultImageColumns() []ColumnSpec {
	return []ColumnSpec{
		{Key: "REPOSITORY", Label: "REPOSITORY", Visible: true, Order: 1, MinWidth: 22, Weight: 3.5, MaxWidth: 0},
		{Key: "TAG", Label: "TAG", Visible: true, Order: 2, MinWidth: 14, Weight: 2.0, MaxWidth: 0},
		{Key: "ID", Label: "IMAGE ID", Visible: true, Order: 3, MinWidth: 12, Weight: 0.0, MaxWidth: 14},
		{Key: "CREATED", Label: "CREATED", Visible: true, Order: 4, MinWidth: 13, Weight: 0.2, MaxWidth: 16},
		{Key: "DISK_USAGE", Label: "DISK USAGE", Visible: true, Order: 5, MinWidth: 11, Weight: 0.0, MaxWidth: 13},
		{Key: "EXTRA", Label: "EXTRA", Visible: true, Order: 6, MinWidth: 6, Weight: 0.0, MaxWidth: 8},
	}
}

// DefaultBridgeColumns는 [3] BRIDGE NETWORKS 기본 컬럼 정의의 새 복사본을 반환합니다.
func DefaultBridgeColumns() []ColumnSpec {
	return []ColumnSpec{
		{Key: "INTERFACE", Label: "INTERFACE", Visible: true, Order: 1, MinWidth: 16, Weight: 2.5, MaxWidth: 0},
		{Key: "IPV4", Label: "IPv4", Visible: true, Order: 2, MinWidth: 14, Weight: 0.0, MaxWidth: 16},
		{Key: "RX_TX", Label: "RX / TX", Visible: true, Order: 3, MinWidth: 20, Weight: 2.0, MaxWidth: 0},
		{Key: "SUBNET", Label: "SUBNET", Visible: false, Order: 4, MinWidth: 16, Weight: 0.3, MaxWidth: 20},
		{Key: "BRIDGE_DEV", Label: "BRIDGE DEV", Visible: false, Order: 5, MinWidth: 14, Weight: 0.3, MaxWidth: 18},
		{Key: "CONTAINERS", Label: "CONTAINERS", Visible: false, Order: 6, MinWidth: 10, Weight: 0.0, MaxWidth: 12},
		{Key: "ID", Label: "NETWORK ID", Visible: false, Order: 7, MinWidth: 12, Weight: 0.0, MaxWidth: 14},
		{Key: "DRIVER", Label: "DRIVER", Visible: false, Order: 8, MinWidth: 8, Weight: 0.0, MaxWidth: 10},
		{Key: "SCOPE", Label: "SCOPE", Visible: false, Order: 9, MinWidth: 8, Weight: 0.0, MaxWidth: 9},
		{Key: "TOTAL_TRAFFIC", Label: "TOTAL RX/TX", Visible: false, Order: 10, MinWidth: 20, Weight: 1.8, MaxWidth: 0},
	}
}

// DefaultColumns는 지정한 tableName(TableContainers, TableImages, TableBridges)의
// 기본 컬럼 정의 복사본을 반환합니다. 알 수 없는 이름은 브릿지 기본 컬럼으로 폴백합니다.
func DefaultColumns(tableName string) []ColumnSpec {
	switch tableName {
	case TableContainers:
		return DefaultContainerColumns()
	case TableImages:
		return DefaultImageColumns()
	default:
		return DefaultBridgeColumns()
	}
}

// IsValidOSC52Mode는 mode가 osc52_copy_popup 허용 값("auto", "off", "on")인지 반환합니다.
func IsValidOSC52Mode(mode string) bool {
	switch mode {
	case OSC52PopupAuto, OSC52PopupOff, OSC52PopupOn:
		return true
	default:
		return false
	}
}

// IsValidDragSelectAction은 action이 drag_select_action 허용 값("menu", "auto_copy")인지 반환합니다.
func IsValidDragSelectAction(action string) bool {
	switch action {
	case DragSelectMenu, DragSelectAutoCopy:
		return true
	default:
		return false
	}
}

// IsValidBridgePort는 port가 0(비활성) 또는 1024~65535 범위인지 반환합니다.
func IsValidBridgePort(port int) bool {
	return port == 0 || (port >= MinBridgePort && port <= MaxBridgePort)
}

// IsValidTheme는 theme가 v2.0 지원 테마 프리셋 중 하나인지 반환합니다.
func IsValidTheme(theme string) bool {
	switch theme {
	case ThemeTokyoNight, ThemeCatppuccinMocha, ThemeHighContrast, ThemeClassic:
		return true
	default:
		return false
	}
}

// ResolveDefaultConfigPath는 XDG_CONFIG_HOME 또는 홈 디렉토리 기준의 기본 config.json 경로를 반환합니다.
func ResolveDefaultConfigPath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, AppName, "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".config", AppName, "config.json")
	}
	return filepath.Join(home, ".config", AppName, "config.json")
}

// ResolveRegistryPath는 지정한 configPath와 동일한 디렉토리의 containers.json 영속 레지스트리 경로를 반환합니다.
// configPath가 비어 있으면 ResolveDefaultConfigPath의 부모 디렉토리를 사용합니다.
func ResolveRegistryPath(configPath string) string {
	resolved := ExpandPath(configPath)
	if resolved == "" {
		resolved = ResolveDefaultConfigPath()
	}
	return filepath.Join(filepath.Dir(resolved), "containers.json")
}

// ResolveClipboardBridgeSocketPath는 XDG_CACHE_HOME 또는 홈 디렉토리 기준의 기본 클립보드 브릿지 소켓 경로를 반환합니다.
func ResolveClipboardBridgeSocketPath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
		return filepath.Join(xdg, AppName, "clip.sock")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".cache", AppName, "clip.sock")
	}
	return filepath.Join(home, ".cache", AppName, "clip.sock")
}

// ExpandPath는 선두 '~' 홈 디렉토리 표기를 실제 사용자 홈 경로로 확장하여 반환합니다.
// 입력이 공백뿐이면 빈 문자열을 반환합니다.
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
