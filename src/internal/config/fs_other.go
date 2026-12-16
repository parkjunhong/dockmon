//go:build !unix

// =======================================
// @author : parkjunhong77@gmail.com
// @title : 비-Unix 플랫폼용 파일 inode 및 락 폴백 유틸리티
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package config

import (
	"fmt"
	"os"
	"path/filepath"
)

func fileInode(_ os.FileInfo) uint64 {
	return 0
}

// WithFileLock은 비-Unix 환경에서 대상 디렉토리를 준비한 뒤 fn을 실행하는 폴백 락 래퍼입니다.
func WithFileLock(targetPath string, fn func() error) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("설정 디렉토리 생성 실패 (%s): %w", dir, err)
	}
	return fn()
}
