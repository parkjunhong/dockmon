// =======================================
// @author : parkjunhong77@gmail.com
// @title : htop 스타일 테이블 컬럼 노출·순서 편집 모달(F2/c)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
)

// ColumnConfigModal은 htop 스타일 좌측(ACTIVE)/우측(AVAILABLE) 분할로
// 테이블 컬럼의 노출 여부와 출력 순서를 편집하는 모달입니다.
type ColumnConfigModal struct {
	TableName    string
	ConfigPath   string
	Columns      []config.ColumnSpec
	Side         int // 0: ACTIVE, 1: AVAILABLE
	IdxActive    int
	IdxAvail     int
	ScrollActive int
	ScrollAvail  int

	lastSplitX int
	lastListH  int
	listStartY int
	lastRect   PanelRect
}

// NewColumnConfigModal은 지정된 테이블과 현재 컬럼 목록의 복사본으로 ColumnConfigModal을 생성합니다.
func NewColumnConfigModal(tableName string, columns []config.ColumnSpec, configPath string) *ColumnConfigModal {
	copied := make([]config.ColumnSpec, len(columns))
	copy(copied, columns)
	return &ColumnConfigModal{
		TableName:  tableName,
		ConfigPath: configPath,
		Columns:    copied,
	}
}

func (m *ColumnConfigModal) splitLists() (active, avail []config.ColumnSpec) {
	sorted := make([]config.ColumnSpec, len(m.Columns))
	copy(sorted, m.Columns)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Order < sorted[j].Order
	})
	for _, c := range sorted {
		if c.Visible {
			active = append(active, c)
		} else {
			avail = append(avail, c)
		}
	}
	return active, avail
}

func (m *ColumnConfigModal) syncOrders(active, avail []config.ColumnSpec) {
	combined := make([]config.ColumnSpec, 0, len(active)+len(avail))
	combined = append(combined, active...)
	combined = append(combined, avail...)
	for i := range combined {
		combined[i].Order = i + 1
	}
	m.Columns = combined
}

