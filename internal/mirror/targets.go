// targets.go 定义 8 个换源目标、镜像清单、路径展开与可用性判定
// （docs/SPEC.md MR-02 / MR-03，docs/ENV.md E-04）。
package mirror

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// goCommand 是 go 目标可用性检测与 `go env` 操作共用的命令名。
const goCommand = "go"

// Kind 决定目标配置文件的写入方式。
type Kind int

const (
	// KindAptSources 是 apt 的 sources.list / sources.list.d/*.list 格式（SPEC MR-09）。
	KindAptSources Kind = iota
	// KindKeyValue 是键值型配置（pip.conf / .npmrc / .gemrc / .yarnrc.yml / cargo config）。
	KindKeyValue
	// KindGoEnv 通过 `go env -w GOPROXY=` 写入，没有可直接编辑的配置文件（SPEC MR-02 表）。
	KindGoEnv
)

// Mirror 是一个可选镜像源。
type Mirror struct {
	Name    string // 展示名，如「清华 TUNA」
	BaseURL string // 仓库地址；apt 为 <站点根>/termux-main，go 为 GOPROXY 值
	Probe   string // TCP 测速地址 host:port（SPEC MR-04 / ENV E-05）
	// ref 是 cargo `[source.<ref>]` 的段名。
	ref string
}

// Target 是一个包管理器换源目标。
type Target struct {
	ID         string
	Display    string
	Cmd        string
	ConfigPath string
	Kind       Kind
	Mirrors    []Mirror
	// ConfigDir 是辅助路径：apt 的 sources.list.d；其他目标用于「目录存在则可用」
	// 的判定（SPEC MR-03）与整目录备份。
	ConfigDir string
}

// Availability 是目标的可用性判定结果（SPEC MR-03）。
type Availability int

const (
	// Available 表示命令存在且配置文件（或所在目录）存在。
	Available Availability = iota
	// NotInstalled 表示命令不存在。
	NotInstalled
	// NoConfigFile 表示命令存在但没有配置文件（及其所在目录）。
	NoConfigFile
	// NoPrefix 表示配置路径含未展开的 $PREFIX（PREFIX 未设置），无法定位配置。
	NoPrefix
)

// newMirror 构造镜像，并自动从 BaseURL 推导 TCP 测速地址。
func newMirror(name, baseURL string) Mirror {
	return Mirror{Name: name, BaseURL: baseURL, Probe: probeAddress(baseURL)}
}

// newCargoMirror 构造 cargo 镜像，额外记录 [source.<ref>] 段名。
func newCargoMirror(name, ref, baseURL string) Mirror {
	m := newMirror(name, baseURL)
	m.ref = ref
	return m
}

