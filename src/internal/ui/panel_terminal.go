// =======================================
// @author : parkjunhong77@gmail.com
// @title : [5] BSP 분할 내부 터미널 렌더러 및 반투명 드래그 도킹 프리뷰
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
)

// TermSelectionOverlay는 특정 [5.x] 내부 터미널 리프의 뷰포트 내 텍스트 선택 좌표(0-based 행/열)입니다.
type TermSelectionOverlay struct {
	PaneID   int
	StartRow int
	StartCol int
	EndRow   int
	EndCol   int
}

// TerminalRenderOpts는 [5] TERMINAL 워크스페이스 렌더링에 전달되는 상호작용 상태 옵션입니다.
type TerminalRenderOpts struct {
	Focused           bool
	SkipLayout        bool
	AllowSingleDrag   bool
	DragSourceID      int
	DropPreviewPaneID int
	DropPreviewZone   terminal.DropZone
	HoverKind         string
	HoverID           int
	Selection         *TermSelectionOverlay
}

// RenderTerminalWorkspace는 [5] TERMINAL 영역에 BSP 분할된 모든 리프 패인과
// 타이틀 바·분할 버튼·커서·선택 반전·반투명 도킹 프리뷰를 렌더링합니다.
func RenderTerminalWorkspace(screen tcell.Screen, rect PanelRect, theme Theme, ws *terminal.Workspace, opts TerminalRenderOpts) {
	if ws == nil || !ws.HasLeaves() || rect.W < 4 || rect.H < 3 {
		return
	}
	if !opts.SkipLayout {
		ws.Layout(terminal.Rect{Y: rect.Y, X: rect.X, H: rect.H, W: rect.W})
	}
	leaves := ws.AllLeaves()
	multi := len(leaves) > 1
	allowDrag := multi || opts.AllowSingleDrag
	activeID := ws.ActivePaneID()

	for _, leaf := range leaves {
		if !leaf.HasRect {
			continue
		}
		lr := PanelRect{
			Y: leaf.LastRect.Y,
			X: leaf.LastRect.X,
			H: leaf.LastRect.H,
			W: leaf.LastRect.W,
		}
		isLeafFocused := opts.Focused && leaf.PaneID == activeID
		isDragSrc := opts.DragSourceID > 0 && opts.DragSourceID == leaf.PaneID

		var dropZone terminal.DropZone
		if opts.DropPreviewPaneID == leaf.PaneID {
			dropZone = opts.DropPreviewZone
		}

		hoverPart := ""
		if opts.DragSourceID == 0 && opts.HoverID == leaf.PaneID {
			switch opts.HoverKind {
			case "term_title":
				if allowDrag {
					hoverPart = "title"
				}
			case "term_btn_h":
				hoverPart = "btn_h"
			case "term_btn_v":
				hoverPart = "btn_v"
			}
		}

		var leafSel *TermSelectionOverlay
		if opts.Selection != nil && opts.Selection.PaneID == leaf.PaneID {
			leafSel = opts.Selection
		}

		renderTerminalLeaf(screen, lr, theme, leaf, multi, isLeafFocused, isDragSrc, dropZone, hoverPart, leafSel)
	}
}

