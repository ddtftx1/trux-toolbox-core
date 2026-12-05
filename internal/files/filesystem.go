// filesystem.go 实现 M9 的虚拟文件系统接入（FM-17/18, V-01..V-11）：
// 根据路径选择 OSFS / SAFFS、把 vfs.Entry 转成列表项、以及 SAF 能力降级判断。
//
// 设计边界：本包只做「路径前缀识别 + 转发 + 渲染降级」；SAF 语义全部在附加包侧。
// 由于 vfs.FS 不暴露 rename/chmod/symlink/uid 等原语，这些 OS 专有操作以
// 可选本地原语实现（见 ops.go 的 local* 注释），SAF 走能力降级。
package files

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// errSAFUnavailable 表示没有任何可用的 SAF 存储提供者（V-02）。
var errSAFUnavailable = errors.New(safUnavailableBaseReason)

// osFSDefault 返回本地文件系统实现（OSFS 无状态，可安全复用）。
func osFSDefault() vfs.FS { return vfs.NewOSFS() }

// fsForPath 返回处理 path 的文件系统。
//
// SAF 虚拟路径（saf:/…）必须有可用的 storage 附加包；否则返回 vfs.ErrUnavailable，
// 调用方必须在界面说明（V-02/A-11）。
func (m *Model) fsForPath(path string) (vfs.FS, error) {
	if vfs.IsSAF(path) {
		if m.safFS == nil || !m.safOK {
			return nil, vfs.ErrUnavailable
		}
		return m.safFS, nil
	}
	if m.osFS == nil {
		return osFSDefault(), nil
	}
	return m.osFS, nil
}

// fsForDir 是 fsForPath 的目录版本：不可用时返回 nil（界面显示降级原因）。
func (m *Model) fsForDir(dir string) vfs.FS {
	fsys, err := m.fsForPath(dir)
	if err != nil {
		return nil
	}
	return fsys
}

// safAvailable 报告 SAF 本地存储是否可用（有 storage 包且 requires 齐全）。
func (m *Model) safAvailable() bool { return m.safFS != nil && m.safOK }

// currentDirIsSAF 报告当前目录是否是 SAF 虚拟路径。
func (m *Model) currentDirIsSAF() bool { return vfs.IsSAF(m.dir) }

// setDir 切换当前目录并同步当前文件系统（m.fs）。
func (m *Model) setDir(dir string) {
	m.dir = dir
	if m.osFS == nil {
		m.osFS = osFSDefault()
	}
	if fsys, err := m.fsForPath(dir); err == nil {
		m.fs = fsys
		return
	}
	// SAF 不可用时退化为 OSFS，真正的错误由调用方在 loadDir 里提示。
	m.fs = m.osFS
}

// capabilities 返回当前文件系统的能力表；未知时按 OS 全能力处理。
func (m *Model) capabilities() vfs.Capability {
	fsys := m.fs
	if fsys == nil {
		return vfs.Capability{Preview: true, Rename: true, Chmod: true, Symlink: true}
	}
	return fsys.Capabilities()
}

// isSAFRootPath 报告 path 是否 SAF 根（saf:/ 或 saf:）。
func isSAFRootPath(p string) bool {
	lower := strings.ToLower(p)
	return lower == "saf:" || lower == "saf:/"
}

// cleanSAFPath 归一化 SAF 虚拟路径（用 path 语义，不触碰 OS 绝对路径）。
func cleanSAFPath(p string) string {
	if isSAFRootPath(p) {
		return vfs.SAFRoot
	}
	cleaned := path.Clean(p)
	if cleaned == "." {
		return vfs.SAFRoot
	}
	if !strings.HasPrefix(cleaned, "saf:/") {
		return vfs.SAFRoot
	}
	return cleaned
}

// joinFSPath 在目录后拼接条目名；SAF 路径按 posix 语义拼接，本地路径用 filepath。
func joinFSPath(dir, name string) string {
	if vfs.IsSAF(dir) {
		if isSAFRootPath(dir) {
			// SAF 根的条目名不应带前导斜杠；插件应返回安全 label，
			// 这里再防御一次，避免拼出 saf:// 无法解析。
			return vfs.SAFRoot + strings.TrimLeft(name, "/")
		}
		return strings.TrimSuffix(dir, "/") + "/" + name
	}
	return filepath.Join(dir, name)
}

