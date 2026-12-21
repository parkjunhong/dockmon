// =======================================
// @author : parkjunhong77@gmail.com
// @title : [5] BSP 내부 터미널 제어, 정밀 마우스 상태 머신 및 선택 메뉴 통합
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/input"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
	"github.com/parkjunhong/dockmon/src/internal/ui"
)

func (a *App) isTerminalVisible() bool {
	if !a.state.TerminalOpen || a.terminalWS == nil || !a.terminalWS.HasLeaves() {
		return false
	}
	layout := a.state.LastHits.Layout
	if layout.TooSmall || layout.TerminalAutoHidden {
		return false
	}
	if layout.TerminalPane != nil {
		return true
	}
	// F4/5로 [5]를 연 직후 첫 프레임 렌더 전 이벤트 배치에서 키 입력이 대시보드로 누수되지 않도록 보강합니다.
	return layout.Header.W == 0 || layout.TerminalEligible
}

func (a *App) isTerminalFocused() bool {
	return !a.state.Modal.HasBlockingOverTerminal() && !a.state.ResizeMode && a.state.ActiveFocus == PanelTerminal && a.isTerminalVisible()
}

func (a *App) isUnifiedSplitActive() bool {
	if !a.state.TerminalOpen || a.terminalWS == nil || !a.terminalWS.IsMonitorEnabled() || !a.terminalWS.HasLeaves() {
		return false
	}
	layout := a.state.LastHits.Layout
	return !layout.TooSmall && !layout.TerminalAutoHidden
}

func (a *App) toggleTerminalPane() {
	layout := a.state.LastHits.Layout
	if a.state.TerminalOpen {
		a.state.TerminalOpen = false
		if a.state.ActiveFocus == PanelTerminal {
			a.state.FocusPanel(a.state.TopActiveTab)
		}
		a.clearMouseInteraction()
		a.state.SetStatus("내부 터미널 숨김 (쉘 세션 유지 중 · F4로 재표시)", 3*time.Second)
		return
	}

	if !layout.TerminalEligible && layout.Header.W > 0 {
		effMin := config.MinTerminalSafeCols
		if cfgMin := a.cfgMgr.General().TerminalMinCols; cfgMin > effMin {
			effMin = cfgMin
		}
		a.state.SetStatus(
			fmt.Sprintf("현재 터미널 폭(%d cols)이 임계값(%d cols) 미만입니다 (F3/o에서 조절 가능).", layout.Header.W, effMin),
			5*time.Second,
		)
		return
	}

	if _, err := a.terminalWS.EnsureOpen(); err != nil {
		a.state.SetStatus(fmt.Sprintf("내부 터미널 시작 실패: %v", err), 5*time.Second)
		return
	}
	a.state.TerminalOpen = true
	a.state.FocusPanel(PanelTerminal)
	a.state.SetStatus("내부 터미널 열림 ([F6] 상하분할 · [F7] 좌우분할 · [Ctrl+]]/좌클릭 복귀)", 4*time.Second)
}

func (a *App) splitTerminal(ori terminal.Orientation) {
	if !a.state.TerminalOpen || a.terminalWS == nil {
		return
	}
	if a.isUnifiedSplitActive() {
		layout := a.state.LastHits.Layout
		if layout.Footer.Y > 1 && layout.Header.W > 0 {
			a.terminalWS.Layout(terminal.Rect{Y: 1, X: 0, H: layout.Footer.Y - 1, W: layout.Header.W})
		}
	} else if tp := a.state.LastHits.Layout.TerminalPane; tp != nil {
		a.terminalWS.Layout(terminal.Rect{Y: tp.Y, X: tp.X, H: tp.H, W: tp.W})
	}
	_, msg, err := a.terminalWS.SplitActive(ori)
	if err != nil {
		a.state.SetStatus(msg, 5*time.Second)
		return
	}
	a.state.FocusPanel(PanelTerminal)
	a.state.SetStatus(msg, 4*time.Second)
}

func (a *App) cycleTerminalFocus() {
	if !a.isTerminalVisible() {
		return
	}
	if newID := a.terminalWS.CycleFocus(1); newID > 0 {
		a.state.FocusPanel(PanelTerminal)
		a.state.SetStatus(fmt.Sprintf("내부 터미널 [5.%d] 포커스 이동", newID), 2*time.Second)
	}
}

