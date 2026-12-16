// =======================================
// @author : parkjunhong77@gmail.com
// @title : 한글 2벌식 단축키 정규화 및 키 라우팅 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package input

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestNormalizeShortcutRuneKorean2SetAndFullwidth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   rune
		want rune
	}{
		{'ㅂ', 'q'},
		{'ㅃ', 'Q'},
		{'ㅅ', 't'},
		{'ㅛ', 'y'},
		{'ㅊ', 'c'},
		{'ㅐ', 'o'},
		{'ㅔ', 'p'},
		{'ㄴ', 's'},
		{'ㄱ', 'r'},
		{'ㅇ', 'd'},
		{'ㅌ', 'x'},
		{'ㅣ', 'l'},
		{'ㅜ', 'n'},
		{'ㄷ', 'e'},
		{'\u1107', 'q'}, // 조합용 초성 ㅂ
		{'\u116d', 'y'}, // 조합용 중성 ㅛ
		{'ｑ', 'q'},      // 전각 ASCII
		{'\u3000', ' '}, // 전각 공백
	}

	for _, tc := range cases {
		got, hint := NormalizeShortcutRune(tc.in)
		if hint != "" || got != tc.want {
			t.Errorf("NormalizeShortcutRune(%q) = (%q, %q), want (%q, \"\")", tc.in, got, hint, tc.want)
		}
	}

	// 완성형 한글 음절 차단 검증
	got, hint := NormalizeShortcutRune('요')
	if got != 0 || hint == "" {
		t.Fatalf("composed Hangul syllable should be blocked with hint, got (%q, %q)", got, hint)
	}
}

func TestTranslateKeyActionsAndModifiers(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		ev   *tcell.EventKey
		want Action
	}{
		{"nil event", nil, ActionNone},
		{"ctrl-c", tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl), ActionInterrupt},
		{"etx ctrl-c", tcell.NewEventKey(tcell.KeyETX, 0, tcell.ModCtrl), ActionInterrupt},
		{"ctrl-rune-c", tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModCtrl), ActionInterrupt},
		{"tab", tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone), ActionFocusNext},
		{"shift-tab", tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone), ActionFocusPrev},
		{"up", tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone), ActionMoveUp},
		{"shift-up", tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModShift), ActionResizeUp},
		{"shift-left", tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModShift), ActionResizeLeft},
		{"ctrl-right", tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModCtrl), ActionResizeTermRight},
		{"f2", tcell.NewEventKey(tcell.KeyF2, 0, tcell.ModNone), ActionColumnConfig},
		{"f3", tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone), ActionGeneralSettings},
		{"f4", tcell.NewEventKey(tcell.KeyF4, 0, tcell.ModNone), ActionToggleTerminal},
		{"f5", tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone), ActionRefresh},
		{"f9", tcell.NewEventKey(tcell.KeyF9, 0, tcell.ModNone), ActionCopyView},
		{"korean ㅂ -> quit", tcell.NewEventKey(tcell.KeyRune, 'ㅂ', tcell.ModNone), ActionQuit},
		{"korean ㅅ -> tree", tcell.NewEventKey(tcell.KeyRune, 'ㅅ', tcell.ModNone), ActionToggleImageTree},
		{"korean ㅛ -> copy", tcell.NewEventKey(tcell.KeyRune, 'ㅛ', tcell.ModNone), ActionCopy},
		{"panel 3", tcell.NewEventKey(tcell.KeyRune, '3', tcell.ModNone), ActionFocusPanel3},
		{"hscroll left", tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModNone), ActionHScrollLeft},
		{"interval inc", tcell.NewEventKey(tcell.KeyRune, '+', tcell.ModNone), ActionIntervalInc},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := TranslateKey(tc.ev)
			if res.Action != tc.want {
				t.Fatalf("TranslateKey(%s) = %v, want %v", tc.name, res.Action, tc.want)
			}
		})
	}

	// 완성형 음절 키 이벤트는 ActionNone + 안내 문구 반환
	res := TranslateKey(tcell.NewEventKey(tcell.KeyRune, '가', tcell.ModNone))
	if res.Action != ActionNone || res.Hint == "" {
		t.Fatalf("composed syllable event unexpected: %+v", res)
	}
}

