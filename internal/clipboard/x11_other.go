//go:build !linux

// =======================================
// @author : parkjunhong77@gmail.com
// @title : 비-Linux 환경용 X11 클립보드 오너 폴백 스텁
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import "errors"

// ErrX11Unavailable은 비-Linux 플랫폼에서 X11 오너가 비활성일 때 반환됩니다.
var ErrX11Unavailable = errors.New("현재 플랫폼에서는 내장 X11 백엔드가 지원되지 않습니다")

// X11Owner는 비-Linux 환경(macOS 등)에서 무동작 스텁으로 제공됩니다.
type X11Owner struct{}

// NewX11Owner는 비-Linux 환경용 스텁 X11Owner를 반환합니다.
func NewX11Owner() *X11Owner {
	return &X11Owner{}
}

// SetText는 항상 ErrX11Unavailable을 반환하여 OS 기본 CLI(pbcopy 등) 경로를 사용하게 합니다.
func (*X11Owner) SetText(string) error {
	return ErrX11Unavailable
}

// Close는 아무 작업도 수행하지 않습니다.
func (*X11Owner) Close() {}