func (a *App) moveTerminalFocus(dir string) {
	if !a.isTerminalVisible() {
		return
	}
	if a.isUnifiedSplitActive() {
		layout := a.state.LastHits.Layout
		if layout.Footer.Y > 1 && layout.Header.W > 0 {
			a.terminalWS.Layout(terminal.Rect{Y: 1, X: 0, H: layout.Footer.Y - 1, W: layout.Header.W})
		}
	} else if tp := a.state.LastHits.Layout.TerminalPane; tp != nil {
		a.terminalWS.Layout(terminal.Rect{Y: tp.Y, X: tp.X, H: tp.H, W: tp.W})
	}
	if newID := a.terminalWS.MoveFocus(dir); newID > 0 {
		a.state.FocusPanel(PanelTerminal)
		a.state.SetStatus(fmt.Sprintf("내부 터미널 [5.%d] 포커스 이동", newID), 2*time.Second)
	}
}

func (a *App) pruneExitedTerminals() bool {
	if a.terminalWS == nil || !a.terminalWS.HasLeaves() {
		return false
	}
	closedAny, empty := a.terminalWS.PruneExited()
	if !closedAny {
		return false
	}
	if empty {
		a.state.TerminalOpen = false
		if a.state.ActiveFocus == PanelTerminal {
			a.state.FocusPanel(a.state.TopActiveTab)
		}
		a.clearMouseInteraction()
		a.state.SetStatus("내부 터미널 쉘 종료 — 패널을 닫았습니다.", 3*time.Second)
		return true
	}
	a.state.SetStatus("종료된 내부 터미널 패인을 닫았습니다.", 2*time.Second)
	return true
}

func (a *App) handleTerminalKey(screen tcell.Screen, ev *tcell.EventKey) bool {
	act := input.TranslateTerminalKey(ev)
	switch act {
	case input.ActionReturnDashboard:
		a.state.FocusPanel(a.state.TopActiveTab)
		if a.state.Modal.Stream != nil {
			a.state.SetStatus("로그 뷰 포커스로 복귀했습니다.", 2*time.Second)
		} else {
			a.state.SetStatus("대시보드 포커스로 복귀했습니다.", 2*time.Second)
		}
		return true
	case input.ActionToggleTerminal:
		a.toggleTerminalPane()
		return true
	case input.ActionRefresh:
		screen.Sync()
		a.store.TriggerRefresh()
		a.state.SetStatus("화면 및 Docker 상태를 강제 갱신했습니다.", 2*time.Second)
		return true
	case input.ActionSplitTermH:
		a.splitTerminal(terminal.OrientationH)
		return true
	case input.ActionSplitTermV:
		a.splitTerminal(terminal.OrientationV)
		return true
	case input.ActionCycleTerm:
		a.cycleTerminalFocus()
		return true
	case input.ActionCopyView:
		a.openCopyViewForFocusedPanel()
		return true
	case input.ActionTermNavUp:
		a.moveTerminalFocus("up")
		return true
	case input.ActionTermNavDown:
		a.moveTerminalFocus("down")
		return true
	case input.ActionTermNavLeft:
		a.moveTerminalFocus("left")
		return true
	case input.ActionTermNavRight:
		a.moveTerminalFocus("right")
		return true
	case input.ActionTermScrollUp:
		if leaf := a.terminalWS.ActiveLeaf(); leaf != nil {
			leaf.Pane.Emulator().ScrollView(-5)
		}
		return true
	case input.ActionTermScrollDown:
		if leaf := a.terminalWS.ActiveLeaf(); leaf != nil {
			leaf.Pane.Emulator().ScrollView(5)
		}
		return true
	}

	if leaf := a.terminalWS.ActiveLeaf(); leaf != nil {
		leaf.Pane.SendKey(ev)
	}
	return true
}

func (a *App) pasteTextToTerminal(text string) bool {
	if !a.state.TerminalOpen || a.terminalWS == nil {
		a.state.SetStatus("내부 터미널([5])이 열려 있지 않습니다.", 3*time.Second)
		return false
	}
	leaf := a.terminalWS.ActiveLeaf()
	if leaf == nil {
		a.state.SetStatus("활성 내부 터미널을 찾을 수 없습니다.", 3*time.Second)
		return false
	}
	lines, runes, ok := leaf.Pane.PasteText(text)
	if !ok {
		a.state.SetStatus(fmt.Sprintf("터미널 [5.%d] 붙여넣기 실패 (세션 비활성 또는 빈 텍스트)", leaf.PaneID), 3*time.Second)
		return false
	}
	a.state.FocusPanel(PanelTerminal)
	a.terminalWS.SetActive(leaf.PaneID)
	detail := fmt.Sprintf("%d자", runes)
	if lines > 1 {
		detail = fmt.Sprintf("%d줄, %d자", lines, runes)
	}
	a.state.SetStatus(fmt.Sprintf("터미널 [5.%d]에 붙여넣기 완료 (%s)", leaf.PaneID, detail), 4*time.Second)
	return true
}

