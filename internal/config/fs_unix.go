//go:build unix

package config

import (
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

// withFileLock은 전용 .lock 파일(0600)에 flock 배타 락을 획득한 상태에서 fn을 실행합니다.
func withFileLock(targetPath string, fn func() error) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	lockPath := targetPath + ".lock"
	lf, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		// 락 파일 생성이 불가한 환경에서도 저장 자체는 시도하도록 폴백합니다.
		return fn()
	}
	defer lf.Close()

	_ = os.Chmod(lockPath, 0o600)
	locked := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX) == nil
	if locked {
		defer func() {
			_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
		}()
	}

	return fn()
}
