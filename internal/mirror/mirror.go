// Package mirror 实现换源模块：目标清单、TCP 测速、备份与回滚、配置写入与最后同步时间
// （docs/SPEC.md 第 8 节 MR-01..MR-10，docs/KEYMAP.md K-MR）。
//
// 关键约束：
//   - 域名解析一律走注入的 *net.Resolver，禁止 net.DefaultResolver（AGENTS C-05 / ENV E-04）；
//   - 测速只用 TCP connect（ENV E-05，ICMP raw socket 不可用）；
//   - 写入前必须备份，备份全局保留 5 份（SPEC MR-05 / MR-06）；
//   - 写入后只提示「需执行 pkg update 生效」，不自动执行（SPEC MR-10）；
//   - 面向用户的文案全部集中在 strings.go（AGENTS C-04）。
package mirror

import (
	"net"
	"os"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"time"
)

// Options 是换源模块的可注入依赖，便于在测试中替换网络、主目录与命令探测。
type Options struct {
	// Resolver 由 app 用 NewResolver() 注入（ENV E-04）；nil 时用 8.8.8.8 兜底，
	// 绝不使用 net.DefaultResolver（AGENTS C-05）。
	Resolver *net.Resolver
	// HomeDir 默认 os.UserHomeDir()。
	HomeDir string
	// Prefix 默认 os.Getenv("PREFIX")，用于展开 $PREFIX。
	Prefix string
	// LookPath 默认 exec.LookPath。
	LookPath func(string) (string, error)
	// Now 默认 time.Now。
	Now func() time.Time
}

// withDefaults 返回补齐默认值后的 Options；所有对外函数都先经过它。
func (o Options) withDefaults() Options {
	if o.Resolver == nil {
		o.Resolver = fallbackResolver()
	}
	if o.HomeDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			o.HomeDir = home
		}
	}
	if o.Prefix == "" {
		o.Prefix = os.Getenv("PREFIX")
	}
	if o.LookPath == nil {
		o.LookPath = executil.LookPath
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}
