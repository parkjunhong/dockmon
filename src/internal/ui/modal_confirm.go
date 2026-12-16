// =======================================
// @author : parkjunhong77@gmail.com
// @title : 위험 작업 및 종료 전 2차 확인 모달(ConfirmActionModal / ConfirmQuitModal)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
)

// ConfirmActionModal은 실행·수정·삭제·종료 전 사용자 2차 확인을 받는 범용 팝업 모달입니다.
// 기본 선택은 안전하게 취소(Selected == 1)로 초기화됩니다.
type ConfirmActionModal struct {
	Title        string
	Lines        []string
	ConfirmLabel string
	CancelLabel  string
	Danger       bool
	Selected     int // 0: 확인, 1: 취소
	OnConfirm    func()

	lastRect PanelRect
	yesRect  PanelRect
	noRect   PanelRect
}

// NewConfirmActionModal은 기본 선택이 취소(1)인 ConfirmActionModal을 생성합니다.
func NewConfirmActionModal(
	title string,
	lines []string,
	confirmLabel string,
	cancelLabel string,
	danger bool,
	onConfirm func(),
) *ConfirmActionModal {
	if confirmLabel == "" {
		confirmLabel = "확인"
	}
	if cancelLabel == "" {
		cancelLabel = "취소"
	}
	copied := make([]string, len(lines))
	copy(copied, lines)
	return &ConfirmActionModal{
		Title:        title,
		Lines:        copied,
		ConfirmLabel: confirmLabel,
		CancelLabel:  cancelLabel,
		Danger:       danger,
		Selected:     1,
		OnConfirm:    onConfirm,
	}
}

// NewConfirmQuitModal은 프로그램 종료 2차 확인 모달을 생성합니다.
func NewConfirmQuitModal(onConfirm func()) *ConfirmActionModal {
	return NewConfirmActionModal(
		"CONFIRM EXIT",
		[]string{"", "dockmon을 종료하시겠습니까?"},
		"종료",
		"취소",
		true,
		onConfirm,
	)
}

// Render는 좌측 대시보드 영역(areaW) 내부에 2차 확인 모달을 그립니다.
func (m *ConfirmActionModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	sw, _ := screen.Size()
	availW := sw
	if areaW > 0 && areaW < sw {
		availW = areaW
	}
	desiredW := minInt(80, maxInt(50, availW-4))
	innerW := maxInt(20, minInt(availW, desiredW)-2)

	var wrapped []string
	for _, raw := range m.Lines {
		if raw == "" {
			wrapped = append(wrapped, "")
			continue
		}
		wrapped = append(wrapped, WrapDisplayText(raw, maxInt(16, innerW-4))...)
	}

	desiredH := maxInt(8, len(wrapped)+6)
	rect := computeModalRect(screen, areaW, desiredW, desiredH)
	m.lastRect = rect

	FillRect(screen, rect, theme.ModalBg)
	titleStyle := theme.TabActive
	if m.Danger {
		titleStyle = theme.HeaderErr
	}
	DrawBox(screen, rect, theme.BorderFocus, m.Title, titleStyle)

	boxInnerW := maxInt(1, rect.W-2)
	bodyH := maxInt(1, rect.H-5)
	for i := 0; i < minInt(bodyH, len(wrapped)); i++ {
		DrawString(screen, rect.X+2, rect.Y+1+i, PadDisplay(wrapped[i], maxInt(1, boxInnerW-2)), theme.ModalBg)
	}

	yesLbl := fmt.Sprintf(" [y] %s ", m.ConfirmLabel)
	noLbl := fmt.Sprintf(" [n] %s ", m.CancelLabel)
	yesW := DisplayWidth(yesLbl)
	noW := DisplayWidth(noLbl)
	const gap = 6
	btnY := rect.Y + rect.H - 3
	btnX := rect.X + 1 + maxInt(0, (boxInnerW-(yesW+gap+noW))/2)

	yesStyle := theme.Dim
	noStyle := theme.Dim
	if m.Selected == 0 {
		yesStyle = theme.RowSelected
	} else {
		noStyle = theme.RowSelected
	}
	DrawString(screen, btnX, btnY, yesLbl, yesStyle)
	DrawString(screen, btnX+yesW+gap, btnY, noLbl, noStyle)

	m.yesRect = PanelRect{Y: btnY, X: btnX, H: 1, W: yesW}
	m.noRect = PanelRect{Y: btnY, X: btnX + yesW + gap, H: 1, W: noW}

	footer := fmt.Sprintf(" [y] %s   [n/Esc] %s   [←/→ + Enter] 선택 ", m.ConfirmLabel, m.CancelLabel)
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, boxInnerW), theme.Footer)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 확인 확정 여부)를 반환합니다.
func (m *ConfirmActionModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, confirmed bool) {
	if ev == nil {
		return true, false
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		return false, false
	case tcell.KeyTab, tcell.KeyBacktab, tcell.KeyLeft, tcell.KeyRight:
		m.Selected = 1 - m.Selected
		return true, false
	case tcell.KeyEnter:
		return false, m.Selected == 0
	case tcell.KeyRune:
		switch normalizeModalShortcut(ev.Rune()) {
		case 'y', 'Y':
			return false, true
		case 'n', 'N', 'q', 'Q':
			return false, false
		}
	}
	return true, false
}

// HandleClick은 버튼 클릭을 처리하고 (모달 유지 여부, 확인 확정 여부)를 반환합니다.
func (m *ConfirmActionModal) HandleClick(x, y int) (keepOpen bool, confirmed bool) {
	if m.yesRect.Contains(x, y) {
		return false, true
	}
	if m.noRect.Contains(x, y) {
		return false, false
	}
	return true, false
}