func TestTranslateTerminalKeyInterceptAndPassThrough(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		ev   *tcell.EventKey
		want Action
	}{
		{"ctrl-]", tcell.NewEventKey(tcell.KeyCtrlRightSq, 0, tcell.ModCtrl), ActionReturnDashboard},
		{"f4", tcell.NewEventKey(tcell.KeyF4, 0, tcell.ModNone), ActionToggleTerminal},
		{"f6", tcell.NewEventKey(tcell.KeyF6, 0, tcell.ModNone), ActionSplitTermH},
		{"f7", tcell.NewEventKey(tcell.KeyF7, 0, tcell.ModNone), ActionSplitTermV},
		{"f8", tcell.NewEventKey(tcell.KeyF8, 0, tcell.ModNone), ActionCycleTerm},
		{"shift-alt-up", tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModShift|tcell.ModAlt), ActionTermNavUp},
		{"shift-alt-right", tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift|tcell.ModAlt), ActionTermNavRight},
		{"shift-pgup", tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModShift), ActionTermScrollUp},
		{"ctrl-c passes to PTY", tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl), ActionNone},
		{"etx ctrl-c passes to PTY", tcell.NewEventKey(tcell.KeyETX, 0, tcell.ModCtrl), ActionNone},
		{"korean passes to PTY", tcell.NewEventKey(tcell.KeyRune, 'ㅂ', tcell.ModNone), ActionNone},
	}

	for _, tc := range cases {
		if got := TranslateTerminalKey(tc.ev); got != tc.want {
			t.Errorf("TranslateTerminalKey(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDetectHoverTitlePriorityOverHorizontalDivider(t *testing.T) {
	t.Parallel()

	// 가로 분할(H)된 상/하 터미널에서 하단 패인 #2의 타이틀 바(y=16)가 divider_pos(16)와 겹치는 상황
	geo := MouseGeometry{
		FooterY:      31,
		TopPanel:     Rect{Y: 1, X: 0, H: 15, W: 80},
		BridgeList:   Rect{Y: 16, X: 0, H: 15, W: 40},
		BridgeDetail: Rect{Y: 16, X: 40, H: 15, W: 40},
		HasTerminal:  true,
		TerminalPane: Rect{Y: 1, X: 80, H: 30, W: 60},
		TermLeaves: []TermLeafHit{
			{
				PaneID:    1,
				Rect:      Rect{Y: 1, X: 80, H: 15, W: 60},
				TitleSpan: Span{StartX: 82, EndX: 100},
				BtnHSpan:  Span{StartX: 132, EndX: 135},
				BtnVSpan:  Span{StartX: 135, EndX: 138},
			},
			{
				PaneID:    2,
				Rect:      Rect{Y: 16, X: 80, H: 15, W: 60},
				TitleSpan: Span{StartX: 82, EndX: 100},
				BtnHSpan:  Span{StartX: 132, EndX: 135},
				BtnVSpan:  Span{StartX: 135, EndX: 138},
			},
		},
		TermSplits: []TermSplitHit{
			{
				SplitID:     1,
				Orientation: "H",
				Rect:        Rect{Y: 1, X: 80, H: 30, W: 60},
				DividerPos:  16,
			},
		},
	}

	// 하단 패인 타이틀 바 클릭: term_node가 아닌 term_title이 최우선 판정되어야 함
	ht := DetectHover(geo, 88, 16)
	if ht.Kind != HoverTermTitle || ht.ID != 2 || ht.Pointer != "grab" {
		t.Fatalf("DetectHover(88, 16) = %+v, want HoverTermTitle ID=2 grab", ht)
	}

	// 타이틀 바 밖(x=110, y=16)은 내부 분할선 term_node로 판정
	ht = DetectHover(geo, 110, 16)
	if ht.Kind != HoverTermNode || ht.ID != 1 || ht.Pointer != "ns-resize" {
		t.Fatalf("DetectHover(110, 16) = %+v, want HoverTermNode ID=1 ns-resize", ht)
	}

	// 분할 버튼 우선 판정
	ht = DetectHover(geo, 133, 16)
	if ht.Kind != HoverTermBtnH || ht.ID != 2 {
		t.Fatalf("DetectHover(133, 16) = %+v, want HoverTermBtnH ID=2", ht)
	}

	// 대시보드 경계선 3종
	if got := DetectHover(geo, 80, 10); got.Kind != HoverTermSplit || got.Pointer != "ew-resize" {
		t.Errorf("term_split hover = %+v", got)
	}
	if got := DetectHover(geo, 20, 15); got.Kind != HoverDashV || got.Pointer != "ns-resize" {
		t.Errorf("dash_v hover = %+v", got)
	}
	if got := DetectHover(geo, 39, 22); got.Kind != HoverDashH || got.Pointer != "ew-resize" {
		t.Errorf("dash_h hover = %+v", got)
	}

	// 좌측 로그 모달 오픈 시: term_split 및 [5] 핸들은 유지, 좌측 내부 dash_v/dash_h만 비활성
	geoWithLog := geo
	geoWithLog.LogModalOpen = true
	if got := DetectHover(geoWithLog, 80, 10); got.Kind != HoverTermSplit {
		t.Errorf("term_split hover with LogModalOpen = %+v, want HoverTermSplit", got)
	}
	if got := DetectHover(geoWithLog, 88, 16); got.Kind != HoverTermTitle {
		t.Errorf("term_title hover with LogModalOpen = %+v, want HoverTermTitle", got)
	}
	if got := DetectHover(geoWithLog, 20, 15); got.Kind != HoverNone {
		t.Errorf("dash_v hover with LogModalOpen = %+v, want HoverNone", got)
	}
	if got := DetectHover(geoWithLog, 39, 22); got.Kind != HoverNone {
		t.Errorf("dash_h hover with LogModalOpen = %+v, want HoverNone", got)
	}

	// OSC 22 중복 출력 억제 검증
	var buf bytes.Buffer
	pw := NewOSC22PointerWriter(&buf)
	pw.SetPointer("ew-resize")
	pw.SetPointer("ew-resize")
	pw.SetPointer("default")
	if buf.String() != "\x1b]22;ew-resize\x07\x1b]22;default\x07" {
		t.Errorf("OSC22 output = %q", buf.String())
	}

	// 영역 클램핑 및 상태바 문구 검증
	inner := geo.TopPanel.InnerRect()
	cx, cy := inner.Clamp(999, -5)
	if cx != inner.X+inner.W-1 || cy != inner.Y {
		t.Errorf("Clamp(999, -5) = (%d, %d), want (%d, %d)", cx, cy, inner.X+inner.W-1, inner.Y)
	}
	if !strings.Contains(SelectionDragStatusNote("[1]", "menu"), "놓으면 선택 메뉴") {
		t.Errorf("menu status note mismatch")
	}
	if !strings.Contains(SelectionDragStatusNote("[1]", "auto_copy"), "놓으면 복사") {
		t.Errorf("auto_copy status note mismatch")
	}
}
