//go:build !linux

// owner_other.go 是非 Linux 平台的兜底实现：不提供 uid/gid 与创建时间。
package files

import (
	"os"
	"time"
)

// fileUIDGID 在非 Linux 平台返回 0:0。
func fileUIDGID(os.FileInfo) (uint32, uint32) {
	return 0, 0
}

// fileCreateTime 在非 Linux 平台返回零值。
func fileCreateTime(os.FileInfo) time.Time {
	return time.Time{}
}
