// scan.go 负责附加包的发现、manifest 校验、缺依赖标记与排序（PK-01/PK-04/PK-05）。
package packs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
)

const (
	// schemaVersion 是唯一受支持的 manifest schema（PACKAGING 第 4 节）。
	schemaVersion = 1
	// defaultTimeoutSec 是 manifest 未写 timeout_sec 时的调用超时（PK-02）。
	defaultTimeoutSec = 30
	// defaultOrder 是 manifest 未写 order 时的主菜单排序值（PK-03）。
	defaultOrder = 100
	// manifestFilename 是每个包目录内的清单文件名（PK-01）。
	manifestFilename = "manifest.json"
	// defaultPacksPrefix 是 PREFIX 环境变量缺失时的 Termux 默认前缀，仅用于 DefaultDir。
	defaultPacksPrefix = "/data/data/com.termux/files/usr"
	// maxManifestBytes 是 manifest.json 的大小上限（1 MiB），防止超大文件拖垮扫描。
	maxManifestBytes = 1 << 20
	// minTimeoutSec/maxTimeoutSec 是 manifest.timeout_sec 的合法范围（秒）。
	// 上限同时避免 time.Duration 溢出为负、或被写成事实上的「永不超时」（SPEC PK-02/PK-13）。
	minTimeoutSec = 1
	maxTimeoutSec = 3600
)

// namePattern 是 manifest.name 的合法格式（PACKAGING 第 4 节）。
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// errManifestTooLarge 表示 manifest.json 超过 maxManifestBytes。
var errManifestTooLarge = errors.New("manifest too large")

// Manifest 是 manifest.json 的结构，字段与 PACKAGING 第 4 节逐字对应。
type Manifest struct {
	Schema     int      `json:"schema"`
	Name       string   `json:"name"`
	Display    string   `json:"display"`
	Version    string   `json:"version"`
	Entry      string   `json:"entry"`
	Args       []string `json:"args"`
	TimeoutSec int      `json:"timeout_sec"`
	Order      int      `json:"order"`
	Requires   []string `json:"requires"`
}

// ScanError 描述一个被跳过的包（或其 manifest）及原因。
//
// Name 取包目录名：manifest 解析失败时也能展示；Path 是 manifest.json 路径。
// Reason 是可直接展示给用户的中文原因（PK-05 不允许静默跳过）。
type ScanError struct {
	Name   string
	Path   string
	Reason string
}

// Error 实现 error，便于日志与测试直接打印扫描问题。
func (e ScanError) Error() string {
	if e.Name == "" {
		return fmt.Sprintf(scanDirErrorFormat, e.Path, e.Reason)
	}
	return fmt.Sprintf(scanErrorFormat, e.Name, e.Path, e.Reason)
}

// Package 是一个通过校验的附加包。
//
// Unavailable 为 true 时表示 requires 里有命令缺失，主菜单应灰显，
// Missing 按 manifest 中 requires 的顺序列出缺失命令名。
type Package struct {
	Manifest
	Dir         string
	Unavailable bool
	Missing     []string
}

// EntryPath 返回 entry 的绝对（或相对包目录拼接后）路径。
func (p Package) EntryPath() string {
	entry := filepath.FromSlash(p.Entry)
	if p.Dir == "" || filepath.IsAbs(entry) {
		return entry
	}
	return filepath.Join(p.Dir, entry)
}

// SortKey 返回主菜单排序键：order 升序，同 order 按 name 升序（PK-03）。
func (p Package) SortKey() (order int, name string) {
	return p.Order, p.Name
}

// Timeout 返回调用超时（manifest 的 timeout_sec，缺省 30s）。
//
// 防御性夹取：非正值回退 30s、超过 maxTimeoutSec 时夹到上限，避免手工构造
// Package 时 time.Duration 溢出为负、被当成「无超时」。
func (p Package) Timeout() time.Duration {
	sec := p.TimeoutSec
	if sec <= 0 {
		sec = defaultTimeoutSec
	}
	if sec > maxTimeoutSec {
		sec = maxTimeoutSec
	}
	return time.Duration(sec) * time.Second
}

// DefaultDir 返回附加包安装目录 $PREFIX/share/trux-toolbox/packs（PK-01）。
func DefaultDir() string {
	prefix := os.Getenv("PREFIX")
	if prefix == "" {
		prefix = defaultPacksPrefix
	}
	return filepath.Join(prefix, "share", "trux-toolbox", "packs")
}

