// =======================================
// @author : parkjunhong77@gmail.com
// @title : 경계선 호버 강조, 리사이즈 드래그 핸들 및 패널 텍스트 선택 오버레이
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
)

// PanelSelectionOverlay는 [1]~[4] 패널 내부 영역 한정 Ctrl+좌클릭 드래그 선택 좌표입니다.
type PanelSelectionOverlay struct {
	InnerRect PanelRect
	StartX    int
	StartY    int
	EndX      int
	EndY      int
}

// OverlayState는 한 프레임 위에 합성할 경계선 호버·리사이즈 드래그·패널 선택 오버레이 정보입니다.
type OverlayState struct {
	HoverKind        string
	HoverID          int
	HoverOrientation string
	DragKind         string
	DragSplitID      int
	DragOrientation  string
	DragCurX         int
	DragCurY         int
	DragRatioPercent int
	PanelSelection   *PanelSelectionOverlay
}

// RenderPanelSelectionOverlay는 [1]~[4] 패널 내부 경계로 엄격히 클램핑된 텍스트 선택 영역을
// 기존 문자·전각 폭을 보존한 채 Reverse 반전 하이라이트로 덧그립니다.
func RenderPanelSelectionOverlay(screen tcell.Screen, sel PanelSelectionOverlay) {
	inner := sel.InnerRect
	if inner.W <= 0 || inner.H <= 0 {
		return
	}
	x1, y1 := clampToRect(inner, sel.StartX, sel.StartY)
	x2, y2 := clampToRect(inner, sel.EndX, sel.EndY)
	if y1 > y2 || (y1 == y2 && x1 > x2) {
		x1, x2 = x2, x1
		y1, y2 = y2, y1
	}

	for y := y1; y <= y2; y++ {
		sx := inner.X
		ex := inner.X + inner.W - 1
		if y == y1 {
			sx = x1
		}
		if y == y2 {
			ex = x2
		}
		for x := sx; x <= ex; x++ {
			mainc, combc, st, w := screen.GetContent(x, y)
			if mainc == 0 {
				continue
			}
			screen.SetContent(x, y, mainc, combc, st.Reverse(true))
			if w == 2 {
				x++
			}
		}
	}
}