func renderTerminalLeaf(
	screen tcell.Screen,
	rect PanelRect,
	theme Theme,
	leaf *terminal.TermLeaf,
	multi bool,
	focused bool,
	isDragSrc bool,
	dropZone terminal.DropZone,
	hoverPart string,
	sel *TermSelectionOverlay,
) {
	if rect.W < 4 || rect.H < 3 {
		return
	}
	FillRect(screen, rect, theme.Base)

	borderStyle := theme.Border
	if isDragSrc {
		borderStyle = theme.BorderHover
	} else if focused {
		borderStyle = theme.BorderFocus
	}
	DrawBox(screen, rect, borderStyle, "", borderStyle)

	snap := leaf.Pane.Emulator().Snapshot()
	shellName := leaf.Pane.ShellName()
	var title string
	if multi {
		title = fmt.Sprintf("[5.%d] %s", leaf.PaneID, shellName)
	} else {
		title = fmt.Sprintf("[5] TERMINAL (%s)", shellName)
	}
	if snap.ScrollOffset > 0 {
		title += fmt.Sprintf(" [SB -%d]", snap.ScrollOffset)
	}
	if isDragSrc {
		title += " [이동 중]"
	}

	// 우측 분할 버튼 [─][│] 위치 확보
	btnHLabel := "[─]"
	btnVLabel := "[│]"
	btnHW := DisplayWidth(btnHLabel)
	btnVW := DisplayWidth(btnVLabel)
	buttonsTotalW := btnHW + btnVW + 1

	leaf.BtnHSpan = terminal.Span{StartX: -1, EndX: -1}
	leaf.BtnVSpan = terminal.Span{StartX: -1, EndX: -1}

	titleAvail := rect.W - 4
	showButtons := rect.W >= 20
	if showButtons {
		titleAvail = rect.W - 4 - buttonsTotalW
	}
	if titleAvail < 4 {
		titleAvail = maxInt(1, rect.W-4)
		showButtons = false
	}

	titleText := " " + TruncateDisplay(title, maxInt(1, titleAvail-2), "…") + " "
	titleStyle := borderStyle
	if hoverPart == "title" || isDragSrc {
		titleStyle = theme.BorderHover
	} else if focused {
		titleStyle = theme.TabActive
	}
	titleX := rect.X + 2
	DrawString(screen, titleX, rect.Y, titleText, titleStyle)
	leaf.TitleSpan = terminal.Span{
		StartX: titleX,
		EndX:   titleX + DisplayWidth(titleText),
	}

	if showButtons {
		btnVX := rect.X + rect.W - 2 - btnVW
		btnHX := btnVX - btnHW
		btnHStyle := theme.Dim
		if hoverPart == "btn_h" {
			btnHStyle = theme.BorderHover
		}
		btnVStyle := theme.Dim
		if hoverPart == "btn_v" {
			btnVStyle = theme.BorderHover
		}
		DrawString(screen, btnHX, rect.Y, btnHLabel, btnHStyle)
		DrawString(screen, btnVX, rect.Y, btnVLabel, btnVStyle)
		leaf.BtnHSpan = terminal.Span{StartX: btnHX, EndX: btnHX + btnHW}
		leaf.BtnVSpan = terminal.Span{StartX: btnVX, EndX: btnVX + btnVW}
	}

	// 내부 VT100 셀 렌더링
	innerX := rect.X + 1
	innerY := rect.Y + 1
	innerW := rect.W - 2
	innerH := rect.H - 2

	var selR1, selC1, selR2, selC2 int
	hasSel := false
	if sel != nil {
		selR1, selC1, selR2, selC2 = normalizeRowCol(sel.StartRow, sel.StartCol, sel.EndRow, sel.EndCol)
		hasSel = true
	}

	for r := 0; r < innerH && r < len(snap.Cells); r++ {
		row := snap.Cells[r]
		sy := innerY + r
		for c := 0; c < innerW && c < len(row); c++ {
			cell := row[c]
			if cell.Width == 0 {
				continue
			}
			ch := cell.Rune
			if ch == 0 {
				ch = ' '
			}
			st := cell.Style()
			if cell.FG == tcell.ColorDefault && cell.BG == tcell.ColorDefault && !cell.Reverse {
				// 기본 전경색이 테마 Base와 조화되도록 유지
				st = mergeWithDefaultFG(st, theme.Base)
			}
			if hasSel && isCellSelected(r, c, selR1, selC1, selR2, selC2) {
				st = st.Reverse(true)
			}
			if focused && snap.CursorVisible && r == snap.CursorY && c == snap.CursorX {
				st = st.Reverse(true)
			}
			if cell.Width == 2 && c+1 >= innerW {
				screen.SetContent(innerX+c, sy, ' ', nil, st)
				continue
			}
			screen.SetContent(innerX+c, sy, ch, nil, st)
		}
	}

	// 드래그 도킹 반투명 프리뷰 오버레이
	if dropZone != terminal.ZoneNone {
		renderDropPreviewOverlay(screen, rect, theme, dropZone)
	}
}

func mergeWithDefaultFG(st tcell.Style, base tcell.Style) tcell.Style {
	baseFG, _, _ := base.Decompose()
	return st.Foreground(baseFG)
}

func renderDropPreviewOverlay(screen tcell.Screen, rect PanelRect, theme Theme, zone terminal.DropZone) {
	inner := PanelRect{Y: rect.Y + 1, X: rect.X + 1, H: maxInt(1, rect.H-2), W: maxInt(1, rect.W-2)}
	var pv PanelRect
	var badge string

	switch zone {
	case terminal.ZoneTop:
		h := maxInt(1, inner.H/2)
		pv = PanelRect{Y: inner.Y, X: inner.X, H: h, W: inner.W}
		badge = " ▲ TOP SPLIT "
	case terminal.ZoneBottom:
		h := maxInt(1, inner.H/2)
		pv = PanelRect{Y: inner.Y + inner.H - h, X: inner.X, H: h, W: inner.W}
		badge = " ▼ BOTTOM SPLIT "
	case terminal.ZoneLeft:
		w := maxInt(2, inner.W/2)
		pv = PanelRect{Y: inner.Y, X: inner.X, H: inner.H, W: w}
		badge = " ◀ LEFT SPLIT "
	case terminal.ZoneRight:
		w := maxInt(2, inner.W/2)
		pv = PanelRect{Y: inner.Y, X: inner.X + inner.W - w, H: inner.H, W: w}
		badge = " ▶ RIGHT SPLIT "
	default:
		pv = inner
		badge = " ⇄ SWAP PANE "
	}

	// 기존 문자를 유지하면서 반투명 틴트 배경(theme.DropPreview)을 덧입힘
	_, pvBG, _ := theme.DropPreview.Decompose()
	for y := pv.Y; y < pv.Y+pv.H; y++ {
		for x := pv.X; x < pv.X+pv.W; x++ {
			mainc, combc, st, _ := screen.GetContent(x, y)
			if mainc == 0 {
				mainc = ' '
			}
			screen.SetContent(x, y, mainc, combc, st.Background(pvBG))
		}
	}

	badgeText := TruncateDisplay(badge, pv.W, "…")
	bx := pv.X + maxInt(0, (pv.W-DisplayWidth(badgeText))/2)
	by := pv.Y + pv.H/2
	DrawString(screen, bx, by, badgeText, theme.DropPreview)
}

func normalizeRowCol(r1, c1, r2, c2 int) (int, int, int, int) {
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		return r2, c2, r1, c1
	}
	return r1, c1, r2, c2
}

func isCellSelected(r, c, r1, c1, r2, c2 int) bool {
	if r < r1 || r > r2 {
		return false
	}
	if r == r1 && c < c1 {
		return false
	}
	if r == r2 && c > c2 {
		return false
	}
	return true
}
