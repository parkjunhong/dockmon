// =======================================
// @author : parkjunhong77@gmail.com
// @title : [3] BRIDGE NETWORKS 생성/수정 입력 폼 및 실시간 CIDR 검증 모달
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
	"github.com/parkjunhong/dockmon/src/internal/network"
)

var bridgeFieldLabels = []string{
	"Network Name     ",
	"Bridge Dev (선택)",
	"Subnet (CIDR)    ",
	"Gateway (IPv4)   ",
}

// BridgeFormModal은 브릿지 네트워크 생성([N/n]) 및 수정([E/e]) 입력 폼과 실시간 검증을 담당합니다.
type BridgeFormModal struct {
	Title        string
	IsEdit       bool
	ExcludeNetID string
	Existing     []network.BridgeNetworkRecord
	HostRoutes   []network.HostRoute
	Values       [4]string
	ActiveField  int
	Errors       []string

	lastRect   PanelRect
	fieldStart int
}

// NewBridgeFormModal은 브릿지 생성 또는 수정용 BridgeFormModal을 생성합니다.
func NewBridgeFormModal(
	isEdit bool,
	initial network.BridgeForm,
	excludeNetID string,
	existing []network.BridgeNetworkRecord,
	hostRoutes []network.HostRoute,
) *BridgeFormModal {
	title := "CREATE BRIDGE NETWORK"
	if isEdit {
		title = "EDIT BRIDGE NETWORK"
	}
	copiedExist := make([]network.BridgeNetworkRecord, len(existing))
	copy(copiedExist, existing)
	copiedRoutes := make([]network.HostRoute, len(hostRoutes))
	copy(copiedRoutes, hostRoutes)

	m := &BridgeFormModal{
		Title:        title,
		IsEdit:       isEdit,
		ExcludeNetID: excludeNetID,
		Existing:     copiedExist,
		HostRoutes:   copiedRoutes,
		Values: [4]string{
			initial.Name,
			initial.BridgeDev,
			initial.Subnet,
			initial.Gateway,
		},
	}
	return m
}

// Form은 현재 입력 필드를 network.BridgeForm 구조체로 반환합니다.
func (m *BridgeFormModal) Form() network.BridgeForm {
	return network.BridgeForm{
		Name:      strings.TrimSpace(m.Values[0]),
		BridgeDev: strings.TrimSpace(m.Values[1]),
		Subnet:    strings.TrimSpace(m.Values[2]),
		Gateway:   strings.TrimSpace(m.Values[3]),
	}
}

// Render는 좌측 대시보드 영역(areaW) 내부에 BridgeFormModal을 그립니다.
func (m *BridgeFormModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	desiredH := 13 + minInt(4, len(m.Errors))
	rect := computeModalRect(screen, areaW, 80, desiredH)
	m.lastRect = rect
	m.fieldStart = rect.Y + 2

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, m.Title, theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	fieldW := maxInt(20, innerW-24)

	for i, lbl := range bridgeFieldLabels {
		y := m.fieldStart + i*2
		if y >= rect.Y+rect.H-3 {
			break
		}
		isAct := i == m.ActiveField
		lblStyle := theme.ColHeader
		valStyle := theme.ModalBg
		valText := m.Values[i]
		if isAct {
			lblStyle = theme.TabActive
			valStyle = theme.RowSelected
			valText += "_"
		}
		DrawString(screen, rect.X+2, y, lbl+" : ", lblStyle)
		DrawString(screen, rect.X+22, y, PadDisplay(valText, fieldW), valStyle)
	}

	errY := m.fieldStart + len(bridgeFieldLabels)*2
	if len(m.Errors) > 0 {
		for i, errMsg := range m.Errors {
			if errY+i >= rect.Y+rect.H-2 {
				break
			}
			DrawString(screen, rect.X+2, errY+i, PadDisplay("! "+SanitizeText(errMsg), maxInt(1, innerW-2)), theme.StatusDown)
		}
	} else if errY < rect.Y+rect.H-2 {
		hint := "예: Name=app-net, Dev=br-app0(선택), Subnet=172.31.255.0/24, GW=172.31.255.1"
		DrawString(screen, rect.X+2, errY, PadDisplay(hint, maxInt(1, innerW-2)), theme.Dim)
	}

	footer := " [Tab/↑/↓] 필드 이동   [Backspace/Ctrl+U] 삭제   [Enter] 검증·제출   [Esc] 취소 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 검증 통과된 BridgeForm 포인터)를 반환합니다.
func (m *BridgeFormModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, submitted *network.BridgeForm) {
	if ev == nil {
		return true, nil
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		return false, nil
	case tcell.KeyTab, tcell.KeyDown:
		m.ActiveField = (m.ActiveField + 1) % len(m.Values)
		return true, nil
	case tcell.KeyBacktab, tcell.KeyUp:
		m.ActiveField = (m.ActiveField + len(m.Values) - 1) % len(m.Values)
		return true, nil
	case tcell.KeyCtrlU:
		m.Values[m.ActiveField] = ""
		m.Errors = nil
		return true, nil
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		cur := []rune(m.Values[m.ActiveField])
		if len(cur) > 0 {
			m.Values[m.ActiveField] = string(cur[:len(cur)-1])
		}
		m.Errors = nil
		return true, nil
	case tcell.KeyEnter:
		form := m.Form()
		errs := network.ValidateBridgeForm(form, m.Existing, m.HostRoutes, m.ExcludeNetID)
		if len(errs) > 0 {
			m.Errors = errs
			return true, nil
		}
		return false, &form
	case tcell.KeyRune:
		r := ev.Rune()
		if r >= 32 && r != 127 {
			m.Values[m.ActiveField] += string(r)
			m.Errors = nil
		}
		return true, nil
	}
	return true, nil
}

// HandleClick은 폼 필드 클릭 시 해당 필드로 포커스를 이동합니다.
func (m *BridgeFormModal) HandleClick(x, y int) bool {
	if !m.lastRect.Contains(x, y) {
		return false
	}
	for i := range m.Values {
		if y == m.fieldStart+i*2 {
			m.ActiveField = i
			break
		}
	}
	return true
}
