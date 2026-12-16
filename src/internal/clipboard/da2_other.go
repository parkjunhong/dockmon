//go:build !unix

// =======================================
// @author : parkjunhong77@gmail.com
// @title : 비-Unix 환경용 DA2 TTY 응답 수신 폴백 스텁
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import "time"

func readDA2FromFD(int, time.Duration) string {
	return ""
}