func (a *App) buildMouseGeometry() input.MouseGeometry {
	layout := a.state.LastHits.Layout
	geo := input.MouseGeometry{
		FooterY:         layout.Footer.Y,
		TooSmall:        layout.TooSmall,
		LogModalOpen:    a.state.Modal.Stream != nil,
		MonitorRect:     toInputRect(layout.MonitorRect),
		MonitorTab1Span: input.Span{StartX: a.state.LastHits.Tab1Span.StartX, EndX: a.state.LastHits.Tab1Span.EndX},
		MonitorTab2Span: input.Span{StartX: a.state.LastHits.Tab2Span.StartX, EndX: a.state.LastHits.Tab2Span.EndX},
		TopPanel:        toInputRect(layout.TopPanel),
		BridgeList:      toInputRect(layout.BridgeList),
		BridgeDetail:    toInputRect(layout.BridgeDetail),
	}
	if layout.TerminalPane != nil && a.state.TerminalOpen && a.terminalWS != nil && a.terminalWS.HasLeaves() {
		geo.HasTerminal = true
		geo.UnifiedSplit = a.terminalWS.IsMonitorEnabled()
		geo.TerminalPane = toInputRect(*layout.TerminalPane)
		for _, leaf := range a.terminalWS.AllLeaves() {
			if !leaf.HasRect {
				continue
			}
			geo.TermLeaves = append(geo.TermLeaves, input.TermLeafHit{
				PaneID:    leaf.PaneID,
				Rect:      input.Rect{Y: leaf.LastRect.Y, X: leaf.LastRect.X, H: leaf.LastRect.H, W: leaf.LastRect.W},
				TitleSpan: input.Span{StartX: leaf.TitleSpan.StartX, EndX: leaf.TitleSpan.EndX},
				BtnHSpan:  input.Span{StartX: leaf.BtnHSpan.StartX, EndX: leaf.BtnHSpan.EndX},
				BtnVSpan:  input.Span{StartX: leaf.BtnVSpan.StartX, EndX: leaf.BtnVSpan.EndX},
			})
		}
		for _, sp := range a.terminalWS.AllSplits() {
			if !sp.HasRect {
				continue
			}
			geo.TermSplits = append(geo.TermSplits, input.TermSplitHit{
				SplitID:     sp.SplitID,
				Orientation: string(sp.Orientation),
				Rect:        input.Rect{Y: sp.LastRect.Y, X: sp.LastRect.X, H: sp.LastRect.H, W: sp.LastRect.W},
				DividerPos:  sp.DividerPos,
			})
		}
	}
	return geo
}

func (a *App) clearMouseInteraction() {
	a.state.Drag = nil
	a.state.Hover = input.HoverTarget{Pointer: "default"}
	a.state.PrevLeftMouseDown = false
	a.pointer.SetPointer("default")
}

func (a *App) handleMouseEvent(screen tcell.Screen, ev *tcell.EventMouse) bool {
	x, y := ev.Position()
	btn := ev.Buttons()
	scrollStep := a.cfgMgr.General().MouseScrollLines

	if btn&tcell.WheelUp != 0 {
		a.handleWheel(x, y, -scrollStep)
		return true
	}
	if btn&tcell.WheelDown != 0 {
		a.handleWheel(x, y, scrollStep)
		return true
	}

	// 우클릭: 진행 중 드래그·호버 정리 후 대상 패널/터미널 컨텍스트 메뉴 오픈
	if btn&tcell.ButtonSecondary != 0 {
		a.clearMouseInteraction()
		a.state.PendingSelection = nil
		if a.isTerminalVisible() && a.terminalWS.FindLeafAt(x, y) != nil {
			a.openTerminalContextMenu(x, y)
			return true
		}
		if a.state.Modal.Stream != nil {
			return false
		}
		a.selectPanelAndRowAt(x, y)
		a.state.ContextAllowFullScreen = false
		a.openContextMenu(x, y)
		return true
	}

	leftDown := (btn & tcell.Button1) != 0
	wasLeftDown := a.state.PrevLeftMouseDown
	a.state.PrevLeftMouseDown = leftDown

	// 1) 좌클릭 릴리즈 -> 진행 중인 드래그 완료
	if !leftDown && wasLeftDown {
		if a.state.Drag != nil {
			a.finishDrag(screen, x, y)
			a.updateHover(x, y)
			return true
		}
		return false
	}

	// 2) 좌클릭 유지 중 이동 -> 드래그 모션 적용
	if leftDown && a.state.Drag != nil {
		a.applyDragMotion(x, y)
		return true
	}

	// 3) 새로운 좌클릭 시작
	if leftDown && !wasLeftDown {
		a.state.PendingSelection = nil
		isCtrl := (ev.Modifiers() & tcell.ModCtrl) != 0
		if a.tryStartDrag(x, y, isCtrl) {
			return true
		}
		a.state.Hover = input.HoverTarget{Pointer: "default"}
		a.pointer.SetPointer("default")
		a.handleNormalLeftClick(x, y)
		return true
	}

	// 4) 순수 마우스 모션(버튼 미눌림) -> 경계선/타이틀 호버 강조 및 OSC 22 포인터 갱신
	if btn == tcell.ButtonNone {
		return a.updateHover(x, y)
	}
	return false
}

