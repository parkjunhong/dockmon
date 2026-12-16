// =======================================
// @author : parkjunhong77@gmail.com
// @title : tcell 키 이벤트를 PTY 바이트 시퀀스로 변환하는 인코더
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package terminal

import (
	"fmt"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

// KeyToPTYBytes는 tcell.EventKey를 xterm-256color 호환 PTY 입력 바이트 시퀀스로 변환합니다.
// 한글 완성형/자모 등 일반 유니코드 입력은 단축키 변환 없이 UTF-8 그대로 전달합니다.
func KeyToPTYBytes(ev *tcell.EventKey, appCursorKeys bool) []byte {
	if ev == nil {
		return nil
	}
	mod := ev.Modifiers()
	xtermMod := xtermModifierCode(mod)

	switch ev.Key() {
	case tcell.KeyEnter:
		return []byte{'\r'}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if mod&tcell.ModAlt != 0 {
			return []byte{'\x1b', 0x7f}
		}
		return []byte{0x7f}
	case tcell.KeyTab:
		if mod&tcell.ModShift != 0 {
			return []byte("\x1b[Z")
		}
		return []byte{'\t'}
	case tcell.KeyBacktab:
		return []byte("\x1b[Z")
	case tcell.KeyEscape:
		return []byte{'\x1b'}
	case tcell.KeyUp:
		return cursorKeyBytes('A', appCursorKeys, xtermMod)
	case tcell.KeyDown:
		return cursorKeyBytes('B', appCursorKeys, xtermMod)
	case tcell.KeyRight:
		return cursorKeyBytes('C', appCursorKeys, xtermMod)
	case tcell.KeyLeft:
		return cursorKeyBytes('D', appCursorKeys, xtermMod)
	case tcell.KeyHome:
		return cursorKeyBytes('H', appCursorKeys, xtermMod)
	case tcell.KeyEnd:
		return cursorKeyBytes('F', appCursorKeys, xtermMod)
	case tcell.KeyInsert:
		return tildeKeyBytes(2, xtermMod)
	case tcell.KeyDelete:
		return tildeKeyBytes(3, xtermMod)
	case tcell.KeyPgUp:
		return tildeKeyBytes(5, xtermMod)
	case tcell.KeyPgDn:
		return tildeKeyBytes(6, xtermMod)
	case tcell.KeyF1:
		return []byte("\x1bOP")
	case tcell.KeyF2:
		return []byte("\x1bOQ")
	case tcell.KeyF3:
		return []byte("\x1bOR")
	case tcell.KeyF4:
		return []byte("\x1bOS")
	case tcell.KeyF5:
		return []byte("\x1b[15~")
	case tcell.KeyF6:
		return []byte("\x1b[17~")
	case tcell.KeyF7:
		return []byte("\x1b[18~")
	case tcell.KeyF8:
		return []byte("\x1b[19~")
	case tcell.KeyF9:
		return []byte("\x1b[20~")
	case tcell.KeyF10:
		return []byte("\x1b[21~")
	case tcell.KeyF11:
		return []byte("\x1b[23~")
	case tcell.KeyF12:
		return []byte("\x1b[24~")
	case tcell.KeyRune:
		r := ev.Rune()
		if r == 0 {
			return nil
		}
		if mod&tcell.ModCtrl != 0 && r >= '@' && r <= '_' {
			b := byte(r - '@')
			if mod&tcell.ModAlt != 0 {
				return []byte{'\x1b', b}
			}
			return []byte{b}
		}
		if mod&tcell.ModCtrl != 0 && r >= 'a' && r <= 'z' {
			b := byte(r-'a') + 1
			if mod&tcell.ModAlt != 0 {
				return []byte{'\x1b', b}
			}
			return []byte{b}
		}
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], r)
		if mod&tcell.ModAlt != 0 {
			out := make([]byte, 0, n+1)
			out = append(out, '\x1b')
			out = append(out, buf[:n]...)
			return out
		}
		out := make([]byte, n)
		copy(out, buf[:n])
		return out
	default:
		k := ev.Key()
		// tcell/v2: KeyCtrlSpace(64) .. KeyCtrlUnderscore(95) -> 0x00 .. 0x1f
		if k >= tcell.KeyCtrlSpace && k <= tcell.KeyCtrlUnderscore {
			b := byte(k - tcell.KeyCtrlSpace)
			if mod&tcell.ModAlt != 0 {
				return []byte{'\x1b', b}
			}
			return []byte{b}
		}
		// CSI u / modifyOtherKeys 등 ASCII 제어 코드(KeyNUL=0 .. KeyUS=31, 예: KeyETX=3) 직접 전달 대응
		if k >= tcell.KeyNUL && k <= tcell.KeyUS {
			b := byte(k)
			if mod&tcell.ModAlt != 0 {
				return []byte{'\x1b', b}
			}
			return []byte{b}
		}
	}
	return nil
}

func xtermModifierCode(mod tcell.ModMask) int {
	code := 1
	if mod&tcell.ModShift != 0 {
		code += 1
	}
	if mod&tcell.ModAlt != 0 {
		code += 2
	}
	if mod&tcell.ModCtrl != 0 {
		code += 4
	}
	return code
}

func cursorKeyBytes(letter byte, appMode bool, xtermMod int) []byte {
	if xtermMod > 1 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", xtermMod, letter))
	}
	if appMode {
		return []byte{'\x1b', 'O', letter}
	}
	return []byte{'\x1b', '[', letter}
}

func tildeKeyBytes(num int, xtermMod int) []byte {
	if xtermMod > 1 {
		return []byte(fmt.Sprintf("\x1b[%d;%d~", num, xtermMod))
	}
	return []byte(fmt.Sprintf("\x1b[%d~", num))
}
