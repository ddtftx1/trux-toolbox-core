//go:build linux

// owner_linux.go 从 Linux Stat_t 中取出数字 uid/gid 与创建时间（FM-13, FD-01）。
package files

import (
	"os"
	"syscall"
	"time"
)

// fileUIDGID 返回文件的数字 uid/gid。
func fileUIDGID(info os.FileInfo) (uint32, uint32) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return stat.Uid, stat.Gid
}

// fileCreateTime 返回文件创建时间。Linux/Android 没有可靠的 birth time，
// 这里取 stat 的 ctime 作为近似值；取不到返回零值。
func fileCreateTime(info os.FileInfo) time.Time {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}
	}
	return time.Unix(stat.Ctim.Sec, stat.Ctim.Nsec)
}