// Scan 扫描 packsDir 下的每个子目录，返回通过校验的包与全部跳过原因。
//
// 规则（PACKAGING 第 4 节，一条都不省）：
//   - schema == 1；
//   - name 匹配 ^[a-z][a-z0-9-]{1,31}$；
//   - name 全局唯一（重复项进 ScanError，不静默并列）；
//   - entry 不得为绝对路径、不得含 ..，解析后仍在包目录内；
//   - entry 必须是包目录内存在且可执行的普通文件；
//   - timeout_sec 合法范围 1..3600（0/缺省取 30s）；
//   - manifest.json 不得超过 maxManifestBytes；
//   - requires 中任一命令 exec.LookPath 失败时保留该包，但标记 Unavailable 并记录缺失项。
//
// 单个包坏掉不影响其他包；packsDir 不存在（干净的首次安装）返回空结果且不报错。
// 返回的包按 order 升序、同 order 按 name 升序排列。
func Scan(packsDir string) ([]Package, []ScanError) {
	if strings.TrimSpace(packsDir) == "" {
		return nil, nil
	}

	absDir, err := filepath.Abs(packsDir)
	if err != nil {
		return nil, []ScanError{{Reason: fmt.Sprintf(scanReasonResolvePacksDir, err)}}
	}

	entries, err := os.ReadDir(absDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// 没有 packs 目录是正常状态（SPEC PK-01 的干净安装）。
			return nil, nil
		}
		return nil, []ScanError{{Path: absDir, Reason: fmt.Sprintf(scanReasonReadPacksDir, err)}}
	}

	var packages []Package
	var scanErrs []ScanError
	seenNames := make(map[string]string, len(entries))
	for _, entry := range entries {
		if !isPackDir(absDir, entry) {
			// packs 目录下散落的普通文件不是包，忽略。
			continue
		}
		pkg, scanErr := scanOnePack(absDir, entry.Name())
		if scanErr != nil {
			scanErrs = append(scanErrs, *scanErr)
			continue
		}
		// manifest.name 是包的唯一标识（PACKAGING 第 4 节）：重复项不能静默并列，
		// 否则主菜单会出现两个同名入口，排序也不稳定（PK-05 要求跳过原因可见）。
		if previousDir, ok := seenNames[pkg.Name]; ok {
			scanErrs = append(scanErrs, ScanError{
				Name:   entry.Name(),
				Path:   filepath.Join(pkg.Dir, manifestFilename),
				Reason: fmt.Sprintf(scanReasonDuplicateName, pkg.Name, previousDir),
			})
			continue
		}
		seenNames[pkg.Name] = entry.Name()
		packages = append(packages, pkg)
	}

	sort.Slice(packages, func(i, j int) bool {
		leftOrder, leftName := packages[i].SortKey()
		rightOrder, rightName := packages[j].SortKey()
		if leftOrder != rightOrder {
			return leftOrder < rightOrder
		}
		return leftName < rightName
	})

	return packages, scanErrs
}

// isPackDir 判断一个目录项是否是包目录（允许指向目录的软链，便于本地开发安装）。
func isPackDir(packsDir string, entry fs.DirEntry) bool {
	if entry.IsDir() {
		return true
	}
	if entry.Type()&fs.ModeSymlink == 0 {
		return false
	}
	info, err := os.Stat(filepath.Join(packsDir, entry.Name()))
	return err == nil && info.IsDir()
}

// scanOnePack 校验单个包目录；失败返回 ScanError，成功返回已规范化的 Package。
func scanOnePack(packsDir, dirName string) (Package, *ScanError) {
	pkgDir := filepath.Join(packsDir, dirName)
	manifestPath := filepath.Join(pkgDir, manifestFilename)

	data, err := readManifestFile(manifestPath)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return Package{}, &ScanError{Name: dirName, Path: manifestPath, Reason: scanReasonMissingManifest}
		case errors.Is(err, errManifestTooLarge):
			return Package{}, &ScanError{
				Name:   dirName,
				Path:   manifestPath,
				Reason: fmt.Sprintf(scanReasonManifestTooLarge, maxManifestBytes),
			}
		default:
			return Package{}, &ScanError{
				Name:   dirName,
				Path:   manifestPath,
				Reason: fmt.Sprintf(scanReasonReadManifest, err),
			}
		}
	}

	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Package{}, &ScanError{
			Name:   dirName,
			Path:   manifestPath,
			Reason: fmt.Sprintf(scanReasonParseManifest, err),
		}
	}

	if reason := validateManifest(pkgDir, &manifest); reason != "" {
		return Package{}, &ScanError{Name: dirName, Path: manifestPath, Reason: reason}
	}

	// 缺省值按 PACKAGING 第 4 节补齐，后续调用方只需读 Package。
	// timeout_sec 的合法范围已在 validateManifest 校验；0 表示未写，取默认 30s。
	if manifest.TimeoutSec == 0 {
		manifest.TimeoutSec = defaultTimeoutSec
	}
	if manifest.Order == 0 {
		manifest.Order = defaultOrder
	}

	missing := missingCommands(manifest.Requires)
	return Package{
		Manifest:    manifest,
		Dir:         pkgDir,
		Unavailable: len(missing) > 0,
		Missing:     missing,
	}, nil
}

