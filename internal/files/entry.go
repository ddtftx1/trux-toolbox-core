// entry.go 定义文件管理器数据层：目录项结构、目录读取、种类识别与字段格式化
// （FM-01/FM-02/FM-03/FM-12/FM-13, U-10）。
package files

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// Kind 是文件种类，决定列表图标与 Enter 分流（FM-04）。
type Kind int

const (
	// KindFile 是普通文件（含未知类型）。
	KindFile Kind = iota
	// KindDir 是目录。
	KindDir
	// KindSymlink 是符号链接（不跟随）。
	KindSymlink
	// KindArchive 是归档文件（7z/zip/rar/tar.gz）。
	KindArchive
	// KindText 是文本类文件（FM-04 第 4 类）。
	KindText
	// KindWeb 是网页类文件（FM-04 第 3 类）。
	KindWeb
	// KindImage 是图片（FM-04d）。
	KindImage
	// KindAudio 是音频（FM-04d）。
	KindAudio
	// KindVideo 是视频（FM-04d）。
	KindVideo
	// KindDoc 是文档（FM-04d）。
	KindDoc
	// KindDiskImage 是磁盘镜像（FM-04d/第 6 类）。
	KindDiskImage
	// KindFont 是字体（FM-04d）。
	KindFont
	// KindExecutable 是可执行文件（FM-04b：仅内容判据）。
	KindExecutable
)

// DirEntry 是列表中的一条目录项（不含 ../ 与 EOF 两个伪条目）。
type DirEntry struct {
	Name      string
	Path      string
	IsDir     bool
	IsSymlink bool
	Size      int64
	Mode      os.FileMode
	UID       uint32
	GID       uint32
	ModTime   time.Time
	// Created 是文件创建时间；Linux 上取 stat 的 ctime，取不到时为零值。
	Created time.Time
	Kind    Kind
}

// DirListing 是一次目录读取的结果。
type DirListing struct {
	Entries []DirEntry
	// Skipped 是无法 lstat 的条目数；调用方必须在界面上说明（A-11）。
	Skipped int
}

// archiveSuffixes 是归档文件后缀（SPEC AR-01）。
var archiveSuffixes = []string{".7z", ".zip", ".rar", ".tar.gz", ".tgz"}

// webSuffixes 是网页类文件后缀（FM-04 第 3 类），优先于文本类判定。
var webSuffixes = []string{".html", ".htm", ".xhtml", ".mht"}

// textSuffixes 是文本类文件后缀（FM-04c 全表；.html/.htm 先命中网页类）。
var textSuffixes = []string{
	".txt", ".md", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
	".log", ".sh", ".bash", ".py", ".go", ".js", ".ts", ".css", ".xml",
	".c", ".h", ".cpp", ".csv", ".tsv", ".html", ".htm", ".sql", ".rst",
	".tex", ".svg", ".diff", ".patch", ".env", ".properties", ".gradle",
	".rs", ".java", ".kt", ".swift", ".rb", ".php", ".lua", ".pl", ".r",
	".scala", ".m",
}

// 扩充类别后缀表（FM-04d）；顺序即分类优先级（互不重叠）。
var (
	imageSuffixes = []string{
		".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".ico", ".heic",
		".avif", ".tiff",
	}
	audioSuffixes = []string{
		".mp3", ".flac", ".wav", ".ogg", ".m4a", ".aac", ".opus", ".wma",
	}
	videoSuffixes = []string{
		".mp4", ".mkv", ".avi", ".mov", ".webm", ".flv", ".3gp", ".ts",
	}
	docSuffixes = []string{
		".pdf", ".epub", ".mobi", ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".rtf",
	}
	diskImageSuffixes = []string{
		".img", ".iso", ".qcow2", ".vdi", ".vhdx", ".bin",
	}
	fontSuffixes = []string{
		".ttf", ".otf", ".woff", ".woff2",
	}
)

// categoryRule 是「后缀 → 扩充类别」规则（FM-04d）。
type categoryRule struct {
	kind     Kind
	suffixes []string
}

// categoryRules 按 FM-04d 表格顺序排列。
var categoryRules = []categoryRule{
	{KindImage, imageSuffixes},
	{KindAudio, audioSuffixes},
	{KindVideo, videoSuffixes},
	{KindDoc, docSuffixes},
	{KindDiskImage, diskImageSuffixes},
	{KindFont, fontSuffixes},
}

