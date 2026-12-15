// =======================================
// @author : parkjunhong77@gmail.com
// @title : 마우스 우클릭 플로팅 컨텍스트 메뉴 모달
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

// ContextMenuItem은 우클릭 컨텍스트 메뉴의 단일 항목입니다.
type ContextMenuItem struct {
	Key     rune
	Label   string
	Enabled bool
	Danger  bool
	Action  func()
}

// ContextMenuModal은 마우스 우클릭 위치 인근에 표시되는 플로팅 컨텍스트 메뉴입니다.
type ContextMenuModal struct {
	Title       string
	Items       []ContextMenuItem
	AnchorX     int
	AnchorY     int
	SelectedIdx int

	lastRect PanelRect
}

// NewContextMenuModal은 우클릭 좌표(anchorX, anchorY)에 표시할 ContextMenuModal을 생성합니다.
func NewContextMenuModal(title string, items []ContextMenuItem, anchorX, anchorY int) *ContextMenuModal {
	copied := make([]ContextMenuItem, len(items))
	copy(copied, items)
	sel := 0
	for i, it := range copied {
		if it.Enabled {
			sel = i
			break
		}
	}
	return &ContextMenuModal{
		Title:       title,
		Items:       copied,
		AnchorX:     anchorX,
		AnchorY:     anchorY,
		SelectedIdx: sel,
	}
}

// Render는 좌측 대시보드 영역(areaW) 경계 안에서 앵커 위치 인근에 컨텍스트 메뉴를 그립니다.
func (m *ContextMenuModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	sw, sh := screen.Size()
	availW := sw
	if areaW > 0 && areaW < sw {
		availW = areaW
	}
	availW = maxInt(12, availW)

	contentW := maxInt(26, DisplayWidth(m.Title)+4)
	for _, it := range m.Items {
		w := DisplayWidth("  " + it.Label + "  ")
		if w > contentW {
			contentW = w
		}
	}
	mw := minInt(maxInt(10, availW-2), maxInt(28, contentW+2))
	mh := minInt(maxInt(3, sh-2), len(m.Items)+2)
	if mw < 10 || mh < 3 {
		return
	}

	mx := minInt(maxInt(0, m.AnchorX), maxInt(0, availW-mw))
	my := minInt(maxInt(1, m.AnchorY), maxInt(1, sh-mh-1))
	rect := PanelRect{Y: my, X: mx, H: mh, W: mw}
	m.lastRect = rect

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, m.Title, theme.TabActive)

	innerW := maxInt(1, mw-2)
	for i, item := range m.Items {
		y := my + 1 + i
		if y >= my+mh-1 {
			break
		}
		isSel := i == m.SelectedIdx && item.Enabled
		prefix := "  "
		if isSel {
			prefix = "> "
		}
		st := theme.ModalBg
		switch {
		case isSel:
			st = theme.RowSelected
		case !item.Enabled:
			st = theme.Dim
		case item.Danger:
			st = theme.ActionErr
		}
		DrawString(screen, mx+1, y, PadDisplay(prefix+item.Label, innerW), st)
	}
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 실행할 콜백)을 반환합니다.
func (m *ContextMenuModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, act func()) {
	if ev == nil {
		return true, nil
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		return false, nil
	case tcell.KeyUp:
		m.moveCursor(-1)
		return true, nil
	case tcell.KeyDown:
		m.moveCursor(1)
		return true, nil
	case tcell.KeyEnter:
		return m.triggerSelected()
	case tcell.KeyRune:
		r := normalizeModalShortcut(ev.Rune())
		if r == 'q' || r == 'Q' {
			return false, nil
		}
		if r == ' ' {
			return m.triggerSelected()
		}
		if r == 'k' || r == 'K' {
			m.moveCursor(-1)
			return true, nil
		}
		if r == 'j' || r == 'J' {
			m.moveCursor(1)
			return true, nil
		}
		lower := strings.ToLower(string(r))
		for _, item := range m.Items {
			if item.Key != 0 && strings.ToLower(string(item.Key)) == lower {
				if item.Enabled && item.Action != nil {
					return false, item.Action
				}
				return true, nil
			}
		}
	}
	return true, nil
}

// HandleClick은 좌클릭을 처리하고 (모달 유지 여부, 실행할 콜백)을 반환합니다.
// 메뉴 외부 클릭 시 모달을 닫습니다.
func (m *ContextMenuModal) HandleClick(x, y int) (keepOpen bool, act func()) {
	if !m.lastRect.Contains(x, y) {
		return false, nil
	}
	idx := y - (m.lastRect.Y + 1)
	if idx >= 0 && idx < len(m.Items) {
		item := m.Items[idx]
		if item.Enabled && item.Action != nil {
			m.SelectedIdx = idx
			return false, item.Action
		}
	}
	return true, nil
}

// HandleWheel은 마우스 휠로 메뉴 선택을 이동합니다.
func (m *ContextMenuModal) HandleWheel(delta int) {
	if delta < 0 {
		m.moveCursor(-1)
	} else {
		m.moveCursor(1)
	}
}

func (m *ContextMenuModal) moveCursor(dir int) {
	n := len(m.Items)
	if n == 0 {
		return
	}
	for step := 1; step <= n; step++ {
		cand := (m.SelectedIdx + dir*step + n*step) % n
		if m.Items[cand].Enabled {
			m.SelectedIdx = cand
			return
		}
	}
}

func (m *ContextMenuModal) triggerSelected() (bool, func()) {
	if m.SelectedIdx >= 0 && m.SelectedIdx < len(m.Items) {
		item := m.Items[m.SelectedIdx]
		if item.Enabled && item.Action != nil {
			return false, item.Action
		}
	}
	return true, nil
}
