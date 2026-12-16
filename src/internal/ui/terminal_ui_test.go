// =======================================
// @author : parkjunhong77@gmail.com
// @title : [5] BSP 터미널 렌더러, 도킹 프리뷰 및 호버·선택 오버레이 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
)

func TestRenderTerminalWorkspaceDropPreviewAndButtons(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(160, 32)

	ws := terminal.NewWorkspaceWithFactory(func(rows, cols int) (*terminal.Pane, error) {
		p := terminal.NewStaticPane("bash", rows, cols)
		p.Emulator().Feed("hello dockmon\r\n")
		return p, nil
	}, nil)
	if ok, err := ws.EnsureOpen(); !ok || err != nil {
		t.Fatalf("EnsureOpen: ok=%v err=%v", ok, err)
	}
	termRect := PanelRect{Y: 1, X: 90, H: 30, W: 70}
	ws.Layout(terminal.Rect{Y: termRect.Y, X: termRect.X, H: termRect.H, W: termRect.W})
	if id2, _, err := ws.SplitActive(terminal.OrientationH); err != nil || id2 != 2 {
		t.Fatalf("SplitActive: id=%d err=%v", id2, err)
	}

	th := ResolveTheme(config.ThemeTokyoNight)
	RenderTerminalWorkspace(sim, termRect, th, ws, TerminalRenderOpts{
		Focused:           true,
		DragSourceID:      2,
		DropPreviewPaneID: 1,
		DropPreviewZone:   terminal.ZoneRight,
		Selection: &TermSelectionOverlay{
			PaneID:   2,
			StartRow: 0,
			StartCol: 0,
			EndRow:   0,
			EndCol:   4,
		},
	})
	sim.Show()

	leaves := ws.AllLeaves()
	if len(leaves) != 2 {
		t.Fatalf("leaves count = %d, want 2", len(leaves))
	}
	for _, lf := range leaves {
		if lf.TitleSpan.StartX < termRect.X || lf.BtnHSpan.StartX < termRect.X || lf.BtnVSpan.StartX < termRect.X {
			t.Errorf("leaf #%d spans invalid: title=%+v h=%+v v=%+v", lf.PaneID, lf.TitleSpan, lf.BtnHSpan, lf.BtnVSpan)
		}
	}

	// 드래그 도킹 반투명 프리뷰 배지 표시 확인
	leaf1 := ws.FindLeaf(1)
	txt := ExtractScreenSelection(sim, PanelRect{
		Y: leaf1.LastRect.Y + 1,
		X: leaf1.LastRect.X + 1,
		H: leaf1.LastRect.H - 2,
		W: leaf1.LastRect.W - 2,
	}, leaf1.LastRect.X+1, leaf1.LastRect.Y+1, leaf1.LastRect.X+leaf1.LastRect.W-2, leaf1.LastRect.Y+leaf1.LastRect.H-2)
	if !strings.Contains(txt, "RIGHT SPLIT") {
		t.Errorf("drop preview badge missing in leaf1: %q", txt)
	}
}

func TestExtractScreenSelectionWideCharsAndResizeOverlays(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(160, 32)

	th := ResolveTheme(config.ThemeTokyoNight)
	cfg := config.DefaultGeneralConfig()
	layout := ComputeDashboard(32, 160, cfg, true)

	DrawBox(sim, layout.TopPanel, th.BorderFocus, "", th.BorderFocus)
	DrawString(sim, layout.TopPanel.X+1, layout.TopPanel.Y+1, "컨테이너 nginx-web Up 2h", th.Base)
	DrawString(sim, layout.TopPanel.X+1, layout.TopPanel.Y+2, "두번째 줄 postgres-db", th.Base)

	inner := PanelRect{
		Y: layout.TopPanel.Y + 1,
		X: layout.TopPanel.X + 1,
		H: layout.TopPanel.H - 2,
		W: layout.TopPanel.W - 2,
	}

	// 의도적으로 패널 바깥 좌표를 넘겨 클램핑 확인
	got := ExtractScreenSelection(sim, inner, inner.X-10, inner.Y, inner.X+999, inner.Y+1)
	if !strings.Contains(got, "컨테이너 nginx-web Up 2h") || !strings.Contains(got, "두번째 줄 postgres-db") {
		t.Fatalf("ExtractScreenSelection unexpected: %q", got)
	}

	// 반전 오버레이 및 호버/드래그 핸들 렌더링 검증
	RenderPanelSelectionOverlay(sim, PanelSelectionOverlay{
		InnerRect: inner,
		StartX:    inner.X,
		StartY:    inner.Y,
		EndX:      inner.X + 10,
		EndY:      inner.Y,
	})
	_, _, st, _ := sim.GetContent(inner.X, inner.Y)
	_, _, attr := st.Decompose()
	if (attr & tcell.AttrReverse) == 0 {
		t.Errorf("selected cell should have AttrReverse")
	}

	RenderResizeOverlays(sim, layout, nil, th, OverlayState{
		HoverKind: "dash_v",
	})
	mainc, _, _, _ := sim.GetContent(layout.TopPanel.X, layout.BridgeList.Y-1)
	if mainc != '━' {
		t.Errorf("hover dash_v char = %q, want '━'", mainc)
	}

	RenderResizeOverlays(sim, layout, nil, th, OverlayState{
		DragKind:         "term_split",
		DragCurX:         layout.TerminalPane.X,
		DragCurY:         15,
		DragRatioPercent: 56,
	})
	gripc, _, _, _ := sim.GetContent(layout.TerminalPane.X, 15)
	if gripc != '✥' {
		t.Errorf("drag handle center char = %q, want '✥'", gripc)
	}
}

func TestCopyBufferViewRenderBorderlessAndKeys(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(120, 28)

	cv := NewCopyBufferView("Container alpha", "NAMES : alpha\nIMAGE : nginx:1.27\n한글 요약 테스트", true)
	cv.Render(sim, ResolveTheme(config.ThemeTokyoNight))
	sim.Show()

	// x=0에 세로 벽(│) 없이 바로 원문 첫 글자('N')가 출력되어야 함
	firstChar, _, _, _ := sim.GetContent(0, cv.lastRect.Y+1)
	if firstChar != 'N' {
		t.Fatalf("CopyBufferView body x=0 char = %q, want 'N' (borderless)", firstChar)
	}

	if !cv.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)) {
		t.Errorf("KeyDown should keep CopyBufferView open")
	}
	if cv.HandleKey(tcell.NewEventKey(tcell.KeyF9, 0, tcell.ModNone)) {
		t.Errorf("F9 should close CopyBufferView")
	}
	if cv.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'ㅂ', tcell.ModNone)) {
		t.Errorf("Korean 'ㅂ'(q) should close CopyBufferView")
	}
}
