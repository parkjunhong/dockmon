//go:build !unix

package config

import (
	"os"
	"path/filepath"
)

func fileInode(_ os.FileInfo) uint64 {
	return 0
}

func withFileLock(targetPath string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		return err
	}
	return fn()
}
