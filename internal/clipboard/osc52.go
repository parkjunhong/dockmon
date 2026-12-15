// =======================================
// @author : parkjunhong77@gmail.com
// @title : 터미널 OSC 52 클립보드 이스케이프 인코더(tmux 패스스루 지원)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import (
	"encoding/base64"
	"io"
	"os"

	"golang.org/x/term"
)

// MaxOSC52Bytes는 OSC 52 이스케이프 시퀀스로 전송할 원문 바이트 상한(약 75KB, Base64 100KB 이내)입니다.
const MaxOSC52Bytes = 74994

// FormatOSC52는 UTF-8 텍스트를 OSC 52 시퀀스(tmux 내부에서는 DCS 패스스루 포함)로 인코딩합니다.
func FormatOSC52(text string, inTmux bool) string {
	raw := []byte(text)
	if len(raw) > MaxOSC52Bytes {
		raw = raw[len(raw)-MaxOSC52Bytes:]
	}
	b64 := base64.StdEncoding.EncodeToString(raw)
	if inTmux {
		return "\x1bPtmux;\x1b\x1b]52;c;" + b64 + "\x07\x1b\\"
	}
	return "\x1b]52;c;" + b64 + "\x07"
}

// WriteOSC52To는 지정 Writer에 OSC 52 시퀀스를 기록합니다.
func WriteOSC52To(w io.Writer, text string, inTmux bool) error {
	if w == nil || text == "" {
		return ErrEmptyPayload
	}
	seq := FormatOSC52(text, inTmux)
	_, err := io.WriteString(w, seq)
	return err
}

// WriteOSC52는 현재 TTY(stdout 또는 /dev/tty)에 OSC 52 클립보드 시퀀스를 전송합니다.
func WriteOSC52(text string) bool {
	if text == "" {
		return false
	}
	inTmux := os.Getenv("TMUX") != ""
	if term.IsTerminal(int(os.Stdout.Fd())) {
		if err := WriteOSC52To(os.Stdout, text, inTmux); err == nil {
			return true
		}
	}
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	defer func() {
		if closeErr := tty.Close(); closeErr != nil {
			return
		}
	}()
	return WriteOSC52To(tty, text, inTmux) == nil
}