func (a *App) updateHover(x, y int) bool {
	if a.state.Drag != nil || a.state.Modal.HasBlockingOverTerminal() {
		return false
	}
	next := input.DetectHover(a.buildMouseGeometry(), x, y)
	changed := next != a.state.Hover
	a.state.Hover = next
	a.pointer.SetPointer(next.Pointer)
	return changed
}

func (a *App) tryStartDrag(x, y int, isCtrl bool) bool {
	geo := a.buildMouseGeometry()
	if geo.TooSmall {
		return false
	}

	// Ctrl + 좌클릭: [1]~[5] 전 패널 영역 한정 텍스트 선택 시작 (Shift+드래그 미사용)
	if isCtrl {
		if geo.HasTerminal {
			if leaf := a.terminalWS.FindLeafAt(x, y); leaf != nil && leaf.HasRect {
				inner := input.Rect{
					Y: leaf.LastRect.Y + 1,
					X: leaf.LastRect.X + 1,
					H: leaf.LastRect.H - 2,
					W: leaf.LastRect.W - 2,
				}
				if inner.Contains(x, y) {
					a.state.FocusPanel(PanelTerminal)
					a.terminalWS.SetActive(leaf.PaneID)
					lbl := fmt.Sprintf("Terminal [5.%d]", leaf.PaneID)
					a.state.Drag = &input.DragState{
						Kind:   input.DragTermSelect,
						CurX:   x,
						CurY:   y,
						ClickX: x,
						ClickY: y,
						Selection: input.SelectionRange{
							Active:     true,
							Kind:       input.DragTermSelect,
							PaneID:     leaf.PaneID,
							PanelLabel: lbl,
							InnerRect:  inner,
							StartX:     x,
							StartY:     y,
							EndX:       x,
							EndY:       y,
						},
					}
					a.pointer.SetPointer("text")
					a.state.SetStatus(input.SelectionDragStatusNote(lbl, a.cfgMgr.General().DragSelectAction), 0)
					return true
				}
			}
		}

		if a.state.Modal.Stream != nil {
			return false
		}

		panelInner, panelLabel := a.panelInnerAt(geo, x, y)
		if panelInner.W > 0 && panelInner.H > 0 {
			a.state.Drag = &input.DragState{
				Kind:   input.DragPanelSelect,
				CurX:   x,
				CurY:   y,
				ClickX: x,
				ClickY: y,
				Selection: input.SelectionRange{
					Active:     true,
					Kind:       input.DragPanelSelect,
					PanelLabel: panelLabel,
					InnerRect:  panelInner,
					StartX:     x,
					StartY:     y,
					EndX:       x,
					EndY:       y,
				},
			}
			a.pointer.SetPointer("text")
			a.state.SetStatus(input.SelectionDragStatusNote(panelLabel, a.cfgMgr.General().DragSelectAction), 0)
			return true
		}
		return false
	}

	// 우선순위 고정 히트테스트: 버튼 -> 타이틀 -> 내부 분할선 -> 터미널 경계선 -> 대시보드 경계선
	hit := input.DetectHover(geo, x, y)
	switch hit.Kind {
	case input.HoverTermBtnH:
		a.state.FocusPanel(PanelTerminal)
		a.terminalWS.SetActive(hit.ID)
		a.splitTerminal(terminal.OrientationH)
		a.clearMouseInteraction()
		return true
	case input.HoverTermBtnV:
		a.state.FocusPanel(PanelTerminal)
		a.terminalWS.SetActive(hit.ID)
		a.splitTerminal(terminal.OrientationV)
		a.clearMouseInteraction()
		return true
	case input.HoverTermTitle:
		a.state.FocusPanel(PanelTerminal)
		a.terminalWS.SetActive(hit.ID)
		if len(a.terminalWS.AllLeaves()) > 1 || a.terminalWS.IsMonitorEnabled() {
			a.state.Drag = &input.DragState{
				Kind:      input.DragMoveTerm,
				SrcPaneID: hit.ID,
				CurX:      x,
				CurY:      y,
				ClickX:    x,
				ClickY:    y,
			}
			a.state.Hover = input.HoverTarget{Pointer: "grabbing"}
			a.pointer.SetPointer("grabbing")
			a.state.SetStatus(
				fmt.Sprintf("[터미널 이동 중] #%d — 다른 터미널 또는 모니터링 패널 위에 놓으세요 (중앙: 교환 / 가장자리: 분할)", hit.ID),
				5*time.Second,
			)
		}
		return true
	case input.HoverMonitorTab:
		a.state.Drag = &input.DragState{
			Kind:      input.DragMoveMonitor,
			SrcPaneID: terminal.MonitorPaneID,
			CurX:      x,
			CurY:      y,
			ClickX:    x,
			ClickY:    y,
		}
		a.state.Hover = input.HoverTarget{Pointer: "grabbing"}
		a.pointer.SetPointer("grabbing")
		a.state.SetStatus(
			"[모니터링 이동 중] [1] CONTAINERS — 터미널 패널 위에 놓으세요 (중앙: 교환 / 가장자리: 분할)",
			5*time.Second,
		)
		return true
	case input.HoverTermNode:
		sp := a.terminalWS.FindSplit(hit.ID)
		if sp == nil {
			return false
		}
		a.state.Drag = &input.DragState{
			Kind:         input.DragTermNode,
			SplitID:      sp.SplitID,
			Orientation:  string(sp.Orientation),
			CurX:         x,
			CurY:         y,
			ClickX:       x,
			ClickY:       y,
			RatioPercent: int(math.Round(sp.Ratio * 100)),
		}
		a.pointer.SetPointer(hit.Pointer)
		return true
	case input.HoverTermSplit:
		a.state.Drag = &input.DragState{
			Kind:         input.DragTermSplit,
			Orientation:  "V",
			CurX:         x,
			CurY:         y,
			ClickX:       x,
			ClickY:       y,
			RatioPercent: int(math.Round(a.cfgMgr.General().SplitRatioTerminal * 100)),
		}
		a.pointer.SetPointer("ew-resize")
		return true
	case input.HoverDashV:
		a.state.Drag = &input.DragState{
			Kind:         input.DragDashV,
			Orientation:  "H",
			CurX:         x,
			CurY:         y,
			ClickX:       x,
			ClickY:       y,
			RatioPercent: int(math.Round(a.cfgMgr.General().SplitRatioVertical * 100)),
		}
		a.pointer.SetPointer("ns-resize")
		return true
	case input.HoverDashH:
		a.state.Drag = &input.DragState{
			Kind:         input.DragDashH,
			Orientation:  "V",
			CurX:         x,
			CurY:         y,
			ClickX:       x,
			ClickY:       y,
			RatioPercent: int(math.Round(a.cfgMgr.General().SplitRatioHorizontal * 100)),
		}
		a.pointer.SetPointer("ew-resize")
		return true
	}
	return false
}