// ReadDir 读取 dir 下的目录项，隐藏文件默认包含（FM-12）。
func ReadDir(dir string) (DirListing, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return DirListing{}, err
	}
	listing := DirListing{Entries: make([]DirEntry, 0, len(items))}
	for _, item := range items {
		name := item.Name()
		path := filepath.Join(dir, name)
		info, statErr := os.Lstat(path)
		if statErr != nil {
			listing.Skipped++
			continue
		}
		listing.Entries = append(listing.Entries, newDirEntry(name, path, info))
	}
	return listing, nil
}

// newDirEntry 由 FileInfo 构造目录项。
func newDirEntry(name, path string, info os.FileInfo) DirEntry {
	entry := DirEntry{
		Name:      name,
		Path:      path,
		IsDir:     info.IsDir(),
		IsSymlink: info.Mode()&os.ModeSymlink != 0,
		Size:      info.Size(),
		Mode:      info.Mode(),
		ModTime:   info.ModTime(),
		Created:   fileCreateTime(info),
	}
	entry.UID, entry.GID = fileUIDGID(info)
	entry.Kind = classify(entry)
	return entry
}

// classify 按 FM-04 优先级判定种类：
// 符号链接 → 目录 → 归档 → 网页 → 文本后缀 → 扩充类别（FM-04d）→
// 可执行内容判据（FM-04b）→ 无后缀文本判据 → 普通文件。
func classify(entry DirEntry) Kind {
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
	if entry.Path != "" && entry.Mode.IsRegular() {
		// FM-04b：可执行只由文件头内容判定，权限位既不充分也不必要。
		// FM-04a：/sdcard、/storage 下的 FUSE 对所有文件报告 0o770（+x 恒真），
		// 本实现完全不读取权限位，因此假 +x 不会造成误判。
		if looksExecutable(entry.Path) {
			return KindExecutable
		}
		// FM-04c 补充：无后缀且前 512 字节无 NUL 的文件按文本类处理。
		if filepath.Ext(entry.Name) == "" && LooksLikeText(entry.Path) {
			return KindText
		}
	}
	return KindFile
}

// hasAnySuffix 报告 name（已小写）是否以任一后缀结尾。
func hasAnySuffix(name string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// looksExecutable 用文件头内容判断可执行（FM-04b）：4 字节 ELF 或 2 字节 "#!"。
//
// 权限位不参与判定；FUSE 路径与普通路径使用同一内容判据，因此假 +x 不会误判。
func looksExecutable(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	head := make([]byte, 4)
	n, readErr := io.ReadFull(file, head)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		return false
	}
	if n >= 4 && bytes.Equal(head[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		return true
	}
	return n >= 2 && head[0] == '#' && head[1] == '!'
}

// LooksLikeText 判断无后缀文件是否像可打印文本（FM-04c 补充判据）。
//
// 只读取开头最多 512 字节；含 NUL 或非法 UTF-8 时视为非文本。
// 空文件没有 NUL，按文本类处理。
func LooksLikeText(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		return false
	}
	buf = buf[:n]
	if len(buf) == 0 {
		return true
	}
	if strings.IndexByte(string(buf), 0) >= 0 {
		return false
	}
	return utf8.Valid(buf)
}

// IsTextPath 判断路径是否应按文本类处理（FM-04 第 4 类）。
//
// classify 已把无后缀可打印文本归为 KindText；这里保留兜底嗅探，供手工构造的
// DirEntry（KindFile + 无后缀）也按文本分流，避免行为回退。
func IsTextPath(entry DirEntry) bool {
	if entry.IsDir || entry.IsSymlink {
		return false
	}
	if entry.Kind == KindText {
		return true
	}
	if entry.Kind != KindFile {
		return false
	}
	if filepath.Ext(entry.Name) != "" {
		return false
	}
	return entry.Path != "" && LooksLikeText(entry.Path)
}

