//go:build !unix

// proc_other.go 为不支持 Unix 进程组的平台提供配置降级：仅设置 WaitDelay。
package archive

import (
	"os/exec"
	"time"
)

// commandWaitDelay 是进程退出后等待 I/O 管道关闭的最长时间（Go 1.20+）。
const commandWaitDelay = 3 * time.Second

// configureProcess 在非 Unix 平台不设置进程组，只启用 WaitDelay。
func configureProcess(cmd *exec.Cmd) {
	cmd.WaitDelay = commandWaitDelay
}

// usesProcessGroup 报告 cmd 是否已配置独立进程组（非 Unix 平台恒为 false）。
func usesProcessGroup(cmd *exec.Cmd) bool {
	return false
}