func (a *App) applyDragMotion(x, y int) {
	ds := a.state.Drag
	if ds == nil {
		return
	}
	ds.CurX = x
	ds.CurY = y
	if x != ds.ClickX || y != ds.ClickY {
		ds.Moved = true
	}

	layout := a.state.LastHits.Layout
	switch ds.Kind {
	case input.DragDashV:
		mon := layout.MonitorRect
		if mon.H <= 0 {
			mon = ui.PanelRect{Y: 1, H: layout.Footer.Y - 1}
		}
		if mon.H > 0 {
			ratio := float64(y-mon.Y) / float64(mon.H)
			a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
				g.SplitRatioVertical = math.Round(ratio*100) / 100
			})
			ds.RatioPercent = int(math.Round(a.cfgMgr.General().SplitRatioVertical * 100))
		}
	case input.DragDashH:
		mon := layout.MonitorRect
		if mon.W <= 0 {
			mon = ui.PanelRect{X: 0, W: layout.TopPanel.W}
		}
		if mon.W > 0 {
			ratio := float64(x-mon.X) / float64(mon.W)
			a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
				g.SplitRatioHorizontal = math.Round(ratio*100) / 100
			})
			ds.RatioPercent = int(math.Round(a.cfgMgr.General().SplitRatioHorizontal * 100))
		}
	case input.DragTermSplit:
		totalW := layout.Header.W
		if totalW > 0 {
			ratio := float64(x) / float64(totalW)
			a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
				g.SplitRatioTerminal = math.Round(ratio*100) / 100
			})
			ds.RatioPercent = int(math.Round(a.cfgMgr.General().SplitRatioTerminal * 100))
		}
	case input.DragTermNode:
		if sp := a.terminalWS.FindSplit(ds.SplitID); sp != nil {
			a.terminalWS.ResizeSplit(sp, x, y)
			ds.RatioPercent = int(math.Round(sp.Ratio * 100))
		}
	case input.DragMoveTerm:
		ds.PreviewPane = 0
		ds.PreviewZone = ""
		if dst := a.terminalWS.FindAnyLeafAt(x, y); dst != nil && dst.PaneID != ds.SrcPaneID {
			zone := terminal.DetectDropZone(dst, x, y)
			ds.PreviewPane = dst.PaneID
			ds.PreviewZone = string(zone)
		}
	case input.DragMoveMonitor:
		ds.PreviewPane = 0
		ds.PreviewZone = ""
		if dst := a.terminalWS.FindLeafAt(x, y); dst != nil {
			zone := terminal.DetectDropZone(dst, x, y)
			ds.PreviewPane = dst.PaneID
			ds.PreviewZone = string(zone)
		}
	case input.DragTermSelect, input.DragPanelSelect:
		cx, cy := ds.Selection.InnerRect.Clamp(x, y)
		ds.Selection.EndX = cx
		ds.Selection.EndY = cy
	}
}