// FormatSize 把字节数格式化为 B/KB/MB/GB（FM-02）：
// 小于 1KB 取整，其余保留 1 位小数。
func FormatSize(size int64) string {
	if size < 0 {
		size = 0
	}
	if size < 1024 {
		return fmt.Sprintf("%d %s", size, unitByte)
	}
	value := float64(size)
	for _, unit := range []string{unitKB, unitMB, unitGB} {
		value /= 1024
		if value < 1024 || unit == unitGB {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
	}
	return fmt.Sprintf("%.1f %s", value, unitGB)
}

// FormatEntrySize 返回列表用大小：目录恒为 —（FM-03），其余按动态单位。
func FormatEntrySize(entry DirEntry) string {
	if entry.IsDir {
		return dashText
	}
	return FormatSize(entry.Size)
}

// FormatTime 返回列表用修改时间（本地时区，精确到分钟）。
func FormatTime(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04")
}

// FormatTimeSeconds 返回详情页用时间（本地时区，精确到秒）。
func FormatTimeSeconds(t time.Time) string {
	if t.IsZero() {
		return dashText
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// FormatMode 返回 -rw-r--r-- 形式的权限串（FM-13）。
func FormatMode(mode os.FileMode) string {
	buf := []byte("----------")
	switch {
	case mode&os.ModeSymlink != 0:
		buf[0] = 'l'
	case mode.IsDir():
		buf[0] = 'd'
	}
	perm := mode.Perm()
	for i := 0; i < 9; i++ {
		if perm&(1<<uint(8-i)) == 0 {
			continue
		}
		switch i % 3 {
		case 0:
			buf[i+1] = 'r'
		case 1:
			buf[i+1] = 'w'
		case 2:
			buf[i+1] = 'x'
		}
	}
	return string(buf)
}

// FormatOwner 返回数字 uid:gid（FM-13，不解析用户名）。
func FormatOwner(uid, gid uint32) string {
	return fmt.Sprintf("%d:%d", uid, gid)
}

// Icon 返回列表图标（FM-01）：目录 d、普通文件 -、符号链接 l、归档 a、可执行 *。
func Icon(kind Kind) string {
	switch kind {
	case KindDir:
		return iconDir
	case KindSymlink:
		return iconSymlink
	case KindArchive:
		return iconArchive
	case KindImage:
		return iconImage
	case KindAudio:
		return iconAudio
	case KindVideo:
		return iconVideo
	case KindDoc:
		return iconDoc
	case KindDiskImage:
		return iconDiskImage
	case KindFont:
		return iconFont
	case KindExecutable:
		return iconExec
	default:
		return iconFile
	}
}

// TypeLabel 返回列表「类型」列文案。
func TypeLabel(kind Kind) string {
	switch kind {
	case KindDir:
		return typeDir
	case KindSymlink:
		return typeSymlink
	case KindArchive:
		return typeArchive
	case KindText:
		return typeText
	case KindWeb:
		return typeWeb
	case KindImage:
		return typeImage
	case KindAudio:
		return typeAudio
	case KindVideo:
		return typeVideo
	case KindDoc:
		return typeDoc
	case KindDiskImage:
		return typeDiskImage
	case KindFont:
		return typeFont
	case KindExecutable:
		return typeExecutable
	default:
		return typeFile
	}
}

// FormatLabel 返回详情页「格式」文案（FD-01）。
func FormatLabel(entry DirEntry) string {
	if entry.IsSymlink {
		return formatSymlink
	}
	if entry.IsDir {
		return formatDir
	}
	lower := strings.ToLower(entry.Name)
	for _, suffix := range archiveSuffixes {
		if strings.HasSuffix(lower, suffix) {
			if label, ok := formatLabelsBySuffix[suffix]; ok {
				return label
			}
			return formatArchive
		}
	}
	if entry.Kind == KindWeb {
		if label, ok := formatLabelsBySuffix[filepath.Ext(lower)]; ok {
			return label
		}
		return formatWeb
	}
	if entry.Kind == KindExecutable {
		return formatExecutable
	}
	switch entry.Kind {
	case KindImage:
		return typeImage
	case KindAudio:
		return typeAudio
	case KindVideo:
		return typeVideo
	case KindDoc:
		return typeDoc
	case KindDiskImage:
		return typeDiskImage
	case KindFont:
		return typeFont
	}
	if ext := filepath.Ext(lower); ext != "" {
		if label, ok := formatLabelsBySuffix[ext]; ok {
			return label
		}
	}
	if entry.Kind == KindText {
		return formatText
	}
	return formatPlain
}

// padDisplay 按显示宽度补空格到 width 列；超宽时按显示宽度截断（U-10）。
func padDisplay(text string, width int) string {
	return ui.PadRight(ui.Truncate(text, width), width)
}
