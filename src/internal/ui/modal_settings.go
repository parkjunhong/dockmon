// =======================================
// @author : parkjunhong77@gmail.com
// @title : 프로그램 전체 설정(GeneralConfig + v2.0 4종 테마) 모달(F3/o)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"
	"math"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
)

type settingItem struct {
	key   string
	label string
	desc  string
}

var generalSettingItems = []settingItem{
	{"theme", "UI 색상 테마 (v2.0)", "tokyo-night / catppuccin-mocha / high-contrast / classic"},
	{"mouse_scroll_lines", "마우스 휠 스크롤 줄 수", "1 ~ 20 줄 (기본: 3)"},
	{"refresh_interval_sec", "화면 갱신 주기 (초)", "0.5 ~ 60.0 초 (기본: 1.0)"},
	{"show_all_containers", "중지 컨테이너 포함 표시", "ON: 전체 / OFF: 실행 중만"},
	{"show_all_images", "중간 레이어(<none>) 이미지 표시", "ON: 전체 / OFF: 제외"},
	{"split_ratio_vertical", "상/하 패널 분할 비율", "0.25 ~ 0.80 (기본: 0.55)"},
	{"split_ratio_horizontal", "좌/우 하단 패널 분할 비율", "0.25 ~ 0.75 (기본: 0.44)"},
	{"terminal_min_cols", "내부 터미널 최소 폭 (cols)", "0: 제한 해제 / 90~300 cols (기본: 140)"},
	{"split_ratio_terminal", "좌/우 내부 터미널 분할 비율", "0.35 ~ 0.75 (기본: 0.56)"},
	{"osc52_copy_popup", "OSC52 복사 시 팝업 표시", "AUTO(DA2 판별) / OFF(항상 생략) / ON(항상 표시)"},
	{"drag_select_action", "드래그 선택 완료 동작", "MENU(미니 메뉴) / AUTO(놓자마자 즉시 복사)"},
}

var themeOrder = []string{
	config.ThemeTokyoNight,
	config.ThemeCatppuccinMocha,
	config.ThemeHighContrast,
	config.ThemeClassic,
}

// GeneralSettingsModal은 GeneralConfig 전체(v2.0 4종 테마 포함)를 조회·편집·저장하는 모달입니다.
type GeneralSettingsModal struct {
	Draft      config.GeneralConfig
	ConfigPath string
	Index      int

	lastRect   PanelRect
	listStartY int
}

// NewGeneralSettingsModal은 현재 설정의 복사본으로 GeneralSettingsModal을 생성합니다.
func NewGeneralSettingsModal(current config.GeneralConfig, configPath string) *GeneralSettingsModal {
	return &GeneralSettingsModal{
		Draft:      current,
		ConfigPath: configPath,
	}
}

