//go:build unix

// proc_unix.go 在 Unix 平台为外部工具解压设置独立进程组与 WaitDelay：
// ctx 取消时杀整个进程组（tar 会派生 gzip 子进程），并避免孙进程继承管道
// 导致 Wait 长时间挂起。
package archive

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// commandWaitDelay 是进程退出后等待 I/O 管道关闭的最长时间（Go 1.20+）。
const commandWaitDelay = 3 * time.Second

// configureProcess 让 cmd 在独立进程组运行，并设置取消时组杀与 WaitDelay。
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	cmd.WaitDelay = commandWaitDelay
}

// usesProcessGroup 报告 cmd 是否已配置独立进程组（供测试断言）。
func usesProcessGroup(cmd *exec.Cmd) bool {
	return cmd.SysProcAttr != nil && cmd.SysProcAttr.Setpgid
}
