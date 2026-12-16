// =======================================
// @author : parkjunhong77@gmail.com
// @title : 로컬 OS CLI·순수 Go X11 클립보드 작성기 및 systemd GUI 환경 동적 동기화
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ErrNoLocalClipboard는 사용 가능한 로컬 CLI 또는 X11 클립보드 백엔드가 없을 때 반환됩니다.
var ErrNoLocalClipboard = errors.New("사용 가능한 로컬 OS 클립보드 도구 또는 X11 디스플레이가 없습니다")

// SystemdGUIEnvKeys는 systemd --user show-environment에서 동기화할 화이트리스트 GUI 환경변수 5종입니다.
var SystemdGUIEnvKeys = []string{
	"DISPLAY",
	"WAYLAND_DISPLAY",
	"XAUTHORITY",
	"XDG_SESSION_TYPE",
	"DBUS_SESSION_BUS_ADDRESS",
}

// ParseSystemdGUIEnv는 `systemctl --user show-environment` 출력에서 화이트리스트 5개 키만 추출합니다.
func ParseSystemdGUIEnv(raw string) map[string]string {
	allowed := make(map[string]bool, len(SystemdGUIEnvKeys))
	for _, k := range SystemdGUIEnvKeys {
		allowed[k] = true
	}
	res := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		k := line[:idx]
		v := line[idx+1:]
		if allowed[k] && v != "" {
			res[k] = v
		}
	}
	return res
}

// RefreshGUIEnvFromSystemd는 Linux 환경에서 `systemctl --user show-environment`로부터
// 최신 GUI 디스플레이 환경변수를 읽어 현재 프로세스 환경에 반영하고 갱신된 개수를 반환합니다.
func RefreshGUIEnvFromSystemd(ctx context.Context) int {
	if runtime.GOOS != "linux" {
		return 0
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return 0
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, "systemctl", "--user", "show-environment").Output()
	if err != nil {
		return 0
	}
	kv := ParseSystemdGUIEnv(string(out))
	updated := 0
	for k, v := range kv {
		if os.Getenv(k) != v {
			if setErr := os.Setenv(k, v); setErr == nil {
				updated++
			}
		}
	}
	return updated
}

// LocalWriter는 OS 클립보드 CLI 우선 + Linux 순수 Go X11(xgb) 상주 백엔드를 조율합니다.
type LocalWriter struct {
	x11               *X11Owner
	allowSystemdRetry bool
	allowX11          bool
}

// NewLocalWriter는 로컬 클립보드 작성기를 생성합니다.
// allowX11=true는 상주 브릿지 데몬처럼 X11 CLIPBOARD 소유권을 유지할 수 있는 환경에서 사용합니다.
func NewLocalWriter(allowX11, allowSystemdRetry bool) *LocalWriter {
	var owner *X11Owner
	if allowX11 {
		owner = NewX11Owner()
	}
	return &LocalWriter{
		x11:               owner,
		allowSystemdRetry: allowSystemdRetry,
		allowX11:          allowX11,
	}
}

// Write는 로컬 OS CLI -> 내장 X11(xgb) 순으로 클립보드에 UTF-8 텍스트를 기록합니다.
// allowSystemdRetry가 활성화되어 있고 1차 쓰기가 실패하면 systemd --user 환경을 갱신한 뒤 1회 재시도합니다.
func (w *LocalWriter) Write(ctx context.Context, text string) (channel string, err error) {
	if text == "" {
		return "", ErrEmptyPayload
	}
	ch, writeErr := w.writeOnce(ctx, text)
	if writeErr == nil {
		return ch, nil
	}
	if w.allowSystemdRetry {
		RefreshGUIEnvFromSystemd(ctx)
		if ch2, retryErr := w.writeOnce(ctx, text); retryErr == nil {
			return ch2, nil
		}
	}
	return "", writeErr
}

func (w *LocalWriter) writeOnce(ctx context.Context, text string) (string, error) {
	type cliCandidate struct {
		label string
		bin   string
		args  []string
	}
	var cands []cliCandidate

	if runtime.GOOS == "darwin" {
		if p, err := exec.LookPath("pbcopy"); err == nil && p != "" {
			cands = append(cands, cliCandidate{label: "pbcopy", bin: p})
		}
	} else {
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			if p, err := exec.LookPath("wl-copy"); err == nil && p != "" {
				cands = append(cands, cliCandidate{label: "wl-copy", bin: p})
			}
		}
		if os.Getenv("DISPLAY") != "" {
			if p, err := exec.LookPath("xclip"); err == nil && p != "" {
				cands = append(cands, cliCandidate{label: "xclip", bin: p, args: []string{"-selection", "clipboard"}})
			}
			if p, err := exec.LookPath("xsel"); err == nil && p != "" {
				cands = append(cands, cliCandidate{label: "xsel", bin: p, args: []string{"--clipboard", "--input"}})
			}
		}
		if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
			if p, err := exec.LookPath("clip.exe"); err == nil && p != "" {
				cands = append(cands, cliCandidate{label: "clip.exe", bin: p})
			}
		}
	}

	raw := []byte(text)
	for _, cand := range cands {
		runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		cmd := exec.CommandContext(runCtx, cand.bin, cand.args...)
		cmd.Stdin = bytes.NewReader(raw)
		err := cmd.Run()
		cancel()
		if err == nil {
			return cand.label, nil
		}
	}

	if w.allowX11 && w.x11 != nil {
		if err := w.x11.SetText(text); err == nil {
			return "x11-xgb", nil
		}
	}

	return "", ErrNoLocalClipboard
}

// Close는 상주 X11 클립보드 오너 리소스를 안전하게 해제합니다.
func (w *LocalWriter) Close() {
	if w != nil && w.x11 != nil {
		w.x11.Close()
	}
}
