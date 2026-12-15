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
		{"ctrl-c", tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl), ActionForceQuit},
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