func (a *App) finishDrag(screen tcell.Screen, x, y int) {
	ds := a.state.Drag
	if ds == nil {
		return
	}
	a.applyDragMotion(x, y)
	kind := ds.Kind

	switch kind {
	case input.DragDashV, input.DragDashH, input.DragTermSplit:
		if err := a.cfgMgr.Save(); err != nil {
			a.state.SetStatus(fmt.Sprintf("분할 비율 저장 실패: %v", err), 3*time.Second)
		} else {
			a.state.SetStatus(fmt.Sprintf("패널 분할 비율 저장 완료 (%d%%)", ds.RatioPercent), 2*time.Second)
		}
	case input.DragMoveTerm:
		if dst := a.terminalWS.FindAnyLeafAt(x, y); dst != nil && dst.PaneID != ds.SrcPaneID {
			zone := terminal.DetectDropZone(dst, x, y)
			if a.terminalWS.MoveLeaf(ds.SrcPaneID, dst.PaneID, zone) {
				actionTxt := fmt.Sprintf("%s 도킹 이동", strings.ToUpper(string(zone)))
				if zone == terminal.ZoneCenter {
					actionTxt = "위치 교환(Swap)"
				}
				targetName := fmt.Sprintf("#%d", dst.PaneID)
				if dst.IsMonitor {
					targetName = "모니터링 패널"
				}
				a.state.SetStatus(fmt.Sprintf("내부 터미널 #%d -> %s %s 완료", ds.SrcPaneID, targetName, actionTxt), 3*time.Second)
			}
		}
	case input.DragMoveMonitor:
		if !ds.Moved {
			a.state.FocusPanel(PanelContainers)
			break
		}
		if dst := a.terminalWS.FindLeafAt(x, y); dst != nil {
			zone := terminal.DetectDropZone(dst, x, y)
			if a.terminalWS.MoveLeaf(terminal.MonitorPaneID, dst.PaneID, zone) {
				actionTxt := fmt.Sprintf("%s 도킹 이동", strings.ToUpper(string(zone)))
				if zone == terminal.ZoneCenter {
					actionTxt = "위치 교환(Swap)"
				}
				a.state.FocusPanel(a.state.TopActiveTab)
				a.state.SetStatus(fmt.Sprintf("모니터링 패널 -> 터미널 #%d %s 완료", dst.PaneID, actionTxt), 3*time.Second)
			}
		}
	case input.DragTermNode:
		if a.isUnifiedSplitActive() {
			if sp, isFirst := a.terminalWS.FindParentSplit(terminal.MonitorPaneID); sp != nil && sp.SplitID == ds.SplitID && sp.Orientation == terminal.OrientationV {
				a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
					if isFirst {
						g.SplitRatioTerminal = sp.Ratio
					} else {
						g.SplitRatioTerminal = math.Round((1.0-sp.Ratio)*100) / 100
					}
				})
				if err := a.cfgMgr.Save(); err != nil {
					a.state.SetStatus(fmt.Sprintf("분할 비율 저장 실패: %v", err), 3*time.Second)
				}
			}
		}
	case input.DragTermSelect:
		sel := ds.Selection
		moved := ds.Moved
		a.clearMouseInteraction()
		if moved {
			leaf := a.terminalWS.FindLeaf(sel.PaneID)
			if leaf != nil {
				x1, y1, x2, y2 := sel.Normalized()
				r1 := y1 - sel.InnerRect.Y
				c1 := x1 - sel.InnerRect.X
				r2 := y2 - sel.InnerRect.Y
				c2 := x2 - sel.InnerRect.X
				txt := leaf.Pane.Emulator().GetSelectedText(r1, c1, r2, c2)
				a.handleSelectionFinished(sel, txt, x, y, true)
			}
		}
		return
	case input.DragPanelSelect:
		sel := ds.Selection
		moved := ds.Moved
		clickX, clickY := ds.ClickX, ds.ClickY
		a.clearMouseInteraction()
		if moved {
			x1, y1, x2, y2 := sel.Normalized()
			inner := ui.PanelRect{Y: sel.InnerRect.Y, X: sel.InnerRect.X, H: sel.InnerRect.H, W: sel.InnerRect.W}
			txt := ui.ExtractScreenSelection(screen, inner, x1, y1, x2, y2)
			a.handleSelectionFinished(sel, txt, x, y, false)
		} else {
			a.handleNormalLeftClick(clickX, clickY)
		}
		return
	}

	a.clearMouseInteraction()
}

