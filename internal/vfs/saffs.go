// saffs.go 实现 SAF 本地存储的哑转发（V-04）：每个方法 = 一次 packrun 调用，
// 输入 saf:/… 路径原样传给附加包，不解析 URI、不缓存、不写任何 SAF 状态。
package vfs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/packrun"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

const (
	// opRoots/opList/... 是 PK-24 的 argv --op 取值（与 SPEC V-06 一致）。
	opSAFRoots = "saf-roots"
	opSAFList  = "saf-list"
	opSAFRead  = "saf-read"
	opSAFWrite = "saf-write"
	opSAFMkdir = "saf-mkdir"
	opSAFRm    = "saf-rm"

	// safTempPattern 是中转临时文件名模式（V-10：$TMPDIR/trux-saf-*）。
	safTempPattern = "trux-saf-*"
	// invokeSource 是传给附加包的调用来源。
	invokeSource = "vfs"
	// invokeAction 是 SAF 能力的动作名（PK-23 / PK-24）。
	invokeAction = "storage"
)

// runner 是 packrun.Run 的可注入签名（测试用）。
type runner func(ctx context.Context, p packs.Package, argv []string, ictx packrun.InvokeContext) (packrun.Result, error)

// SAFFS 是 SAF 本地存储的虚拟文件系统（哑转发器）。
type SAFFS struct {
	pkg packs.Package
	// run 为 nil 时使用 packrun.Run；测试可注入以隔离真实插件进程。
	run runner
}

// 编译期断言。
var _ FS = (*SAFFS)(nil)

// NewSAFFS 用声明了 storage 能力的附加包构造 SAF 文件系统（V-02）。
//
// 未提供包时所有方法返回 ErrUnavailable（「本地存储不可用」）。
func NewSAFFS(pkg packs.Package) FS { return &SAFFS{pkg: pkg} }

// Scheme 返回 SchemeSAF。
func (s *SAFFS) Scheme() Scheme { return SchemeSAF }

// Capabilities 返回全 false：SAF 不支持预览/重命名/改权限/符号链接（V-09）。
func (s *SAFFS) Capabilities() Capability { return Capability{} }

// available 检查是否有可用的 storage 能力包。
func (s *SAFFS) available() error {
	if s == nil || s.pkg.Name == "" || s.pkg.Unavailable || s.pkg.EntryPath() == "" {
		return ErrUnavailable
	}
	return nil
}

// invoke 执行一次哑转发；包返回 ok:false 时转成一行错误（V-08）。
func (s *SAFFS) invoke(ctx context.Context, argv ...string) (packrun.Result, error) {
	if err := s.available(); err != nil {
		return packrun.Result{}, err
	}
	run := s.run
	if run == nil {
		run = packrun.Run
	}
	result, err := run(ctx, s.pkg, argv, packrun.InvokeContext{
		Source: invokeSource,
		Action: invokeAction,
	})
	if err != nil {
		return result, err
	}
	if !result.OK {
		message := result.Error
		if message == "" {
			message = errPluginFailedText
		}
		return result, fmt.Errorf(errPluginFailedFormat, message)
	}
	return result, nil
}

// safRootData/safEntriesData 是 PK-24 的 data 结构。
type safRootData struct {
	Roots []struct {
		Label string `json:"label"`
	} `json:"roots"`
}

type safEntryData struct {
	Entries []struct {
		Name  string `json:"name"`
		Dir   bool   `json:"dir"`
		Size  int64  `json:"size"`
		Mtime int64  `json:"mtime"`
	} `json:"entries"`
}

// List 列出 SAF 目录：根路径调用 saf-roots，其它路径调用 saf-list --path。
func (s *SAFFS) List(ctx context.Context, safPath string) ([]Entry, error) {
	if !IsSAF(safPath) {
		return nil, ErrNotSAF
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	if isSAFRoot(safPath) {
		result, err := s.invoke(ctx, "--op", opSAFRoots)
		if err != nil {
			return nil, err
		}
		return parseSAFRoots(result.RawData)
	}
	result, err := s.invoke(ctx, "--op", opSAFList, "--path", safPath)
	if err != nil {
		return nil, err
	}
	return parseSAFEntries(result.RawData)
}

// parseSAFRoots 把 data.roots 转成根条目（Dir=true、Size=-1，V-03）。
func parseSAFRoots(raw json.RawMessage) ([]Entry, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var data safRootData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf(errDataFormat, err)
	}
	entries := make([]Entry, 0, len(data.Roots))
	for _, root := range data.Roots {
		if root.Label == "" {
			continue
		}
		entries = append(entries, Entry{
			Name: root.Label,
			Dir:  true,
			Size: -1,
			Mode: 0o755,
		})
	}
	return entries, nil
}

// parseSAFEntries 把 data.entries 转成目录项（Mode 只有 0644/0755，mtime 为秒）。
func parseSAFEntries(raw json.RawMessage) ([]Entry, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var data safEntryData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf(errDataFormat, err)
	}
	entries := make([]Entry, 0, len(data.Entries))
	for _, item := range data.Entries {
		if item.Name == "" {
			continue
		}
		mode := os.FileMode(0o644)
		if item.Dir {
			mode = 0o755
		}
		var modTime time.Time
		if item.Mtime > 0 {
			modTime = time.Unix(item.Mtime, 0)
		}
		entries = append(entries, Entry{
			Name:    item.Name,
			Dir:     item.Dir,
			Size:    item.Size,
			Mode:    mode,
			ModTime: modTime,
		})
	}
	return entries, nil
}