// Render는 좌측 대시보드 영역(areaW) 내부에 ColumnConfigModal을 그립니다.
func (m *ColumnConfigModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 78, 20)
	m.lastRect = rect
	m.listStartY = rect.Y + 3

	FillRect(screen, rect, theme.ModalBg)
	title := fmt.Sprintf("COLUMN CONFIGURATION - %s", strings.ToUpper(m.TableName))
	DrawBox(screen, rect, theme.BorderFocus, title, theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	halfW := innerW / 2
	rightW := maxInt(1, innerW-halfW-1)
	m.lastSplitX = rect.X + 1 + halfW

	DrawString(screen, rect.X+1, rect.Y+1, PadDisplay(" Config: "+m.ConfigPath, innerW), theme.Dim)

	leftHdrStyle := theme.ColHeader
	rightHdrStyle := theme.ColHeader
	if m.Side == 0 {
		leftHdrStyle = theme.TabActive
	} else {
		rightHdrStyle = theme.TabActive
	}
	DrawString(screen, rect.X+1, rect.Y+2, PadDisplay(" ACTIVE COLUMNS (Order: Top->R)", halfW), leftHdrStyle)
	DrawString(screen, m.lastSplitX, rect.Y+2, "│", theme.Border)
	DrawString(screen, m.lastSplitX+1, rect.Y+2, PadDisplay(" AVAILABLE COLUMNS", rightW), rightHdrStyle)

	active, avail := m.splitLists()
	m.IdxActive = clampIndex(m.IdxActive, len(active))
	m.IdxAvail = clampIndex(m.IdxAvail, len(avail))

	listH := maxInt(1, rect.H-5)
	m.lastListH = listH
	m.ScrollActive = clampScroll(m.IdxActive, m.ScrollActive, listH, len(active))
	m.ScrollAvail = clampScroll(m.IdxAvail, m.ScrollAvail, listH, len(avail))

	for row := 0; row < listH; row++ {
		y := m.listStartY + row
		aIdx := m.ScrollActive + row
		if aIdx < len(active) {
			txt := fmt.Sprintf(" [x] %d. %s", aIdx+1, active[aIdx].Label)
			st := theme.ModalBg
			if m.Side == 0 && aIdx == m.IdxActive {
				st = theme.RowSelected
			}
			DrawString(screen, rect.X+1, y, PadDisplay(txt, halfW), st)
		} else {
			DrawString(screen, rect.X+1, y, strings.Repeat(" ", halfW), theme.ModalBg)
		}

		DrawString(screen, m.lastSplitX, y, "│", theme.Border)

		vIdx := m.ScrollAvail + row
		if vIdx < len(avail) {
			txt := fmt.Sprintf(" [ ] %s", avail[vIdx].Label)
			st := theme.Dim
			if m.Side == 1 && vIdx == m.IdxAvail {
				st = theme.RowSelected
			}
			DrawString(screen, m.lastSplitX+1, y, PadDisplay(txt, rightW), st)
		} else {
			DrawString(screen, m.lastSplitX+1, y, strings.Repeat(" ", rightW), theme.ModalBg)
		}
	}

	footer := " [↑/↓/L-Click] 선택  [Space/R-Click] 설정·해제  [u/d] 순서  [r] 초기화  [Enter] 저장  [Esc] 취소 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 저장 확정 여부)를 반환합니다.
func (m *ColumnConfigModal) HandleKey(ev *tcell.EventKey, defaults []config.ColumnSpec) (keepOpen bool, saved bool) {
	if ev == nil {
		return true, false
	}
	active, avail := m.splitLists()
	m.IdxActive = clampIndex(m.IdxActive, len(active))
	m.IdxAvail = clampIndex(m.IdxAvail, len(avail))

	switch ev.Key() {
	case tcell.KeyEscape:
		return false, false
	case tcell.KeyEnter:
		return false, true
	case tcell.KeyTab, tcell.KeyBacktab, tcell.KeyLeft, tcell.KeyRight:
		m.Side = 1 - m.Side
		return true, false
	case tcell.KeyUp:
		m.moveActiveOrAvail(-1, len(active), len(avail))
		return true, false
	case tcell.KeyDown:
		m.moveActiveOrAvail(1, len(active), len(avail))
		return true, false
	case tcell.KeyPgUp:
		m.moveOrder(-1, active, avail)
		return true, false
	case tcell.KeyPgDn:
		m.moveOrder(1, active, avail)
		return true, false
	case tcell.KeyRune:
		switch normalizeModalShortcut(ev.Rune()) {
		case 'q', 'Q':
			return false, false
		case 'k', 'K':
			m.moveActiveOrAvail(-1, len(active), len(avail))
		case 'j', 'J':
			m.moveActiveOrAvail(1, len(active), len(avail))
		case ' ':
			m.toggleCurrent(active, avail)
		case 'u', 'U':
			m.moveOrder(-1, active, avail)
		case 'd', 'D':
			m.moveOrder(1, active, avail)
		case 'r', 'R':
			copied := make([]config.ColumnSpec, len(defaults))
			copy(copied, defaults)
			m.Columns = copied
			m.IdxActive = 0
			m.IdxAvail = 0
			m.ScrollActive = 0
			m.ScrollAvail = 0
		}
	}
	return true, false
}

// HandleClick은 마우스 좌클릭으로 좌측(ACTIVE)/우측(AVAILABLE) 포커스 및 항목을 선택합니다.
func (m *ColumnConfigModal) HandleClick(x, y int) bool {
	if !m.lastRect.Contains(x, y) {
		return false
	}
	if m.lastSplitX <= 0 {
		return true
	}
	active, avail := m.splitLists()
	row := y - m.listStartY
	if x < m.lastSplitX {
		m.Side = 0
		if row >= 0 && row < m.lastListH {
			idx := m.ScrollActive + row
			if idx >= 0 && idx < len(active) {
				m.IdxActive = idx
			}
		}
	} else if x > m.lastSplitX {
		m.Side = 1
		if row >= 0 && row < m.lastListH {
			idx := m.ScrollAvail + row
			if idx >= 0 && idx < len(avail) {
				m.IdxAvail = idx
			}
		}
	}
	return true
}

// HandleRightClick은 좌측 항목 해제, 우측 항목 설정을 마우스 우클릭으로 즉시 수행합니다.
func (m *ColumnConfigModal) HandleRightClick(x, y int) bool {
	if !m.lastRect.Contains(x, y) || m.lastSplitX <= 0 {
		return false
	}
	row := y - m.listStartY
	if row < 0 || row >= m.lastListH {
		return true
	}
	active, avail := m.splitLists()
	if x < m.lastSplitX {
		m.Side = 0
		idx := m.ScrollActive + row
		if idx >= 0 && idx < len(active) {
			m.IdxActive = idx
			m.toggleCurrent(active, avail)
		}
	} else if x > m.lastSplitX {
		m.Side = 1
		idx := m.ScrollAvail + row
		if idx >= 0 && idx < len(avail) {
			m.IdxAvail = idx
			m.toggleCurrent(active, avail)
		}
	}
	return true
}

// HandleWheel은 마우스 커서 위치 측 리스트를 스크롤합니다(포커스 Side는 유지).
func (m *ColumnConfigModal) HandleWheel(x, delta int) {
	active, avail := m.splitLists()
	targetSide := m.Side
	if m.lastSplitX > 0 {
		if x < m.lastSplitX {
			targetSide = 0
		} else if x > m.lastSplitX {
			targetSide = 1
		}
	}
	if targetSide == 0 && len(active) > 0 {
		m.IdxActive = clampIndex(m.IdxActive+delta, len(active))
	} else if targetSide == 1 && len(avail) > 0 {
		m.IdxAvail = clampIndex(m.IdxAvail+delta, len(avail))
	}
}

func (m *ColumnConfigModal) moveActiveOrAvail(delta, activeLen, availLen int) {
	if m.Side == 0 {
		m.IdxActive = clampIndex(m.IdxActive+delta, activeLen)
	} else {
		m.IdxAvail = clampIndex(m.IdxAvail+delta, availLen)
	}
}

func (m *ColumnConfigModal) toggleCurrent(active, avail []config.ColumnSpec) {
	if m.Side == 0 && len(active) > 1 && m.IdxActive < len(active) {
		target := active[m.IdxActive]
		target.Visible = false
		active = append(active[:m.IdxActive], active[m.IdxActive+1:]...)
		avail = append(avail, target)
		m.syncOrders(active, avail)
		m.IdxActive = clampIndex(m.IdxActive, len(active))
	} else if m.Side == 1 && len(avail) > 0 && m.IdxAvail < len(avail) {
		target := avail[m.IdxAvail]
		target.Visible = true
		avail = append(avail[:m.IdxAvail], avail[m.IdxAvail+1:]...)
		active = append(active, target)
		m.syncOrders(active, avail)
		m.IdxAvail = clampIndex(m.IdxAvail, len(avail))
	}
}

func (m *ColumnConfigModal) moveOrder(delta int, active, avail []config.ColumnSpec) {
	if m.Side != 0 || len(active) <= 1 {
		return
	}
	i := m.IdxActive
	next := i + delta
	if next < 0 || next >= len(active) {
		return
	}
	active[i], active[next] = active[next], active[i]
	m.IdxActive = next
	m.syncOrders(active, avail)
}

func clampIndex(idx, n int) int {
	if n <= 0 {
		return 0
	}
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}