func (a *App) handleSelectionFinished(sel input.SelectionRange, selectedTxt string, anchorX, anchorY int, inTerminal bool) {
	if strings.TrimSpace(selectedTxt) == "" {
		a.state.SetStatus("선택된 텍스트가 비어 있습니다.", 2*time.Second)
		return
	}
	if a.cfgMgr.General().DragSelectAction == config.DragSelectAutoCopy {
		a.copyText(sel.PanelLabel, selectedTxt)
		return
	}

	// menu 모드: 선택 하이라이트를 유지한 채 미니 선택 메뉴 오픈
	selCopy := sel
	a.state.PendingSelection = &selCopy
	a.state.ContextAllowFullScreen = inTerminal

	lines := strings.Count(selectedTxt, "\n") + 1
	runes := len([]rune(selectedTxt))
	summary := fmt.Sprintf("%d자", runes)
	if lines > 1 {
		summary = fmt.Sprintf("%d줄, %d자", lines, runes)
	}

	items := []ui.ContextMenuItem{
		{
			Key:     'y',
			Label:   "[Enter/Y] Copy",
			Enabled: true,
			Action:  func() { a.copyText(sel.PanelLabel, selectedTxt) },
		},
	}

	if a.isTerminalVisible() {
		leaf := a.terminalWS.ActiveLeaf()
		paneTag := "[5]"
		alive := false
		if leaf != nil {
			paneTag = fmt.Sprintf("[5.%d]", leaf.PaneID)
			alive = leaf.Pane.IsAlive()
		}
		items = append(items, ui.ContextMenuItem{
			Key:     'p',
			Label:   fmt.Sprintf("[P] Paste to %s", paneTag),
			Enabled: alive,
			Action:  func() { a.pasteTextToTerminal(selectedTxt) },
		})
	}

	items = append(items, ui.ContextMenuItem{
		Key:     'q',
		Label:   "[Esc] Cancel",
		Enabled: true,
		Action:  nil,
	})

	a.state.Modal.CloseOverlaysKeepStream()
	a.state.Modal.Context = ui.NewContextMenuModal(
		fmt.Sprintf("SELECTION (%s)", summary),
		items,
		anchorX,
		anchorY,
	)
}

func (a *App) openTerminalContextMenu(x, y int) {
	leaf := a.terminalWS.FindLeafAt(x, y)
	if leaf == nil {
		leaf = a.terminalWS.ActiveLeaf()
	}
	if leaf == nil {
		return
	}
	a.state.FocusPanel(PanelTerminal)
	a.terminalWS.SetActive(leaf.PaneID)
	a.state.ContextAllowFullScreen = true

	title := fmt.Sprintf("[5.%d] TERMINAL MENU", leaf.PaneID)
	items := []ui.ContextMenuItem{
		{Key: 'h', Label: "[F6] Split Horizontal (상/하)", Enabled: true, Action: func() { a.splitTerminal(terminal.OrientationH) }},
		{Key: 'v', Label: "[F7] Split Vertical (좌/우)", Enabled: true, Action: func() { a.splitTerminal(terminal.OrientationV) }},
		{Key: 'c', Label: "[F8] Cycle Terminal Focus", Enabled: len(a.terminalWS.AllLeaves()) > 1, Action: func() { a.cycleTerminalFocus() }},
		{Key: 'd', Label: "[Ctrl+]] Return Dashboard", Enabled: true, Action: func() { a.state.FocusPanel(a.state.TopActiveTab) }},
		{Key: 'x', Label: "[F4] Hide Terminal (Keep Shell)", Enabled: true, Action: func() { a.toggleTerminalPane() }},
	}
	a.state.Modal.CloseOverlaysKeepStream()
	a.state.Modal.Context = ui.NewContextMenuModal(title, items, x, y)
}

