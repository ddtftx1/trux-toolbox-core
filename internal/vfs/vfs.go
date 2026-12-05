// Package vfs 提供文件系统抽象：本地 OSFS 与附加包 SAF 本地存储的哑转发 SAFFS
// （SPEC 第 17 章 V-01..V-11 / M9）。
//
// 设计边界：主包只提供「路径前缀识别 + 转发 + 渲染降级」的机制；SAF 的 URI 解析、
// 目录映射、授权状态全部属于附加包（V-04/V-04a），SAFFS 每个方法只做一次
// packrun 调用，不解析、不缓存、不落盘任何 SAF 状态。
package vfs

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

// Scheme 是文件系统的路径方案。
type Scheme string

const (
	// SchemeOS 是本地文件系统。
	SchemeOS Scheme = "os"
	// SchemeSAF 是附加包提供的 SAF 本地存储（虚拟路径 saf:/…）。
	SchemeSAF Scheme = "saf"
)

// SAFRoot 是 SAF 虚拟文件系统的根路径（V-01/V-03）。
const SAFRoot = "saf:/"

// Entry 是一个目录项（与 os.FileInfo 的常用字段对齐，便于 UI 统一渲染）。
type Entry struct {
	// Name 是条目名（不含目录部分）。
	Name string
	// Dir 表示是否为目录。
	Dir bool
	// Size 是字节数；SAF 根条目无意义时约定为 -1（V-03）。
	Size int64
	// Mode 是权限位；SAF 只提供 0644/0755 供可读写判断（V-09）。
	Mode os.FileMode
	// ModTime 是修改时间；SAF 取不到时为零值。
	ModTime time.Time
	// Link 是符号链接目标（仅 OSFS；SAF 恒为空）。
	Link string
}

// Capability 是文件系统支持的可选能力（V-09：能力差异由 UI 灰显，不隐藏功能）。
type Capability struct {
	// Preview 表示支持预览/读取。
	Preview bool
	// Rename 表示支持重命名。
	Rename bool
	// Chmod 表示支持修改权限。
	Chmod bool
	// Symlink 表示支持符号链接。
	Symlink bool
}

// FS 是文件管理器/校验/解压等模块共用的文件系统接口。
type FS interface {
	// Scheme 返回路径方案。
	Scheme() Scheme
	// List 列出目录条目。
	List(ctx context.Context, path string) ([]Entry, error)
	// Stat 返回单个路径信息。
	Stat(ctx context.Context, path string) (Entry, error)
	// ReadFile 读取整个文件。
	ReadFile(ctx context.Context, path string) ([]byte, error)
	// OpenRead 打开文件用于流式读取；调用方必须 Close。
	OpenRead(ctx context.Context, path string) (io.ReadCloser, error)
	// WriteFile 覆盖写入整个文件。
	WriteFile(ctx context.Context, path string, data []byte) error
	// Create 创建/覆盖文件并返回写入端；Close 时提交。
	Create(ctx context.Context, path string) (io.WriteCloser, error)
	// Mkdir 创建目录（含父目录）。
	Mkdir(ctx context.Context, path string) error
	// Remove 删除文件；recursive 为 true 时删除目录树。
	Remove(ctx context.Context, path string, recursive bool) error
	// Capabilities 返回可选能力。
	Capabilities() Capability
}

var (
	// ErrUnavailable 表示当前没有可用的 SAF 本地存储提供者（V-02）。
	ErrUnavailable = errors.New(errUnavailableText)
	// ErrNotSAF 表示传入的路径不是 saf:/ 虚拟路径。
	ErrNotSAF = errors.New(errNotSAFText)
)

// IsSAF 报告 path 是否是 SAF 虚拟路径（saf:/… 或根 saf:/）。
//
// 只做前缀识别，不解析 URI、不校验根是否存在（那是 SAFFS/附加包的职责）。
func IsSAF(path string) bool {
	lower := strings.ToLower(path)
	return lower == "saf:" || strings.HasPrefix(lower, "saf:/")
}

// isSAFRoot 报告 path 是否 SAF 根（"saf:/" 或等价的 "saf:"）。
func isSAFRoot(path string) bool {
	lower := strings.ToLower(path)
	return lower == "saf:" || lower == "saf:/"
}
