//go:build unix

package worktrees

import "golang.org/x/sys/unix"

// FreeBytes is the space left for this user on the disk holding path.
func FreeBytes(path string) (uint64, error) {
	var stats unix.Statfs_t
	if err := unix.Statfs(path, &stats); err != nil {
		return 0, err
	}
	return uint64(stats.Bavail) * uint64(stats.Bsize), nil
}
