// osfs.go 实现本地文件系统 OSFS：直接包装 os.*，行为与改造前的文件管理器一致。
package vfs

import (
	"context"
	"io"
	"os"
	"path/filepath"
)

// OSFS 是本地文件系统实现（无状态）。
type OSFS struct{}

// 编译期断言。
var _ FS = OSFS{}

// NewOSFS 返回本地文件系统。
func NewOSFS() FS { return OSFS{} }

// Scheme 返回 SchemeOS。
func (OSFS) Scheme() Scheme { return SchemeOS }

// Capabilities 返回本地文件系统的全部能力（Capabilities 全 true）。
func (OSFS) Capabilities() Capability {
	return Capability{Preview: true, Rename: true, Chmod: true, Symlink: true}
}

// List 列出目录条目（按名称排序，与 os.ReadDir 一致）；符号链接不跟随，Link 填目标。
func (OSFS) List(ctx context.Context, path string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dirEntries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(dirEntries))
	for _, dirEntry := range dirEntries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, infoErr := dirEntry.Info()
		if infoErr != nil {
			if os.IsNotExist(infoErr) {
				continue // 读取目录过程中条目被删除：跳过，保持列表可用。
			}
			return nil, infoErr
		}
		entry := Entry{
			Name:    dirEntry.Name(),
			Dir:     info.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode(),
			ModTime: info.ModTime(),
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if target, linkErr := os.Readlink(filepath.Join(path, dirEntry.Name())); linkErr == nil {
				entry.Link = target
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Stat 返回单个路径信息（不跟随符号链接，Link 填目标）。
func (OSFS) Stat(ctx context.Context, path string) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{
		Name:    filepath.Base(path),
		Dir:     info.IsDir(),
		Size:    info.Size(),
		Mode:    info.Mode(),
		ModTime: info.ModTime(),
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if target, linkErr := os.Readlink(path); linkErr == nil {
			entry.Link = target
		}
	}
	return entry, nil
}

// ReadFile 读取整个文件。
func (OSFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// OpenRead 打开文件用于流式读取。
func (OSFS) OpenRead(ctx context.Context, path string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.Open(path)
}

// WriteFile 覆盖写入整个文件（新建时权限 0644）。
func (OSFS) WriteFile(ctx context.Context, path string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Create 创建/覆盖文件并返回写入端。
func (OSFS) Create(ctx context.Context, path string) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.Create(path)
}

// Mkdir 创建目录（含父目录，权限 0755，受 umask 影响）。
func (OSFS) Mkdir(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.MkdirAll(path, 0o755)
}

// Remove 删除文件；recursive 为 true 时删除目录树。
func (OSFS) Remove(ctx context.Context, path string, recursive bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if recursive {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}