// probeAddress 从 BaseURL 推导 host:port；http 默认 80，其余默认 443。
func probeAddress(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// DefaultTargets 返回 8 个换源目标（SPEC MR-02），路径按 Options 展开。
func DefaultTargets(opts Options) []Target {
	o := opts.withDefaults()
	home := o.HomeDir
	return []Target{
		{
			ID:         "apt",
			Display:    "apt (pkg)",
			Cmd:        "apt",
			ConfigPath: expandPath("$PREFIX/etc/apt/sources.list", o),
			ConfigDir:  expandPath("$PREFIX/etc/apt/sources.list.d", o),
			Kind:       KindAptSources,
			// 来源：Termux 官方 Mirrors wiki
			// https://github.com/termux/termux-packages/wiki/Mirrors
			// （2026-12-05 抓取；下列 URL 逐个 curl 验证 <repo>/dists/stable/Release 为 200）。
			Mirrors: []Mirror{
				newMirror(mirrorNameTUNA, "https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main"),
				newMirror(mirrorNameUSTC, "https://mirrors.ustc.edu.cn/termux/termux-main"),
				newMirror(mirrorNameBFSU, "https://mirrors.bfsu.edu.cn/termux/apt/termux-main"),
				newMirror(mirrorNameNJU, "https://mirrors.nju.edu.cn/termux/apt/termux-main"),
				newMirror(mirrorNameAliyun, "https://mirrors.aliyun.com/termux/termux-main"),
			},
		},
		{
			ID:         "pip",
			Display:    "pip",
			Cmd:        "pip",
			ConfigPath: expandPath("~/.config/pip/pip.conf", o),
			ConfigDir:  expandPath("~/.config/pip", o),
			Kind:       KindKeyValue,
			// 来源：清华 TUNA / 中科大 USTC / 阿里云 / 腾讯云 / 华为云各自的 PyPI 镜像帮助页。
			Mirrors: []Mirror{
				newMirror(mirrorNameTUNA, "https://pypi.tuna.tsinghua.edu.cn/simple"),
				newMirror(mirrorNameAliyun, "https://mirrors.aliyun.com/pypi/simple/"),
				newMirror(mirrorNameUSTC, "https://pypi.mirrors.ustc.edu.cn/simple"),
				newMirror(mirrorNameTencent, "https://mirrors.cloud.tencent.com/pypi/simple"),
				newMirror(mirrorNameHuawei, "https://repo.huaweicloud.com/repository/pypi/simple"),
			},
		},
		{
			ID:         "npm",
			Display:    "npm",
			Cmd:        "npm",
			ConfigPath: expandPath("~/.npmrc", o),
			ConfigDir:  home,
			Kind:       KindKeyValue,
			// 来源：npmmirror 官网、腾讯云 / 华为云 npm 镜像帮助页。
			Mirrors: []Mirror{
				newMirror(mirrorNameNpmmirror, "https://registry.npmmirror.com"),
				newMirror(mirrorNameTencent, "https://mirrors.cloud.tencent.com/npm/"),
				newMirror(mirrorNameHuawei, "https://repo.huaweicloud.com/repository/npm/"),
			},
		},
		{
			ID:         "pnpm",
			Display:    "pnpm",
			Cmd:        "pnpm",
			ConfigPath: expandPath("~/.config/pnpm/rc", o),
			ConfigDir:  expandPath("~/.config/pnpm", o),
			Kind:       KindKeyValue,
			// pnpm 的 registry 与 npm 兼容，镜像来源同 npm。
			Mirrors: []Mirror{
				newMirror(mirrorNameNpmmirror, "https://registry.npmmirror.com"),
				newMirror(mirrorNameTencent, "https://mirrors.cloud.tencent.com/npm/"),
				newMirror(mirrorNameHuawei, "https://repo.huaweicloud.com/repository/npm/"),
			},
		},
		{
			ID:         "cargo",
			Display:    "cargo",
			Cmd:        "cargo",
			ConfigPath: expandPath("~/.cargo/config.toml", o),
			ConfigDir:  expandPath("~/.cargo", o),
			Kind:       KindKeyValue,
			// 来源：清华 TUNA / 中科大 USTC / 字节 rsproxy / 上海交大 SJTUG / 阿里云
			// 的 crates.io sparse index 帮助页。
			Mirrors: []Mirror{
				newCargoMirror(mirrorNameTUNA, "tuna", "https://mirrors.tuna.tsinghua.edu.cn/crates.io-index/"),
				newCargoMirror(mirrorNameUSTC, "ustc", "https://mirrors.ustc.edu.cn/crates.io-index/"),
				newCargoMirror(mirrorNameRsproxy, "rsproxy", "https://rsproxy.cn/index/"),
				newCargoMirror(mirrorNameSJTUG, "sjtug", "https://mirrors.sjtug.sjtu.edu.cn/crates.io-index/"),
				newCargoMirror(mirrorNameAliyun, "aliyun", "https://mirrors.aliyun.com/crates.io-index/"),
			},
		},
		{
			ID:         "go",
			Display:    "go",
			Cmd:        goCommand,
			ConfigPath: expandPath("~/.config/go/env", o),
			ConfigDir:  expandPath("~/.config/go", o),
			Kind:       KindGoEnv,
			// 来源：goproxy.cn / 阿里云 goproxy / 华为云 goproxy / goproxy.io 官方帮助页。
			// 写入时统一追加 `,direct` 兜底。
			Mirrors: []Mirror{
				newMirror(mirrorNameQiniu, "https://goproxy.cn"),
				newMirror(mirrorNameAliyun, "https://mirrors.aliyun.com/goproxy/"),
				newMirror(mirrorNameHuawei, "https://mirrors.huaweicloud.com/repository/goproxy/"),
				newMirror(mirrorNameGoproxyIO, "https://goproxy.io"),
			},
		},
		{
			ID:         "gem",
			Display:    "gem",
			Cmd:        "gem",
			ConfigPath: expandPath("~/.gemrc", o),
			ConfigDir:  home,
			Kind:       KindKeyValue,
			// 来源：清华 TUNA / 中科大 USTC / 阿里云 / 华为云 Rubygems 镜像帮助页。
			Mirrors: []Mirror{
				newMirror(mirrorNameTUNA, "https://mirrors.tuna.tsinghua.edu.cn/rubygems/"),
				newMirror(mirrorNameUSTC, "https://mirrors.ustc.edu.cn/rubygems/"),
				newMirror(mirrorNameAliyun, "https://mirrors.aliyun.com/rubygems/"),
				newMirror(mirrorNameHuawei, "https://repo.huaweicloud.com/repository/rubygems/"),
			},
		},
		{
			ID:         "yarn",
			Display:    "yarn",
			Cmd:        "yarn",
			ConfigPath: expandPath("~/.yarnrc.yml", o),
			ConfigDir:  home,
			Kind:       KindKeyValue,
			// yarn 的 npmRegistryServer 与 npm registry 兼容，镜像来源同 npm。
			Mirrors: []Mirror{
				newMirror(mirrorNameNpmmirror, "https://registry.npmmirror.com"),
				newMirror(mirrorNameTencent, "https://mirrors.cloud.tencent.com/npm/"),
				newMirror(mirrorNameHuawei, "https://repo.huaweicloud.com/repository/npm/"),
			},
		},
	}
}

// expandPath 展开配置路径里的 ~ 与 $PREFIX/${PREFIX}（SPEC MR-02 表）。
func expandPath(path string, opts Options) string {
	if path == "" {
		return ""
	}
	expanded := path
	if opts.Prefix != "" {
		expanded = strings.ReplaceAll(expanded, "${PREFIX}", opts.Prefix)
		expanded = strings.ReplaceAll(expanded, "$PREFIX", opts.Prefix)
	}
	if opts.HomeDir != "" {
		switch {
		case expanded == "~":
			expanded = opts.HomeDir
		case strings.HasPrefix(expanded, "~/"):
			expanded = filepath.Join(opts.HomeDir, expanded[2:])
		}
	}
	return expanded
}

// DetectAvailability 按 SPEC MR-03 判断目标是否可用：
// 先看命令是否存在，再看配置文件（或所在目录）是否存在，两种失败原因分开（A-11）。
func DetectAvailability(ctx context.Context, target Target, opts Options) Availability {
	_ = ctx // 当前判定只做本地 stat，无需阻塞；保留 ctx 以满足 C-02 的统一签名。
	o := opts.withDefaults()
	if target.Cmd != "" {
		if _, err := o.LookPath(target.Cmd); err != nil {
			return NotInstalled
		}
	}
	// 配置路径需要 $PREFIX 但环境变量未设置：给出明确原因，而不是误报「无配置文件」。
	if pathNeedsPrefix(target.ConfigPath) || pathNeedsPrefix(target.ConfigDir) {
		return NoPrefix
	}
	// go 的配置由 `go env -w` 自管理：env 文件可能在首次写入前不存在，
	// 若按文件判定会把刚装好的 go 误报为「无配置文件」，因此只要求命令存在。
	if target.Kind == KindGoEnv {
		return Available
	}
	if pathExists(target.ConfigPath) || (target.ConfigDir != "" && pathExists(target.ConfigDir)) {
		return Available
	}
	return NoConfigFile
}

// pathNeedsPrefix 判断路径里是否残留未展开的 $PREFIX 占位符。
func pathNeedsPrefix(path string) bool {
	return strings.Contains(path, "$PREFIX") || strings.Contains(path, "${PREFIX}")
}

// pathExists 判断路径是否存在（不区分文件/目录）。
func pathExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// configPaths 返回备份时需要使用的主路径与辅助路径。
func (t Target) configPaths() []string {
	switch t.Kind {
	case KindAptSources:
		return []string{t.ConfigPath, t.ConfigDir}
	case KindGoEnv:
		return nil
	default:
		return []string{t.ConfigPath}
	}
}

// configPrimaryPath 返回展示/确认框里使用的主要配置文件路径。
func (t Target) configPrimaryPath() string {
	return t.ConfigPath
}
