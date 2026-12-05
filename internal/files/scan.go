// scan.go 实现可中断的目录扫描、条目计数与文件 SHA-256 计算（FD-02, FD-04, U-05）。
//
// M9 起所有遍历/读取都走 vfs.FS（本地 OSFS 与 SAF SAFFS 共用同一实现）；
// 包级导出函数保留 OSFS 版本供既有调用/测试使用。
package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

const (
	// scanReportInterval 是扫描/哈希进度的最小回调间隔（FD-02：每 100ms 刷新）。
	scanReportInterval = 100 * time.Millisecond
	// hashChunkSize 是 SHA-256 每次读取的块大小。
	hashChunkSize = 64 * 1024
)

// ScanProgress 是一次目录扫描的进度快照。
type ScanProgress struct {
	// Count 是已扫描条目数（不含根目录本身）。
	Count int64
	// Bytes 是累计文件大小。
	Bytes int64
	// Skipped 是因权限不足被跳过的条目数。
	Skipped int64
}

// ScanDir 是本地 OSFS 上的目录扫描（保留给既有测试/调用方）。
func ScanDir(ctx context.Context, root string, report func(ScanProgress)) (ScanProgress, error) {
	return scanDirFS(ctx, osFSDefault(), root, report)
}

// scanDirFS 统计 root 下的条目数与累计大小（FD-01/FD-02）。
//
// 跳过权限错误并计入 Skipped，不中断整个扫描。
// report 为 nil 时不做回调；回调至少间隔 scanReportInterval。
func scanDirFS(ctx context.Context, fsys vfs.FS, root string, report func(ScanProgress)) (ScanProgress, error) {
	if err := ctx.Err(); err != nil {
		return ScanProgress{}, err
	}
	if fsys == nil {
		return ScanProgress{}, errSAFUnavailable
	}
	// 先显式 stat 根目录：目录不存在/不可读时不能静默显示 0 项（A-11）。
	rootEntry, statErr := fsys.Stat(ctx, root)
	if statErr != nil {
		return ScanProgress{}, statErr
	}
	var progress ScanProgress
	// 先回调一次空进度：既让界面立刻显示进度条，也让测试能在扫描开始前中断。
	if report != nil {
		report(progress)
	}
	if !rootEntry.Dir {
		return progress, nil
	}
	last := time.Now()
	throttle := func() {
		if report == nil {
			return
		}
		if time.Since(last) < scanReportInterval {
			return
		}
		last = time.Now()
		report(progress)
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := fsys.List(ctx, dir)
		if err != nil {
			return err
		}
		for _, item := range entries {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			path := joinFSPath(dir, item.Name)
			progress.Count++
			if !item.Dir && item.Size > 0 {
				progress.Bytes += item.Size
			}
			throttle()
			if item.Dir {
				if walkErr := walk(path); walkErr != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					if errors.Is(walkErr, fs.SkipDir) {
						continue
					}
					// 子目录不可读：跳过该子树，继续扫描（FD-02）。
					progress.Skipped++
					continue
				}
			}
		}
		return nil
	}
	walkErr := walk(root)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return progress, ctxErr
	}
	if walkErr != nil && !errors.Is(walkErr, fs.SkipDir) {
		return progress, walkErr
	}
	if report != nil {
		report(progress)
	}
	return progress, nil
}

// CountEntries 是本地 OSFS 上的条目计数（保留给既有调用方）。
func CountEntries(ctx context.Context, path string) (count int64, err error) {
	return CountEntriesWithProgress(ctx, path, nil)
}

// CountEntriesWithProgress 是本地 OSFS 上的条目计数（保留给既有调用方）。
func CountEntriesWithProgress(ctx context.Context, path string, report func(count int64)) (count int64, err error) {
	return countEntriesFS(ctx, osFSDefault(), path, report)
}

// countEntriesFS 统计 path 下的条目数，目录本身不计入。
//
// 文件返回 1；目录返回其全部后代的条目数。权限不足的条目被跳过。
func countEntriesFS(ctx context.Context, fsys vfs.FS, path string, report func(count int64)) (count int64, err error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if fsys == nil {
		return 0, errSAFUnavailable
	}
	info, statErr := fsys.Stat(ctx, path)
	if statErr != nil {
		return 0, statErr
	}
	if !info.Dir {
		if report != nil {
			report(1)
		}
		return 1, nil
	}
	last := time.Now()
	throttle := func() {
		if report == nil || time.Since(last) < scanReportInterval {
			return
		}
		last = time.Now()
		report(count)
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := fsys.List(ctx, dir)
		if err != nil {
			return err
		}
		for _, item := range entries {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			count++
			throttle()
			if item.Dir {
				if walkErr := walk(joinFSPath(dir, item.Name)); walkErr != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					continue
				}
			}
		}
		return nil
	}
	walkErr := walk(path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return count, ctxErr
	}
	if walkErr != nil && !errors.Is(walkErr, fs.SkipDir) {
		return count, walkErr
	}
	if report != nil {
		report(count)
	}
	return count, nil
}

// HashFileSHA256 是本地 OSFS 上的 SHA-256（保留给既有调用方）。
func HashFileSHA256(ctx context.Context, path string, report func(read, total int64)) (string, error) {
	return hashFileSHA256FS(ctx, osFSDefault(), path, report)
}

// countEntriesWithReportFS 在给定文件系统上计数，供删除流程使用。
func countEntriesWithReportFS(ctx context.Context, fsys vfs.FS, path string, report func(count int64)) (int64, error) {
	return countEntriesFS(ctx, fsys, path, report)
}

// hashFileSHA256FS 计算文件的 SHA-256，返回小写十六进制串（FD-04）。
//
// report 回调已读字节与总字节，至少间隔 scanReportInterval；ctx 取消时返回
// context.Canceled。SAF 由 OpenRead 负责 $TMPDIR 中转（V-10）。
func hashFileSHA256FS(ctx context.Context, fsys vfs.FS, path string, report func(read, total int64)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if fsys == nil {
		return "", errSAFUnavailable
	}
	info, err := fsys.Stat(ctx, path)
	if err != nil {
		return "", err
	}
	if info.Dir {
		return "", errUnsupported
	}
	reader, err := fsys.OpenRead(ctx, path)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	total := info.Size
	hasher := sha256.New()
	buf := make([]byte, hashChunkSize)
	read := int64(0)
	last := time.Now()
	if report != nil {
		report(0, total)
	}
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		n, readErr := reader.Read(buf)
		if n > 0 {
			if _, writeErr := hasher.Write(buf[:n]); writeErr != nil {
				return "", writeErr
			}
			read += int64(n)
			if report != nil && time.Since(last) >= scanReportInterval {
				last = time.Now()
				report(read, total)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if report != nil {
		report(read, total)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
