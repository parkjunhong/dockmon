// =======================================
// @author : parkjunhong77@gmail.com
// @title : 한글 2벌식 자모 단축키 정규화 및 TUI 키 입력 라우팅
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

// Package input은 TUI 대시보드의 키 입력을 정규화(한글 2벌식 자모 및 전각 문자→영문 단축키)하고
// 논리적 Action으로 라우팅하는 순수 입력 계층을 제공합니다.
package input

import (
	"github.com/gdamore/tcell/v2"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.16.3"

// Action은 TUI 이벤트 루프가 처리할 논리적 사용자 명령 열거형입니다.
type Action int

// 지원되는 TUI 논리적 입력 액션 상수입니다.
const (
	ActionNone Action = iota
	ActionQuit
	ActionInterrupt
	ActionCancel
	ActionFocusNext
	ActionFocusPrev
	ActionFocusPanel1
	ActionFocusPanel2
	ActionFocusPanel3
	ActionFocusPanel4
	ActionFocusPanel5
	ActionMoveUp
	ActionMoveDown
	ActionPageUp
	ActionPageDown
	ActionHome
	ActionEnd
	ActionMoveLeft
	ActionMoveRight
	ActionResizeUp
	ActionResizeDown
	ActionResizeLeft
	ActionResizeRight
	ActionResizeTermLeft
	ActionResizeTermRight
	ActionToggleResizeMode
	ActionHScrollLeft
	ActionHScrollRight
	ActionIntervalInc
	ActionIntervalDec
	ActionTogglePause
	ActionSpace
	ActionRefresh
	ActionToggleImageTree
	ActionInspect
	ActionCopy
	ActionColumnConfig
	ActionGeneralSettings
	ActionToggleTerminal
	ActionCopyView
	ActionStart
	ActionRestart
	ActionDeleteOrDown
	ActionStop
	ActionLogs
	ActionPull
	ActionNew
	ActionEdit
	ActionReturnDashboard
	ActionSplitTermH
	ActionSplitTermV
	ActionCycleTerm
	ActionTermNavUp
	ActionTermNavDown
	ActionTermNavLeft
	ActionTermNavRight
	ActionTermScrollUp
	ActionTermScrollDown
)

// KeyEventResult는 tcell.EventKey를 해석한 논리적 액션 및 선택적 상태바 안내 문구입니다.
type KeyEventResult struct {
	Action         Action
	Hint           string
	NormalizedRune rune
}

var korean2SetToASCII = map[rune]rune{
	// 한글 2벌식 호환 자모 (Compatibility Jamo U+3131~U+3163)
	'ㅂ': 'q', 'ㅃ': 'Q',
	'ㅈ': 'w', 'ㅉ': 'W',
	'ㄷ': 'e', 'ㄸ': 'E',
	'ㄱ': 'r', 'ㄲ': 'R',
	'ㅅ': 't', 'ㅆ': 'T',
	'ㅁ': 'a',
	'ㄴ': 's',
	'ㅇ': 'd',
	'ㄹ': 'f',
	'ㅎ': 'g',
	'ㅋ': 'z',
	'ㅌ': 'x',
	'ㅊ': 'c',
	'ㅍ': 'v',
	'ㅛ': 'y',
	'ㅕ': 'u',
	'ㅑ': 'i',
	'ㅐ': 'o', 'ㅒ': 'O',
	'ㅔ': 'p', 'ㅖ': 'P',
	'ㅗ': 'h',
	'ㅓ': 'j',
	'ㅏ': 'k',
	'ㅣ': 'l',
	'ㅠ': 'b',
	'ㅜ': 'n',
	'ㅡ': 'm',
	// 한글 조합용 초성/중성 자모 (Hangul Jamo U+1100~U+1175, macOS NFD 등 대응)
	'\u1100': 'r', '\u1101': 'R', '\u1102': 's', '\u1103': 'e', '\u1104': 'E',
	'\u1105': 'f', '\u1106': 'a', '\u1107': 'q', '\u1108': 'Q', '\u1109': 't',
	'\u110a': 'T', '\u110b': 'd', '\u110c': 'w', '\u110d': 'W', '\u110e': 'c',
	'\u110f': 'z', '\u1110': 'x', '\u1111': 'v', '\u1112': 'g',
	'\u1161': 'k', '\u1162': 'o', '\u1163': 'i', '\u1164': 'O', '\u1165': 'j',
	'\u1166': 'p', '\u1167': 'u', '\u1168': 'P', '\u1169': 'h', '\u116d': 'y',
	'\u116e': 'n', '\u1172': 'b', '\u1173': 'm', '\u1175': 'l',
}

// NormalizeShortcutRune은 한글 2벌식 자모와 전각 영숫자·기호를 대응하는 영문 ASCII 단축키로 정규화합니다.
// 완성형 한글 음절(가~힣)이 입력되면 의도치 않은 연쇄 실행을 막기 위해 0과 안내 문구를 반환합니다.
func NormalizeShortcutRune(r rune) (mapped rune, blockedHint string) {
	if ascii, ok := korean2SetToASCII[r]; ok {
		return ascii, ""
	}
	if r == '\u3000' {
		return ' ', ""
	}
	if r >= 0xFF01 && r <= 0xFF5E {
		return r - 0xFEE0, ""
	}
	if r >= 0xAC00 && r <= 0xD7A3 {
		return 0, "한글 완성형 음절이 입력되었습니다. 한/영 전환 후 영문 또는 단자모 키를 사용하세요."
	}
	return r, ""
}

// IsCtrlC는 터미널 및 입력 프로토콜(레거시 ASCII, CSI u, modifyOtherKeys)에 관계없이
// tcell.EventKey가 Ctrl+C 입력인지 판별합니다.
func IsCtrlC(ev *tcell.EventKey) bool {
	if ev == nil {
		return false
	}
	switch ev.Key() {
	case tcell.KeyCtrlC, tcell.KeyETX:
		return true
	case tcell.KeyRune:
		if (ev.Modifiers() & tcell.ModCtrl) != 0 {
			r := ev.Rune()
			return r == 'c' || r == 'C'
		}
	}
	return false
}

// TranslateKey는 tcell.EventKey를 대시보드 논리적 Action으로 변환합니다.
// ev가 nil이면 ActionNone을 반환합니다.
func TranslateKey(ev *tcell.EventKey) KeyEventResult {
	if ev == nil {
		return KeyEventResult{Action: ActionNone}
	}
	if IsCtrlC(ev) {
		return KeyEventResult{Action: ActionInterrupt}
	}

	mod := ev.Modifiers()
	hasShift := (mod & tcell.ModShift) != 0
	hasCtrl := (mod & tcell.ModCtrl) != 0
	hasAlt := (mod & tcell.ModAlt) != 0

	switch ev.Key() {
	case tcell.KeyCtrlRightSq:
		return KeyEventResult{Action: ActionReturnDashboard}
	case tcell.KeyEscape:
		return KeyEventResult{Action: ActionCancel}
	case tcell.KeyTab:
		if hasShift {
			return KeyEventResult{Action: ActionFocusPrev}
		}
		return KeyEventResult{Action: ActionFocusNext}
	case tcell.KeyBacktab:
		return KeyEventResult{Action: ActionFocusPrev}
	case tcell.KeyEnter:
		return KeyEventResult{Action: ActionInspect}
	case tcell.KeyUp:
		if hasShift && hasAlt {
			return KeyEventResult{Action: ActionTermNavUp}
		}
		if hasShift {
			return KeyEventResult{Action: ActionResizeUp}
		}
		return KeyEventResult{Action: ActionMoveUp}
	case tcell.KeyDown:
		if hasShift && hasAlt {
			return KeyEventResult{Action: ActionTermNavDown}
		}
		if hasShift {
			return KeyEventResult{Action: ActionResizeDown}
		}
		return KeyEventResult{Action: ActionMoveDown}
	case tcell.KeyLeft:
		if hasShift && hasAlt {
			return KeyEventResult{Action: ActionTermNavLeft}
		}
		if hasCtrl {
			return KeyEventResult{Action: ActionResizeTermLeft}
		}
		if hasShift {
			return KeyEventResult{Action: ActionResizeLeft}
		}
		return KeyEventResult{Action: ActionMoveLeft}
	case tcell.KeyRight:
		if hasShift && hasAlt {
			return KeyEventResult{Action: ActionTermNavRight}
		}
		if hasCtrl {
			return KeyEventResult{Action: ActionResizeTermRight}
		}
		if hasShift {
			return KeyEventResult{Action: ActionResizeRight}
		}
		return KeyEventResult{Action: ActionMoveRight}
	case tcell.KeyPgUp:
		if hasShift {
			return KeyEventResult{Action: ActionTermScrollUp}
		}
		return KeyEventResult{Action: ActionPageUp}
	case tcell.KeyPgDn:
		if hasShift {
			return KeyEventResult{Action: ActionTermScrollDown}
		}
		return KeyEventResult{Action: ActionPageDown}
	case tcell.KeyHome:
		return KeyEventResult{Action: ActionHome}
	case tcell.KeyEnd:
		return KeyEventResult{Action: ActionEnd}
	case tcell.KeyF2:
		return KeyEventResult{Action: ActionColumnConfig}
	case tcell.KeyF3:
		return KeyEventResult{Action: ActionGeneralSettings}
	case tcell.KeyF4:
		return KeyEventResult{Action: ActionToggleTerminal}
	case tcell.KeyF5:
		return KeyEventResult{Action: ActionRefresh}
	case tcell.KeyF6:
		return KeyEventResult{Action: ActionSplitTermH}
	case tcell.KeyF7:
		return KeyEventResult{Action: ActionSplitTermV}
	case tcell.KeyF8:
		return KeyEventResult{Action: ActionCycleTerm}
	case tcell.KeyF9:
		return KeyEventResult{Action: ActionCopyView}
	case tcell.KeyRune:
		raw := ev.Rune()
		if raw == 0 {
			return KeyEventResult{Action: ActionNone}
		}
		mapped, hint := NormalizeShortcutRune(raw)
		if hint != "" {
			return KeyEventResult{Action: ActionNone, Hint: hint}
		}
		return translateRuneAction(mapped)
	default:
		return KeyEventResult{Action: ActionNone}
	}
}

func translateRuneAction(r rune) KeyEventResult {
	res := KeyEventResult{NormalizedRune: r}
	switch r {
	case '1':
		res.Action = ActionFocusPanel1
	case '2':
		res.Action = ActionFocusPanel2
	case '3':
		res.Action = ActionFocusPanel3
	case '4':
		res.Action = ActionFocusPanel4
	case '5':
		res.Action = ActionFocusPanel5
	case 'q', 'Q':
		res.Action = ActionQuit
	case 'w', 'W':
		res.Action = ActionToggleResizeMode
	case '[':
		res.Action = ActionHScrollLeft
	case ']':
		res.Action = ActionHScrollRight
	case '+', '=':
		res.Action = ActionIntervalInc
	case '-', '_':
		res.Action = ActionIntervalDec
	case ' ':
		res.Action = ActionSpace
	case 't', 'T':
		res.Action = ActionToggleImageTree
	case 'y', 'Y':
		res.Action = ActionCopy
	case 'c', 'C':
		res.Action = ActionColumnConfig
	case 'o', 'O':
		res.Action = ActionGeneralSettings
	case 's', 'S':
		res.Action = ActionStart
	case 'r', 'R':
		res.Action = ActionRestart
	case 'd', 'D':
		res.Action = ActionDeleteOrDown
	case 'x', 'X':
		res.Action = ActionStop
	case 'l', 'L':
		res.Action = ActionLogs
	case 'p', 'P':
		res.Action = ActionPull
	case 'n', 'N':
		res.Action = ActionNew
	case 'e', 'E':
		res.Action = ActionEdit
	default:
		res.Action = ActionNone
	}
	return res
}

// TranslateTerminalKey는 [5] TERMINAL 포커스 중에 dockmon이 최우선 가로채기해야 하는 제어 키만 판별합니다.
// 해당하지 않는 모든 키(Ctrl+C, 한글 입력 포함)는 ActionNone을 반환해 PTY로 원문 전달합니다.
func TranslateTerminalKey(ev *tcell.EventKey) Action {
	if ev == nil {
		return ActionNone
	}
	mod := ev.Modifiers()
	hasShift := (mod & tcell.ModShift) != 0
	hasAlt := (mod & tcell.ModAlt) != 0
	hasCtrl := (mod & tcell.ModCtrl) != 0

	switch ev.Key() {
	case tcell.KeyCtrlRightSq:
		return ActionReturnDashboard
	case tcell.KeyF4:
		return ActionToggleTerminal
	case tcell.KeyF5:
		return ActionRefresh
	case tcell.KeyF6:
		return ActionSplitTermH
	case tcell.KeyF7:
		return ActionSplitTermV
	case tcell.KeyF8:
		return ActionCycleTerm
	case tcell.KeyF9:
		return ActionCopyView
	case tcell.KeyUp:
		if hasShift && hasAlt {
			return ActionTermNavUp
		}
	case tcell.KeyDown:
		if hasShift && hasAlt {
			return ActionTermNavDown
		}
	case tcell.KeyLeft:
		if hasShift && hasAlt {
			return ActionTermNavLeft
		}
	case tcell.KeyRight:
		if hasShift && hasAlt {
			return ActionTermNavRight
		}
	case tcell.KeyPgUp:
		if hasShift {
			return ActionTermScrollUp
		}
	case tcell.KeyPgDn:
		if hasShift {
			return ActionTermScrollDown
		}
	case tcell.KeyRune:
		if hasCtrl && ev.Rune() == ']' {
			return ActionReturnDashboard
		}
	}
	return ActionNone
}
