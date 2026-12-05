// scan.go 实现可中断的目录扫描、条目计数与文件 SHA-256 计算（FD-02, FD-04, U-05）。
//
// 三个函数都接受 context.Context：调用方取消后应尽快返回 context.Canceled，
// 并在界面上说明「已中断」（A-11）。
package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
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

// ScanDir 统计 root 下的条目数与累计大小（FD-01/FD-02）。
//
// 跳过权限错误并计入 Skipped，不中断整个扫描。
// report 为 nil 时不做回调；回调至少间隔 scanReportInterval。
func ScanDir(ctx context.Context, root string, report func(ScanProgress)) (ScanProgress, error) {
	if err := ctx.Err(); err != nil {
		return ScanProgress{}, err
	}
	// 先显式检查根目录：filepath.WalkDir 在根 Lstat 失败时会把回调返回值当
	// 最终错误，若不在这里拦截，「目录已消失/不可读」会被静默当成扫描成功
	// 并显示 0 项（A-11）。
	if _, statErr := os.Lstat(root); statErr != nil {
		return ScanProgress{}, statErr
	}
	var progress ScanProgress
	// 先回调一次空进度：既让界面立刻显示进度条，也让测试能在扫描开始前中断。
	if report != nil {
		report(progress)
	}
	last := time.Now()
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			progress.Skipped++
			// 无法读取的目录直接跳过，继续扫描其余部分（FD-02）。
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if path == root {
			return nil
		}
		progress.Count++
		if !entry.IsDir() {
			if info, infoErr := entry.Info(); infoErr == nil {
				progress.Bytes += info.Size()
			} else {
				progress.Skipped++
			}
		}
		if report != nil && time.Since(last) >= scanReportInterval {
			last = time.Now()
			report(progress)
		}
		return nil
	})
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

// CountEntries 统计 path 下的条目数，目录本身不计入。
//
// 文件返回 1；目录返回其全部后代的条目数。权限不足的条目计入 skip。
func CountEntries(ctx context.Context, path string) (count int64, err error) {
	return CountEntriesWithProgress(ctx, path, nil)
}

// CountEntriesWithProgress 与 CountEntries 相同，但按 100ms 节流回调已统计条目数。
func CountEntriesWithProgress(ctx context.Context, path string, report func(count int64)) (count int64, err error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	info, statErr := os.Lstat(path)
	if statErr != nil {
		return 0, statErr
	}
	if !info.IsDir() {
		if report != nil {
			report(1)
		}
		return 1, nil
	}
	last := time.Now()
	walkErr := filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if current != path {
			count++
			if report != nil && time.Since(last) >= scanReportInterval {
				last = time.Now()
				report(count)
			}
		}
		return nil
	})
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

// HashFileSHA256 计算文件的 SHA-256，返回小写十六进制串。
//
// report 回调已读字节与总字节，至少间隔 scanReportInterval；ctx 取消时返回
// context.Canceled（FD-04）。
func HashFileSHA256(ctx context.Context, path string, report func(read, total int64)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errUnsupported
	}
	total := info.Size()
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
		n, readErr := file.Read(buf)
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
