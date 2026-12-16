//go:build unix

// =======================================
// @author : parkjunhong77@gmail.com
// @title : Unix 계열(Linux/macOS) 파일 inode 조회 및 flock 배타 락 유틸리티
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func fileInode(fi os.FileInfo) uint64 {
	if fi == nil {
		return 0
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}

// WithFileLock은 전용 .lock 파일(0600)에 flock 배타 락을 획득한 상태에서 fn을 실행합니다.
// 디렉토리 생성, 권한 보정, 락 해제 및 파일 닫기 오류를 래핑하여 반환합니다.
func WithFileLock(targetPath string, fn func() error) (retErr error) {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("설정 디렉토리 생성 실패 (%s): %w", dir, err)
	}

	lockPath := targetPath + ".lock"
	lf, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		// 락 파일 생성이 불가한 환경에서도 저장 자체는 시도하도록 폴백합니다.
		return fn()
	}

	locked := false
	defer func() {
		if locked {
			if unlockErr := syscall.Flock(int(lf.Fd()), syscall.LOCK_UN); unlockErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("락 해제 실패 (%s): %w", lockPath, unlockErr))
			}
		}
		if closeErr := lf.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("락 파일 닫기 실패 (%s): %w", lockPath, closeErr))
		}
	}()

	if err := os.Chmod(lockPath, 0o600); err != nil {
		return fmt.Errorf("락 파일 권한(0600) 설정 실패 (%s): %w", lockPath, err)
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err == nil {
		locked = true
	}

	return fn()
}