// Render는 좌측 대시보드 영역(areaW) 내부에 GeneralSettingsModal을 그립니다.
func (m *GeneralSettingsModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	// 테마 선택 중에는 드래프트 테마를 즉시 미리보기 적용
	previewTheme := ResolveTheme(m.Draft.Theme)
	if previewTheme.Name != "" {
		theme = previewTheme
	}

	rect := computeModalRect(screen, areaW, 82, len(generalSettingItems)+7)
	m.lastRect = rect
	m.listStartY = rect.Y + 3

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, "GENERAL SETTINGS (프로그램 전체 설정)", theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	DrawString(screen, rect.X+1, rect.Y+1, PadDisplay(" Config: "+m.ConfigPath, innerW), theme.Dim)

	labelW := 32
	valW := 28
	for i, item := range generalSettingItems {
		y := m.listStartY + i
		if y >= rect.Y+rect.H-3 {
			break
		}
		isSel := i == m.Index
		prefix := "  "
		if isSel {
			prefix = "> "
		}
		line := fmt.Sprintf("%s%s %s", prefix, PadDisplay(item.label, labelW), PadDisplay(m.formatValue(item.key), valW))
		st := theme.ModalBg
		if isSel {
			st = theme.RowSelected
		}
		DrawString(screen, rect.X+1, y, PadDisplay(line, innerW), st)
	}

	selDesc := generalSettingItems[clampIndex(m.Index, len(generalSettingItems))].desc
	DrawString(screen, rect.X+1, rect.Y+rect.H-3, PadDisplay(" 설명: "+selDesc, innerW), theme.Dim)

	footer := " [↑/↓] 항목  [←/→/+/-/Space] 값 변경  [r] 기본값 복원  [Enter] 저장  [Esc] 취소 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 저장할 GeneralConfig 포인터)를 반환합니다.
func (m *GeneralSettingsModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, saved *config.GeneralConfig) {
	if ev == nil {
		return true, nil
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		return false, nil
	case tcell.KeyEnter:
		cp := m.Draft
		return false, &cp
	case tcell.KeyUp:
		m.Index = maxInt(0, m.Index-1)
		return true, nil
	case tcell.KeyDown:
		m.Index = minInt(len(generalSettingItems)-1, m.Index+1)
		return true, nil
	case tcell.KeyLeft:
		m.adjust(-1)
		return true, nil
	case tcell.KeyRight:
		m.adjust(1)
		return true, nil
	case tcell.KeyRune:
		switch normalizeModalShortcut(ev.Rune()) {
		case 'q', 'Q':
			return false, nil
		case 'k', 'K':
			m.Index = maxInt(0, m.Index-1)
		case 'j', 'J':
			m.Index = minInt(len(generalSettingItems)-1, m.Index+1)
		case 'h', 'H', '-', '_':
			m.adjust(-1)
		case 'l', 'L', '+', '=', ' ':
			m.adjust(1)
		case 'r', 'R':
			m.Draft = config.DefaultGeneralConfig()
		}
	}
	return true, nil
}

// HandleClick은 마우스 좌클릭으로 설정 항목을 선택합니다.
func (m *GeneralSettingsModal) HandleClick(x, y int) bool {
	if !m.lastRect.Contains(x, y) {
		return false
	}
	rowIdx := y - m.listStartY
	if rowIdx >= 0 && rowIdx < len(generalSettingItems) {
		m.Index = rowIdx
	}
	return true
}

// HandleWheel은 마우스 휠로 설정 항목 포커스를 이동합니다.
func (m *GeneralSettingsModal) HandleWheel(delta int) {
	step := 1
	if delta < 0 {
		step = -1
	}
	m.Index = clampIndex(m.Index+step, len(generalSettingItems))
}

func (m *GeneralSettingsModal) formatValue(key string) string {
	switch key {
	case "theme":
		return fmt.Sprintf("< %s >", m.Draft.Theme)
	case "mouse_scroll_lines":
		return fmt.Sprintf("< %d lines >", m.Draft.MouseScrollLines)
	case "refresh_interval_sec":
		return fmt.Sprintf("< %.1fs >", m.Draft.RefreshIntervalSec)
	case "show_all_containers":
		if m.Draft.ShowAllContainers {
			return "< ON (전체) >"
		}
		return "< OFF (실행 중만) >"
	case "show_all_images":
		if m.Draft.ShowAllImages {
			return "< ON (전체) >"
		}
		return "< OFF (<none> 제외) >"
	case "split_ratio_vertical":
		return fmt.Sprintf("< %d%% (%.2f) >", int(math.Round(m.Draft.SplitRatioVertical*100)), m.Draft.SplitRatioVertical)
	case "split_ratio_horizontal":
		return fmt.Sprintf("< %d%% (%.2f) >", int(math.Round(m.Draft.SplitRatioHorizontal*100)), m.Draft.SplitRatioHorizontal)
	case "terminal_min_cols":
		if m.Draft.TerminalMinCols <= 0 {
			return "< 0 (제한 해제) >"
		}
		return fmt.Sprintf("< %d cols >", m.Draft.TerminalMinCols)
	case "split_ratio_terminal":
		return fmt.Sprintf("< %d%% (%.2f) >", int(math.Round(m.Draft.SplitRatioTerminal*100)), m.Draft.SplitRatioTerminal)
	case "osc52_copy_popup":
		switch m.Draft.OSC52CopyPopup {
		case config.OSC52PopupOff:
			return "< OFF (항상 생략) >"
		case config.OSC52PopupOn:
			return "< ON (항상 표시) >"
		default:
			return "< AUTO (자동 판별) >"
		}
	case "drag_select_action":
		if m.Draft.DragSelectAction == config.DragSelectAutoCopy {
			return "< AUTO (즉시 복사) >"
		}
		return "< MENU (미니 메뉴) >"
	default:
		return "-"
	}
}

func (m *GeneralSettingsModal) adjust(dir int) {
	key := generalSettingItems[clampIndex(m.Index, len(generalSettingItems))].key
	switch key {
	case "theme":
		cur := 0
		for i, t := range themeOrder {
			if t == m.Draft.Theme {
				cur = i
				break
			}
		}
		nxt := (cur + dir + len(themeOrder)) % len(themeOrder)
		m.Draft.Theme = themeOrder[nxt]
	case "mouse_scroll_lines":
		v := m.Draft.MouseScrollLines + dir
		if v < config.MinMouseScrollLines {
			v = config.MinMouseScrollLines
		}
		if v > config.MaxMouseScrollLines {
			v = config.MaxMouseScrollLines
		}
		m.Draft.MouseScrollLines = v
	case "refresh_interval_sec":
		cur := m.Draft.RefreshIntervalSec
		step := 1.0
		if cur < 5.0 || (cur == 5.0 && dir < 0) {
			step = 0.5
		}
		v := math.Round((cur+step*float64(dir))*10) / 10
		if v < config.MinRefreshInterval {
			v = config.MinRefreshInterval
		}
		if v > config.MaxRefreshInterval {
			v = config.MaxRefreshInterval
		}
		m.Draft.RefreshIntervalSec = v
	case "show_all_containers":
		m.Draft.ShowAllContainers = !m.Draft.ShowAllContainers
	case "show_all_images":
		m.Draft.ShowAllImages = !m.Draft.ShowAllImages
	case "split_ratio_vertical":
		v := math.Round((m.Draft.SplitRatioVertical+0.05*float64(dir))*100) / 100
		if v < config.MinSplitVertical {
			v = config.MinSplitVertical
		}
		if v > config.MaxSplitVertical {
			v = config.MaxSplitVertical
		}
		m.Draft.SplitRatioVertical = v
	case "split_ratio_horizontal":
		v := math.Round((m.Draft.SplitRatioHorizontal+0.04*float64(dir))*100) / 100
		if v < config.MinSplitHorizontal {
			v = config.MinSplitHorizontal
		}
		if v > config.MaxSplitHorizontal {
			v = config.MaxSplitHorizontal
		}
		m.Draft.SplitRatioHorizontal = v
	case "terminal_min_cols":
		cur := m.Draft.TerminalMinCols
		if dir > 0 {
			if cur <= 0 {
				m.Draft.TerminalMinCols = config.MinTerminalSafeCols
			} else {
				m.Draft.TerminalMinCols = minInt(config.MaxTerminalMinCols, cur+10)
			}
		} else {
			if cur <= config.MinTerminalSafeCols {
				m.Draft.TerminalMinCols = 0
			} else {
				m.Draft.TerminalMinCols = maxInt(config.MinTerminalSafeCols, cur-10)
			}
		}
	case "split_ratio_terminal":
		v := math.Round((m.Draft.SplitRatioTerminal+0.04*float64(dir))*100) / 100
		if v < config.MinSplitTerminal {
			v = config.MinSplitTerminal
		}
		if v > config.MaxSplitTerminal {
			v = config.MaxSplitTerminal
		}
		m.Draft.SplitRatioTerminal = v
	case "osc52_copy_popup":
		modes := []string{config.OSC52PopupAuto, config.OSC52PopupOff, config.OSC52PopupOn}
		cur := 0
		for i, md := range modes {
			if md == m.Draft.OSC52CopyPopup {
				cur = i
				break
			}
		}
		m.Draft.OSC52CopyPopup = modes[(cur+dir+len(modes))%len(modes)]
	case "drag_select_action":
		if m.Draft.DragSelectAction == config.DragSelectMenu {
			m.Draft.DragSelectAction = config.DragSelectAutoCopy
		} else {
			m.Draft.DragSelectAction = config.DragSelectMenu
		}
	}
}