// ExtractScreenSelection은 tcell.Screen에 렌더링된 [1]~[4] 패널 내부 콘텐츠에서
// 영역 한정 선택 좌표(x1,y1)~(x2,y2) 범위의 문자열을 전각 폭을 보존하여 추출합니다.
func ExtractScreenSelection(screen tcell.Screen, inner PanelRect, x1, y1, x2, y2 int) string {
	if screen == nil || inner.W <= 0 || inner.H <= 0 {
		return ""
	}
	x1, y1 = clampToRect(inner, x1, y1)
	x2, y2 = clampToRect(inner, x2, y2)
	if y1 > y2 || (y1 == y2 && x1 > x2) {
		x1, x2 = x2, x1
		y1, y2 = y2, y1
	}

	lines := make([]string, 0, y2-y1+1)
	for y := y1; y <= y2; y++ {
		sx := inner.X
		ex := inner.X + inner.W - 1
		if y == y1 {
			sx = x1
		}
		if y == y2 {
			ex = x2
		}
		// 시작 좌표가 전각 문자의 두 번째 칸이면 첫 번째 칸으로 보정
		if sx > inner.X {
			mc, _, _, _ := screen.GetContent(sx, y)
			if mc == 0 {
				sx--
			}
		}
		var sb strings.Builder
		for x := sx; x <= ex; x++ {
			mainc, combc, _, w := screen.GetContent(x, y)
			if mainc == 0 {
				continue
			}
			sb.WriteRune(mainc)
			for _, cr := range combc {
				sb.WriteRune(cr)
			}
			if w == 2 {
				x++
			}
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// RenderResizeOverlays는 경계선 호버 강조(노란색 ━/┃ + ✥) 및 리사이즈 드래그 핸들(▴✥▾/◂✥▸ + 비율 배지)을 그립니다.
func RenderResizeOverlays(screen tcell.Screen, layout DashboardLayout, ws *terminal.Workspace, theme Theme, ov OverlayState) {
	if layout.TooSmall {
		return
	}
	if ov.DragKind != "" {
		renderDragDividerOverlay(screen, layout, ws, theme, ov)
		return
	}
	if ov.HoverKind != "" {
		renderHoverDividerOverlay(screen, layout, ws, theme, ov)
	}
}

func renderHoverDividerOverlay(screen tcell.Screen, layout DashboardLayout, ws *terminal.Workspace, theme Theme, ov OverlayState) {
	warn := theme.BorderHover
	grip := theme.RowSelectedDim.Foreground(extractFG(theme.BorderHover)).Bold(true)

	switch ov.HoverKind {
	case "dash_v":
		y := maxInt(1, layout.BridgeList.Y-1)
		x0 := layout.TopPanel.X
		w := layout.TopPanel.W
		if w > 0 {
			DrawString(screen, x0, y, strings.Repeat("━", w), warn)
			DrawString(screen, x0+w/2, y, "✥", grip)
		}
	case "dash_h":
		bd := layout.BridgeDetail
		x := maxInt(0, bd.X-1)
		for row := bd.Y; row < bd.Y+bd.H; row++ {
			screen.SetContent(x, row, '┃', nil, warn)
		}
		if bd.H > 0 {
			screen.SetContent(x, bd.Y+bd.H/2, '✥', nil, grip)
		}
	case "term_split":
		if layout.TerminalPane != nil {
			x := maxInt(0, layout.TerminalPane.X)
			yEnd := maxInt(1, layout.Footer.Y)
			for row := 1; row < yEnd; row++ {
				screen.SetContent(x, row, '┃', nil, warn)
			}
			if yEnd > 1 {
				screen.SetContent(x, 1+(yEnd-1)/2, '✥', nil, grip)
			}
		}
	case "term_node":
		if ws == nil {
			return
		}
		sp := ws.FindSplit(ov.HoverID)
		if sp == nil || !sp.HasRect || sp.DividerPos < 0 {
			return
		}
		r := sp.LastRect
		if sp.Orientation == terminal.OrientationH {
			y := maxInt(1, sp.DividerPos-1)
			if r.W > 0 {
				DrawString(screen, r.X, y, strings.Repeat("━", r.W), warn)
				DrawString(screen, r.X+r.W/2, y, "✥", grip)
			}
		} else {
			x := maxInt(0, sp.DividerPos)
			for row := r.Y; row < r.Y+r.H; row++ {
				screen.SetContent(x, row, '┃', nil, warn)
			}
			if r.H > 0 {
				screen.SetContent(x, r.Y+r.H/2, '✥', nil, grip)
			}
		}
	}
}

func renderDragDividerOverlay(screen tcell.Screen, layout DashboardLayout, ws *terminal.Workspace, theme Theme, ov OverlayState) {
	warn := theme.BorderHover
	switch ov.DragKind {
	case "dash_v":
		y := maxInt(1, layout.BridgeList.Y-1)
		x0 := layout.TopPanel.X
		w := layout.TopPanel.W
		if w > 0 {
			DrawString(screen, x0, y, strings.Repeat("━", w), warn)
			ix := clampInt(ov.DragCurX, x0, x0+w-1)
			drawResizeHandle(screen, layout, theme, "H", ix, y, ov.DragRatioPercent)
		}
	case "dash_h":
		bd := layout.BridgeDetail
		x := maxInt(0, bd.X-1)
		for row := bd.Y; row < bd.Y+bd.H; row++ {
			screen.SetContent(x, row, '┃', nil, warn)
		}
		if bd.H > 0 {
			iy := clampInt(ov.DragCurY, bd.Y, bd.Y+bd.H-1)
			drawResizeHandle(screen, layout, theme, "V", x, iy, ov.DragRatioPercent)
		}
	case "term_split":
		if layout.TerminalPane != nil {
			x := maxInt(0, layout.TerminalPane.X)
			yEnd := maxInt(1, layout.Footer.Y)
			for row := 1; row < yEnd; row++ {
				screen.SetContent(x, row, '┃', nil, warn)
			}
			if yEnd > 1 {
				iy := clampInt(ov.DragCurY, 1, yEnd-1)
				drawResizeHandle(screen, layout, theme, "V", x, iy, ov.DragRatioPercent)
			}
		}
	case "term_node":
		if ws == nil {
			return
		}
		sp := ws.FindSplit(ov.DragSplitID)
		if sp == nil || !sp.HasRect || sp.DividerPos < 0 {
			return
		}
		r := sp.LastRect
		if sp.Orientation == terminal.OrientationH {
			y := maxInt(1, sp.DividerPos-1)
			if r.W > 0 {
				DrawString(screen, r.X, y, strings.Repeat("━", r.W), warn)
				ix := clampInt(ov.DragCurX, r.X, r.X+r.W-1)
				drawResizeHandle(screen, layout, theme, "H", ix, y, ov.DragRatioPercent)
			}
		} else {
			x := maxInt(0, sp.DividerPos)
			for row := r.Y; row < r.Y+r.H; row++ {
				screen.SetContent(x, row, '┃', nil, warn)
			}
			if r.H > 0 {
				iy := clampInt(ov.DragCurY, r.Y, r.Y+r.H-1)
				drawResizeHandle(screen, layout, theme, "V", x, iy, ov.DragRatioPercent)
			}
		}
	}
}

func drawResizeHandle(screen tcell.Screen, layout DashboardLayout, theme Theme, orientation string, x, y, ratioPct int) {
	warn := theme.BorderHover
	grip := theme.RowSelectedDim.Foreground(extractFG(theme.BorderHover)).Bold(true)
	maxW := layout.Header.W
	footerY := layout.Footer.Y

	screen.SetContent(x, y, '✥', nil, grip)
	if orientation == "H" {
		if y-1 >= 1 {
			screen.SetContent(x, y-1, '▴', nil, warn)
		}
		if y+1 < footerY {
			screen.SetContent(x, y+1, '▾', nil, warn)
		}
		if ratioPct > 0 {
			badge := fmt.Sprintf(" ⇕ %d%% ", ratioPct)
			bx := clampInt(x+2, 1, maxInt(1, maxW-DisplayWidth(badge)-1))
			DrawString(screen, bx, y, badge, theme.ActionWarn)
		}
		return
	}

	if x-1 >= 0 {
		screen.SetContent(x-1, y, '◂', nil, warn)
	}
	if x+1 < maxW {
		screen.SetContent(x+1, y, '▸', nil, warn)
	}
	if ratioPct > 0 {
		badge := fmt.Sprintf(" ⇔ %d%% ", ratioPct)
		bx := clampInt(x-DisplayWidth(badge)/2, 1, maxInt(1, maxW-DisplayWidth(badge)-1))
		by := clampInt(y-1, 1, maxInt(1, footerY-1))
		DrawString(screen, bx, by, badge, theme.ActionWarn)
	}
}

func extractFG(st tcell.Style) tcell.Color {
	fg, _, _ := st.Decompose()
	return fg
}

func clampToRect(r PanelRect, x, y int) (int, int) {
	if x < r.X {
		x = r.X
	} else if x >= r.X+r.W {
		x = r.X + r.W - 1
	}
	if y < r.Y {
		y = r.Y
	} else if y >= r.Y+r.H {
		y = r.Y + r.H - 1
	}
	return x, y
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