// Stat 返回单个 SAF 路径信息：根为合成条目，其它通过列父目录匹配名字。
func (s *SAFFS) Stat(ctx context.Context, safPath string) (Entry, error) {
	if !IsSAF(safPath) {
		return Entry{}, ErrNotSAF
	}
	if err := s.available(); err != nil {
		return Entry{}, err
	}
	if isSAFRoot(safPath) {
		return Entry{Name: safPath, Dir: true, Size: -1, Mode: 0o755}, nil
	}
	parent := pathpkg.Dir(safPath)
	name := pathpkg.Base(safPath)
	entries, err := s.List(ctx, parent)
	if err != nil {
		return Entry{}, err
	}
	for _, entry := range entries {
		if entry.Name == name {
			return entry, nil
		}
	}
	return Entry{}, fmt.Errorf(errNotFoundFormat, safPath)
}

// ReadFile 通过 saf-read 把文件拷到 $TMPDIR 中转后读取，读完删除（V-10）。
func (s *SAFFS) ReadFile(ctx context.Context, safPath string) ([]byte, error) {
	if !IsSAF(safPath) {
		return nil, ErrNotSAF
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	tempPath, err := s.readToTemp(ctx, safPath)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tempPath)
	data, err := os.ReadFile(tempPath)
	if err != nil {
		return nil, fmt.Errorf(errTempReadFormat, err)
	}
	return data, nil
}

// OpenRead 通过 saf-read 拷到临时文件后打开；Close 时删除临时文件。
func (s *SAFFS) OpenRead(ctx context.Context, safPath string) (io.ReadCloser, error) {
	if !IsSAF(safPath) {
		return nil, ErrNotSAF
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	tempPath, err := s.readToTemp(ctx, safPath)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf(errTempReadFormat, err)
	}
	return &tempReadCloser{file: file, path: tempPath}, nil
}

// readToTemp 执行 saf-read 把 SAF 文件拷到 $TMPDIR/trux-saf-* 并返回临时文件路径。
func (s *SAFFS) readToTemp(ctx context.Context, safPath string) (string, error) {
	file, err := os.CreateTemp("", safTempPattern)
	if err != nil {
		return "", fmt.Errorf(errTempCreateFormat, err)
	}
	tempPath := file.Name()
	if closeErr := file.Close(); closeErr != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf(errTempWriteFormat, closeErr)
	}
	if _, err := s.invoke(ctx, "--op", opSAFRead, "--src", safPath, "--dest", tempPath); err != nil {
		_ = os.Remove(tempPath)
		return "", err
	}
	return tempPath, nil
}

// tempReadCloser 在 Close 时删除中转临时文件。
type tempReadCloser struct {
	file *os.File
	path string
}

// Read 实现 io.Reader。
func (r *tempReadCloser) Read(p []byte) (int, error) { return r.file.Read(p) }

// Close 关闭文件并删除临时文件。
func (r *tempReadCloser) Close() error {
	closeErr := r.file.Close()
	removeErr := os.Remove(r.path)
	if closeErr != nil {
		return closeErr
	}
	return removeErr
}

// WriteFile 先把数据写 $TMPDIR 中转，再 saf-write 到 SAF，最后删除临时文件。
func (s *SAFFS) WriteFile(ctx context.Context, safPath string, data []byte) error {
	if !IsSAF(safPath) {
		return ErrNotSAF
	}
	if err := s.available(); err != nil {
		return err
	}
	file, err := os.CreateTemp("", safTempPattern)
	if err != nil {
		return fmt.Errorf(errTempCreateFormat, err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf(errTempWriteFormat, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf(errTempWriteFormat, err)
	}
	_, err = s.invoke(ctx, "--op", opSAFWrite, "--src", tempPath, "--dest", safPath)
	return err
}

// Create 返回写入端：数据先写临时文件，Close 时 saf-write 到 SAF 并清理临时文件。
func (s *SAFFS) Create(ctx context.Context, safPath string) (io.WriteCloser, error) {
	if !IsSAF(safPath) {
		return nil, ErrNotSAF
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", safTempPattern)
	if err != nil {
		return nil, fmt.Errorf(errTempCreateFormat, err)
	}
	return &safWriteCloser{fs: s, ctx: ctx, file: file, tempPath: file.Name(), dest: safPath}, nil
}

// safWriteCloser 是 SAF 写入端：Close 时提交 saf-write。
type safWriteCloser struct {
	fs       *SAFFS
	ctx      context.Context
	file     *os.File
	tempPath string
	dest     string
	closed   bool
}

// Write 写入临时文件。
func (w *safWriteCloser) Write(p []byte) (int, error) {
	if w.closed {
		return 0, fmt.Errorf(errWriteClosed)
	}
	return w.file.Write(p)
}

// Close 关闭临时文件并 saf-write 到 SAF；重复 Close 返回 nil。
func (w *safWriteCloser) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	defer os.Remove(w.tempPath)
	if err := w.file.Close(); err != nil {
		return fmt.Errorf(errTempWriteFormat, err)
	}
	_, err := w.fs.invoke(w.ctx, "--op", opSAFWrite, "--src", w.tempPath, "--dest", w.dest)
	return err
}

// Mkdir 通过 saf-mkdir 创建目录。
func (s *SAFFS) Mkdir(ctx context.Context, safPath string) error {
	if !IsSAF(safPath) {
		return ErrNotSAF
	}
	if err := s.available(); err != nil {
		return err
	}
	_, err := s.invoke(ctx, "--op", opSAFMkdir, "--path", safPath)
	return err
}

// Remove 通过 saf-rm 删除；目录递归由附加包实现（PK-24），recursive 仅作语义提示。
func (s *SAFFS) Remove(ctx context.Context, safPath string, recursive bool) error {
	if !IsSAF(safPath) {
		return ErrNotSAF
	}
	if err := s.available(); err != nil {
		return err
	}
	_, err := s.invoke(ctx, "--op", opSAFRm, "--path", safPath)
	return err
}
