// =======================================
// @author : parkjunhong77@gmail.com
// @title : DA2(ESC[>c) 터미널 OSC 52 지원 자동 판별기(VTE 61/65 < 7800 대응)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import (
	"bytes"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

var da2ResponseRe = regexp.MustCompile(`\x1b\[>(\d+);(\d+);(\d+)c`)

// DefaultDA2Timeout은 TUI 진입 직전 1회 DA2 질의 최대 대기 시간입니다.
const DefaultDA2Timeout = 120 * time.Millisecond

// ParseDA2OSC52Support는 표준 Secondary Device Attributes(DA2, ESC[>c) 응답을 해석하여
// 호스트 터미널의 OSC 52 지원 여부를 반환합니다.
//   - VTE 계열(term_type 61 또는 65): version >= 7800 -> true, version < 7800 -> false
//   - 기타 표준 에뮬레이터(Konsole, Tabby/xterm.js, Kitty, WezTerm, iTerm2, tmux 등): true
//   - 미응답 또는 파싱 불가: nil (안전 폴백)
func ParseDA2OSC52Support(raw string) *bool {
	if raw == "" {
		return nil
	}
	m := da2ResponseRe.FindStringSubmatch(raw)
	if len(m) != 4 {
		return nil
	}
	termType, err1 := strconv.Atoi(m[1])
	verNum, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return nil
	}
	if termType == 61 || termType == 65 {
		supported := verNum >= 7800
		return &supported
	}
	supported := true
	return &supported
}

// DetectOSC52FromEnv는 DA2 질의가 불가능하거나 무응답일 때 보조 환경변수로 OSC 52 지원 여부를 추정합니다.
func DetectOSC52FromEnv(lookup func(string) string) *bool {
	if lookup == nil {
		lookup = os.Getenv
	}
	vteVer := strings.TrimSpace(lookup("VTE_VERSION"))
	if vteVer != "" {
		if v, err := strconv.Atoi(vteVer); err == nil {
			supported := v >= 7800
			return &supported
		}
	}
	knownKeys := []string{
		"KONSOLE_VERSION",
		"TABBY_CONFIG_DIRECTORY",
		"KITTY_WINDOW_ID",
		"WEZTERM_EXECUTABLE",
		"WT_SESSION",
		"ITERM_SESSION_ID",
		"ALACRITTY_SOCKET",
	}
	for _, k := range knownKeys {
		if strings.TrimSpace(lookup(k)) != "" {
			supported := true
			return &supported
		}
	}
	return nil
}

// DetectTerminalOSC52Support는 TUI 초기화 직전 stdin/stdout TTY에 1회 ESC[>c(DA2)를 질의하여
// OSC 52 지원 여부를 자동 판별하고 터미널 속성을 즉시 원복합니다.
func DetectTerminalOSC52Support(timeout time.Duration) *bool {
	inFD := int(os.Stdin.Fd())
	outFD := int(os.Stdout.Fd())
	if !term.IsTerminal(inFD) || !term.IsTerminal(outFD) {
		return DetectOSC52FromEnv(os.Getenv)
	}
	if timeout < 30*time.Millisecond {
		timeout = 30 * time.Millisecond
	}

	oldState, err := term.MakeRaw(inFD)
	if err != nil {
		return DetectOSC52FromEnv(os.Getenv)
	}
	defer func() {
		if restoreErr := term.Restore(inFD, oldState); restoreErr != nil {
			return
		}
	}()

	if _, writeErr := os.Stdout.Write([]byte("\x1b[>c")); writeErr != nil {
		return DetectOSC52FromEnv(os.Getenv)
	}

	raw := readDA2WithTimeout(os.Stdin, timeout)
	if parsed := ParseDA2OSC52Support(raw); parsed != nil {
		return parsed
	}
	return DetectOSC52FromEnv(os.Getenv)
}

func readDA2WithTimeout(f *os.File, timeout time.Duration) string {
	// SetReadDeadline이 지원되는 폴러 FD(일반 TTY/파이프)에서는 데드라인으로 안전히 차단 읽기
	deadline := time.Now().Add(timeout)
	if err := f.SetReadDeadline(deadline); err == nil {
		defer func() {
			if clrErr := f.SetReadDeadline(time.Time{}); clrErr != nil {
				return
			}
		}()
		var buf bytes.Buffer
		tmp := make([]byte, 64)
		for time.Now().Before(deadline) {
			n, rerr := f.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if bytes.Contains(buf.Bytes(), []byte("\x1b[>")) && bytes.ContainsRune(tmp[:n], 'c') {
					break
				}
			}
			if rerr != nil {
				break
			}
		}
		return buf.String()
	}

	// 폴러 미지원 FD(드문 구형 환경)에서는 보조 환경변수 판별로 안전 폴백
	return ""
}
