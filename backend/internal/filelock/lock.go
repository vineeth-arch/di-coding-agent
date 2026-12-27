package filelock

import (
	"os"
	"time"
)

func Lock(path string) (func(), error) {
	return acquire(path, true)
}

func TryLock(path string) (func(), error) {
	return acquire(path, false)
}

// LockWithin polls for the lock until wait has passed.
func LockWithin(path string, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		release, err := TryLock(path)
		if err == nil || !time.Now().Before(deadline) {
			return release, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func acquire(path string, wait bool) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lock(file, wait); err != nil {
		file.Close()
		return nil, err
	}
	return func() {
		_ = unlock(file)
		_ = file.Close()
	}, nil
}
