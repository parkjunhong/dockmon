//go:build unix

// =======================================
// @author : parkjunhong77@gmail.com
// @title : Unix(Linux/macOS) 커널 poll 기반 비차단 DA2 TTY 응답 수신기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import (
	"bytes"
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// readDA2FromFD는 unix.Poll + unix.Read로 TTY FD에서 DA2 응답(\x1b[>...c)을
// 지정된 timeout 내에 블로킹 고루틴 누수 없이 완전히 소비하여 반환합니다.
func readDA2FromFD(fd int, timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	var buf bytes.Buffer
	tmp := make([]byte, 64)
	pollFds := []unix.PollFd{{
		Fd:     int32(fd),
		Events: unix.POLLIN,
	}}

	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		remMs := int(rem.Milliseconds())
		if remMs < 1 {
			remMs = 1
		}
		pollFds[0].Revents = 0
		n, err := unix.Poll(pollFds, remMs)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			break
		}
		if n <= 0 || (pollFds[0].Revents&unix.POLLIN) == 0 {
			break
		}
		nr, rerr := unix.Read(fd, tmp)
		if nr > 0 {
			buf.Write(tmp[:nr])
			if hasCompleteDA2Response(buf.Bytes()) {
				break
			}
		}
		if rerr != nil {
			if errors.Is(rerr, unix.EINTR) {
				continue
			}
			break
		}
	}

	return buf.String()
}

func hasCompleteDA2Response(b []byte) bool {
	idx := bytes.Index(b, []byte("\x1b[>"))
	if idx < 0 {
		return false
	}
	return bytes.IndexByte(b[idx+3:], 'c') >= 0
}