// parentFSPath 返回父目录；SAF 根的父目录仍是自身，本地根同理。
func parentFSPath(p string) string {
	if vfs.IsSAF(p) {
		if isSAFRootPath(p) {
			return vfs.SAFRoot
		}
		trimmed := strings.TrimSuffix(cleanSAFPath(p), "/")
		index := strings.LastIndex(trimmed, "/")
		if index <= len("saf:") {
			return vfs.SAFRoot
		}
		return trimmed[:index]
	}
	return filepath.Dir(p)
}

// baseFSPath 返回路径最后一段；SAF 路径用 posix 语义。
func baseFSPath(p string) string {
	if vfs.IsSAF(p) {
		return path.Base(cleanSAFPath(p))
	}
	return filepath.Base(p)
}

// cleanFSPath 归一化用户输入的路径（SAF 用 posix 语义，本地用 filepath）。
func cleanFSPath(p string) string {
	if vfs.IsSAF(p) {
		return cleanSAFPath(p)
	}
	return filepath.Clean(p)
}

// sameFSPath 判断两个路径是否指向同一位置（跨方案恒不等）。
func sameFSPath(left, right string) bool {
	leftSAF, rightSAF := vfs.IsSAF(left), vfs.IsSAF(right)
	if leftSAF != rightSAF {
		return false
	}
	if leftSAF {
		return cleanSAFPath(left) == cleanSAFPath(right)
	}
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return left == right
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

// isWithinFSPath 判断 child 是否等于 parent 或位于其子孙路径中（跨方案恒 false）。
func isWithinFSPath(parent, child string) bool {
	parentSAF, childSAF := vfs.IsSAF(parent), vfs.IsSAF(child)
	if parentSAF != childSAF {
		return false
	}
	if parentSAF {
		parentClean := strings.TrimSuffix(cleanSAFPath(parent), "/")
		childClean := strings.TrimSuffix(cleanSAFPath(child), "/")
		if parentClean == childClean {
			return true
		}
		return strings.HasPrefix(childClean, parentClean+"/")
	}
	parentAbs, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	childAbs, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	parentAbs, childAbs = filepath.Clean(parentAbs), filepath.Clean(childAbs)
	if parentAbs == childAbs {
		return true
	}
	rel, err := filepath.Rel(parentAbs, childAbs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// entryFromVFS 把 vfs.Entry 转成文件管理器列表项。
//
// 目录项内容嗅探（可执行/无后缀文本）只在本地 FS 上做：SAF 每次读取都会 spawn
// 附加包，且 SAF 无「可执行」概念，因此按后缀分类即可。
func entryFromVFS(ctx context.Context, fsys vfs.FS, parent string, item vfs.Entry) DirEntry {
	entry := DirEntry{
		Name:      item.Name,
		Path:      joinFSPath(parent, item.Name),
		IsDir:     item.Dir,
		IsSymlink: item.Link != "",
		Size:      item.Size,
		Mode:      item.Mode,
		ModTime:   item.ModTime,
	}
	entry.Kind = classifyVFS(ctx, fsys, entry)
	return entry
}

// classifyVFS 按 FM-04 优先级分类；内容判据通过 fsys 读取（不再直接 os.Open）。
func classifyVFS(ctx context.Context, fsys vfs.FS, entry DirEntry) Kind {
	if entry.IsSymlink {
		return KindSymlink
	}
	if entry.IsDir {
		return KindDir
	}
	lower := strings.ToLower(entry.Name)
	if hasAnySuffix(lower, archiveSuffixes) {
		return KindArchive
	}
	if hasAnySuffix(lower, webSuffixes) {
		return KindWeb
	}
	if hasAnySuffix(lower, textSuffixes) {
		return KindText
	}
	for _, rule := range categoryRules {
		if hasAnySuffix(lower, rule.suffixes) {
			return rule.kind
		}
	}
	// SAF：不做内容嗅探（避免每个未知文件 spawn 一次附加包；SAF 无执行语义）。
	if fsys == nil || fsys.Scheme() != vfs.SchemeOS {
		return KindFile
	}
	if fsys != nil && entry.Path != "" {
		if head, ok := readHeadFS(ctx, fsys, entry.Path, 4); ok && isExecutableHead(head) {
			return KindExecutable
		}
		if filepath.Ext(entry.Name) == "" {
			if head, ok := readHeadFS(ctx, fsys, entry.Path, 512); ok && looksLikeTextHead(head) {
				return KindText
			}
		}
	}
	return KindFile
}

// readHeadFS 通过 FS 读取文件开头最多 max 字节。
func readHeadFS(ctx context.Context, fsys vfs.FS, path string, max int) ([]byte, bool) {
	if fsys == nil || max <= 0 {
		return nil, false
	}
	reader, err := fsys.OpenRead(ctx, path)
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	buf := make([]byte, max)
	n, readErr := io.ReadFull(reader, buf)
	if readErr != nil && readErr != io.ErrUnexpectedEOF && readErr != io.EOF {
		return nil, false
	}
	return buf[:n], true
}

// isExecutableHead 判断文件头是否 ELF（4 字节）或 shebang（2 字节）（FM-04b）。
func isExecutableHead(head []byte) bool {
	if len(head) >= 4 && head[0] == 0x7f && head[1] == 'E' && head[2] == 'L' && head[3] == 'F' {
		return true
	}
	return len(head) >= 2 && head[0] == '#' && head[1] == '!'
}

// looksLikeTextHead 判断文件头是否可打印文本（无 NUL 且合法 UTF-8）。
func looksLikeTextHead(head []byte) bool {
	if len(head) == 0 {
		return true
	}
	if strings.IndexByte(string(head), 0) >= 0 {
		return false
	}
	return isValidUTF8(head)
}

// readDirFS 用文件系统抽象读取目录；隐藏文件默认包含（FM-12）。
func readDirFS(ctx context.Context, fsys vfs.FS, dir string) (DirListing, error) {
	if fsys == nil {
		return DirListing{}, errSAFUnavailable
	}
	items, err := fsys.List(ctx, dir)
	if err != nil {
		return DirListing{}, err
	}
	listing := DirListing{Entries: make([]DirEntry, 0, len(items))}
	for _, item := range items {
		if item.Name == "" {
			continue
		}
		listing.Entries = append(listing.Entries, entryFromVFS(ctx, fsys, dir, item))
	}
	return listing, nil
}

// statDirEntryFS 用文件系统抽象 stat 单个路径并转成 DirEntry。
func statDirEntryFS(ctx context.Context, fsys vfs.FS, path string) (DirEntry, error) {
	if fsys == nil {
		return DirEntry{}, errSAFUnavailable
	}
	item, err := fsys.Stat(ctx, path)
	if err != nil {
		return DirEntry{}, err
	}
	if item.Name == "" {
		item.Name = baseFSPath(path)
	}
	entry := DirEntry{
		Name:      item.Name,
		Path:      path,
		IsDir:     item.Dir,
		IsSymlink: item.Link != "",
		Size:      item.Size,
		Mode:      item.Mode,
		ModTime:   item.ModTime,
	}
	entry.Kind = classifyVFS(ctx, fsys, entry)
	return entry, nil
}

// fillOSMetadata 仅给本地路径补充 uid/gid 与创建时间（vfs.Entry 不暴露这些字段）。
//
// 这是 M9 允许的 os 例外：纯元数据读取，不参与目录列举/读写路径；SAF 恒不填充
// （详情页按 FM-18 显示 —）。
func fillOSMetadata(entry *DirEntry, fsys vfs.FS) {
	if entry == nil || fsys == nil || fsys.Scheme() != vfs.SchemeOS || vfs.IsSAF(entry.Path) {
		return
	}
	info, err := os.Lstat(entry.Path)
	if err != nil {
		return
	}
	entry.UID, entry.GID = fileUIDGID(info)
	entry.Created = fileCreateTime(info)
}

// storagePack 返回第一个声明 storage 能力的包；没有时返回零值与 false。
func (m *Model) storagePack() (packs.Package, bool) {
	return packs.StorageProvider(m.opts.StoragePacks)
}

// isValidUTF8 判断字节序列是否为合法 UTF-8。
func isValidUTF8(data []byte) bool {
	return utf8.Valid(data)
}