// validateManifest 按 PACKAGING 第 4 节校验字段；返回空串表示通过。
func validateManifest(pkgDir string, manifest *Manifest) string {
	if manifest.Schema != schemaVersion {
		return fmt.Sprintf(scanReasonBadSchema, manifest.Schema)
	}
	if !namePattern.MatchString(manifest.Name) {
		return scanReasonBadName
	}
	if manifest.Display == "" {
		return scanReasonMissingDisplay
	}
	if manifest.Version == "" {
		return scanReasonMissingVersion
	}
	// timeout_sec 合法范围 1..3600；0/缺省走默认 30s。超范围直接拒绝，
	// 防止 time.Duration(sec)*time.Second 溢出为负后被当成「无超时」。
	if manifest.TimeoutSec < 0 || manifest.TimeoutSec > maxTimeoutSec {
		return fmt.Sprintf(scanReasonBadTimeout, minTimeoutSec, maxTimeoutSec, manifest.TimeoutSec)
	}
	if manifest.Entry == "" {
		return scanReasonMissingEntry
	}
	entry := filepath.FromSlash(manifest.Entry)
	if filepath.IsAbs(entry) {
		return scanReasonAbsoluteEntry
	}
	// 文档要求 entry 不含 ".."；先做字面拒绝，再做解析后的目录包含性复核（防穿越）。
	if strings.Contains(manifest.Entry, "..") {
		return scanReasonEscapingEntry
	}
	entryPath := filepath.Join(pkgDir, entry)
	rel, err := filepath.Rel(pkgDir, entryPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return scanReasonEscapingEntry
	}

	// 词法检查之后必须再做实体检查：entry 本身或其父目录可以是指向包目录外的
	// 符号链接（例如 entry=bin/hello、bin/hello -> /bin/sh）。os.Stat 会跟随符号
	// 链接，只做词法 Rel 会把这种「entry 逃逸」放行（M5 §1.1「解析后仍在包目录内」）。
	realPkgDir, err := filepath.EvalSymlinks(pkgDir)
	if err != nil {
		return fmt.Sprintf(scanReasonResolvePackDir, err)
	}
	realEntry, err := filepath.EvalSymlinks(entryPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Sprintf(scanReasonMissingEntryFile, manifest.Entry)
		}
		return fmt.Sprintf(scanReasonEntryStat, err)
	}
	realRel, err := filepath.Rel(realPkgDir, realEntry)
	if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
		return scanReasonEscapingEntry
	}

	info, err := os.Stat(realEntry)
	if err != nil {
		return fmt.Sprintf(scanReasonEntryStat, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Sprintf(scanReasonEntryNotRegular, manifest.Entry)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return fmt.Sprintf(scanReasonEntryNotExecutable, manifest.Entry)
	}
	return ""
}

// readManifestFile 读取 manifest.json，并限制文件大小（maxManifestBytes）。
//
// 先 LimitReader 再判长度，避免「先 Stat 再读」的 TOCTOU；超限返回 errManifestTooLarge。
func readManifestFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxManifestBytes {
		return nil, errManifestTooLarge
	}
	return data, nil
}

// missingCommands 用 exec.LookPath 检查 requires，按原顺序返回缺失的命令名。
func missingCommands(requires []string) []string {
	var missing []string
	seen := make(map[string]struct{}, len(requires))
	for _, command := range requires {
		command = strings.TrimSpace(command)
		if command == "" {
			continue
		}
		if _, err := executil.LookPath(command); err != nil {
			if _, ok := seen[command]; ok {
				continue
			}
			seen[command] = struct{}{}
			missing = append(missing, command)
		}
	}
	return missing
}
