// =======================================
// @author : parkjunhong77@gmail.com
// @title : 클립보드 복사 채널 오케스트레이터(CLI -> X11 -> SSH 브릿지 -> OSC 52)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import (
	"context"
	"os"
	"strings"

	"github.com/parkjunhong/dockmon/src/internal/config"
)

// CopyOptions는 클립보드 복사 채널 선택 및 테스트 주입을 제어하는 옵션입니다.
type CopyOptions struct {
	BridgePort       int
	BridgeSocketPath string
	AllowLocalCLI    bool
	AllowLocalX11    bool
	AllowBridge      bool
	AllowOSC52       bool
	LocalWriter      *LocalWriter
	OSC52Writer      func(text string) bool
}

// CopyResult는 클립보드 복사 시도 결과(성공 여부, 사용된 채널, 오류)입니다.
type CopyResult struct {
	OK      bool
	Channel string // "pbcopy" | "wl-copy" | "xclip" | "xsel" | "clip.exe" | "x11-xgb" | "ssh-bridge" | "OSC52"
	Err     error
}

// IsRemoteSSHSession은 현재 환경이 원격 SSH 세션인지 반환합니다.
func IsRemoteSSHSession() bool {
	return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != ""
}

// ShouldOpenCopyView는 osc52_copy_popup 정책("auto"|"off"|"on")과 DA2 판별 결과에 따라
// OSC 52 전송 후 CopyBufferView 폴백 팝업을 열어야 하는지 반환합니다.
func ShouldOpenCopyView(policy string, da2Supported *bool) bool {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case config.OSC52PopupOff:
		return false
	case config.OSC52PopupOn:
		return true
	default: // "auto"
		return da2Supported == nil || !*da2Supported
	}
}

// Copy는 로컬 OS CLI -> 내장 X11(xgb) -> Write-Only SSH 브릿지 -> OSC 52 순으로 복사를 시도합니다.
func Copy(ctx context.Context, text string, opts CopyOptions) CopyResult {
	if text == "" {
		return CopyResult{OK: false, Err: ErrEmptyPayload}
	}

	if opts.AllowLocalCLI {
		lw := opts.LocalWriter
		if lw == nil {
			lw = NewLocalWriter(opts.AllowLocalX11, false)
			defer lw.Close()
		}
		if ch, err := lw.Write(ctx, text); err == nil {
			return CopyResult{OK: true, Channel: ch}
		}
	}

	if opts.AllowBridge && (opts.BridgePort > 0 || strings.TrimSpace(opts.BridgeSocketPath) != "") {
		if err := SendToBridge(ctx, text, opts.BridgeSocketPath, opts.BridgePort); err == nil {
			return CopyResult{OK: true, Channel: "ssh-bridge"}
		}
	}

	if opts.AllowOSC52 {
		writer := opts.OSC52Writer
		if writer == nil {
			writer = WriteOSC52
		}
		if writer(text) {
			return CopyResult{OK: true, Channel: "OSC52"}
		}
	}

	return CopyResult{OK: false, Err: ErrNoLocalClipboard}
}
