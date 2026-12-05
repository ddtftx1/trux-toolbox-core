// goenv.go 封装 go 目标的 `go env` 读写（docs/SPEC.md MR-02 表、MR-10）。
package mirror

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// goEnvTimeout 是执行 `go env` 的超时，避免命令挂死（AGENTS C-03）。
const goEnvTimeout = 5 * time.Second

// goBinary 通过注入的 LookPath 定位 go 命令。
func goBinary(opts Options) (string, error) {
	o := opts.withDefaults()
	bin, err := o.LookPath(goCommand)
	if err != nil {
		return "", fmt.Errorf(errMsgGoLookupFormat, err)
	}
	return bin, nil
}

// readGoProxy 读取当前 `go env GOPROXY` 值，供备份与回滚使用。
func readGoProxy(ctx context.Context, opts Options) (string, error) {
	bin, err := goBinary(opts)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, goEnvTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "env", "GOPROXY").Output()
	if err != nil {
		return "", fmt.Errorf(errMsgGoEnvReadFormat, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// writeGoProxy 用 `go env -w GOPROXY=<value>` 写入；value 为空时用 `go env -u` 取消设置。
func writeGoProxy(ctx context.Context, opts Options, value string) error {
	bin, err := goBinary(opts)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, goEnvTimeout)
	defer cancel()
	var cmd *exec.Cmd
	if strings.TrimSpace(value) == "" {
		cmd = exec.CommandContext(ctx, bin, "env", "-u", "GOPROXY")
	} else {
		cmd = exec.CommandContext(ctx, bin, "env", "-w", "GOPROXY="+value)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf(errMsgGoEnvWriteFormat, err, strings.TrimSpace(string(out)))
	}
	return nil
}