func (a *App) panelInnerAt(geo input.MouseGeometry, x, y int) (input.Rect, string) {
	if inner := geo.TopPanel.InnerRect(); inner.Contains(x, y) {
		if a.state.TopActiveTab == PanelImages {
			return inner, "[2] IMAGES"
		}
		return inner, "[1] CONTAINERS"
	}
	if inner := geo.BridgeList.InnerRect(); inner.Contains(x, y) {
		return inner, "[3] BRIDGE NETWORKS"
	}
	if inner := geo.BridgeDetail.InnerRect(); inner.Contains(x, y) {
		return inner, "[4] NETWORK DETAIL"
	}
	return input.Rect{}, ""
}

func (a *App) buildTerminalRenderOpts() ui.TerminalRenderOpts {
	opts := ui.TerminalRenderOpts{
		Focused: a.state.ActiveFocus == PanelTerminal && !a.state.Modal.HasBlockingOverTerminal(),
	}
	if a.state.Drag != nil {
		if a.state.Drag.Kind == input.DragMoveTerm || a.state.Drag.Kind == input.DragMoveMonitor {
			opts.DragSourceID = a.state.Drag.SrcPaneID
			opts.DropPreviewPaneID = a.state.Drag.PreviewPane
			opts.DropPreviewZone = terminal.DropZone(a.state.Drag.PreviewZone)
		} else if a.state.Drag.Kind == input.DragTermSelect && a.state.Drag.Moved {
			opts.Selection = toTermSelectionOverlay(a.state.Drag.Selection)
		}
	} else {
		opts.HoverKind = string(a.state.Hover.Kind)
		opts.HoverID = a.state.Hover.ID
		if a.state.PendingSelection != nil && a.state.PendingSelection.Kind == input.DragTermSelect {
			opts.Selection = toTermSelectionOverlay(*a.state.PendingSelection)
		}
	}
	return opts
}

func (a *App) buildOverlayState() ui.OverlayState {
	ov := ui.OverlayState{}
	if a.state.Modal.HasBlockingOverTerminal() {
		// 미니 선택 메뉴가 열려 있을 때는 선택 반전만 유지
		if a.state.PendingSelection != nil && a.state.PendingSelection.Kind == input.DragPanelSelect {
			ov.PanelSelection = toPanelSelectionOverlay(*a.state.PendingSelection)
		}
		return ov
	}
	if a.state.Drag != nil {
		switch a.state.Drag.Kind {
		case input.DragDashV, input.DragDashH, input.DragTermSplit, input.DragTermNode:
			ov.DragKind = string(a.state.Drag.Kind)
			ov.DragSplitID = a.state.Drag.SplitID
			ov.DragOrientation = a.state.Drag.Orientation
			ov.DragCurX = a.state.Drag.CurX
			ov.DragCurY = a.state.Drag.CurY
			ov.DragRatioPercent = a.state.Drag.RatioPercent
		case input.DragMoveMonitor:
			ov.DragKind = string(a.state.Drag.Kind)
		case input.DragPanelSelect:
			if a.state.Drag.Moved {
				ov.PanelSelection = toPanelSelectionOverlay(a.state.Drag.Selection)
			}
		}
		return ov
	}

	if a.state.Hover.Kind != input.HoverNone {
		ov.HoverKind = string(a.state.Hover.Kind)
		ov.HoverID = a.state.Hover.ID
		ov.HoverOrientation = a.state.Hover.Orientation
	}
	if a.state.PendingSelection != nil && a.state.PendingSelection.Kind == input.DragPanelSelect {
		ov.PanelSelection = toPanelSelectionOverlay(*a.state.PendingSelection)
	}
	return ov
}

func toInputRect(r ui.PanelRect) input.Rect {
	return input.Rect{Y: r.Y, X: r.X, H: r.H, W: r.W}
}

func toPanelSelectionOverlay(sel input.SelectionRange) *ui.PanelSelectionOverlay {
	return &ui.PanelSelectionOverlay{
		InnerRect: ui.PanelRect{
			Y: sel.InnerRect.Y,
			X: sel.InnerRect.X,
			H: sel.InnerRect.H,
			W: sel.InnerRect.W,
		},
		StartX: sel.StartX,
		StartY: sel.StartY,
		EndX:   sel.EndX,
		EndY:   sel.EndY,
	}
}

func toTermSelectionOverlay(sel input.SelectionRange) *ui.TermSelectionOverlay {
	return &ui.TermSelectionOverlay{
		PaneID:   sel.PaneID,
		StartRow: sel.StartY - sel.InnerRect.Y,
		StartCol: sel.StartX - sel.InnerRect.X,
		EndRow:   sel.EndY - sel.InnerRect.Y,
		EndCol:   sel.EndX - sel.InnerRect.X,
	}
}
