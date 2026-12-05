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
	// acceptsKindFile / acceptsKindDir 是 manifest.accepts_kind 的合法取值（PACKAGING 第 4 节）。
	acceptsKindFile = "file"
	acceptsKindDir  = "dir"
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
	// Accepts 是接受的扩展名（小写带点，如 [".apk", ".apks"]），决定包出现在
	// 文件管理器「扩展…」菜单的哪些条目上（PK-09）；空数组 = 不进「扩展…」菜单。
	Accepts []string `json:"accepts"`
	// AcceptsKind 是接受的文件类型："file"（默认，普通文件）或 "dir"（目录名后缀）。
	AcceptsKind string `json:"accepts_kind"`
	// ExtraMenu 为 true 时额外在主菜单一级追加独立入口（PK-08）。
	ExtraMenu bool `json:"extra_menu"`
	// Summary 是一句话用途说明，显示在「附加包管理」列表第 2 行（PN-01）。
	Summary string `json:"summary"`
	// Capabilities 是融合接入声明（PK-23）；省略表示不融合，保持旧行为。
	// 扫描时逐项校验，非法项被丢弃并记 ScanError（不阻断包本身）。
	Capabilities []Capability `json:"capabilities"`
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

// MatchesEntry 按 PACKAGING 第 4 节 PK-09 规则判断包是否接受该条目。
//
// 规则（与文档一字不差）：
//   - Accepts 为空 → 永远不匹配（该包不进「扩展…」菜单）；
//   - accepts_kind 决定匹配文件还是目录：""/"file" 只匹配普通文件，"dir" 只匹配目录，
//     两者互不匹配（目录包不匹配普通文件，文件包不匹配目录）；
//   - 只取名字最后一段扩展名并转小写比较：a.tar.gz → .gz（不是 .tar.gz）；
//   - 无扩展名的条目（README、Makefile）永远不匹配；
//   - 隐藏文件 .env 的扩展名按「无扩展名」处理，不匹配 .env；
//   - 匹配是字符串相等，不支持通配符。
//
// 已停用的包由调用方（app）在调用前按 packs.json 过滤，本方法只做 accepts 匹配。
func (p Package) MatchesEntry(name string, isDir bool) bool {
	if len(p.Accepts) == 0 {
		return false
	}
	// accepts_kind 缺省为 file；校验阶段只允许 ""/"file"/"dir"，这里对手工构造的
	// 未知值按 file 处理（Scan 出来的包不会出现未知值）。
	if wantDir := p.AcceptsKind == acceptsKindDir; wantDir != isDir {
		return false
	}

	ext := lastLowerExtension(name)
	if ext == "" {
		return false
	}
	for _, accept := range p.Accepts {
		if accept == ext {
			return true
		}
	}
	return false
}

// lastLowerExtension 返回条目名最后一段扩展名（小写、含点）；无扩展名或隐藏文件返回 ""。
//
// 只取最后一段：a.tar.gz → .gz。隐藏文件（.env）的点在首位，按无扩展名处理；
// 以点结尾的名字（a.）也没有有效扩展名。
func lastLowerExtension(name string) string {
	base := filepath.Base(name)
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || dot == len(base)-1 {
		return ""
	}
	return strings.ToLower(base[dot:])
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
//   - name 全局唯一（重复项按 order 取生效项，其余进 ScanError，不静默并列）；
//   - entry 不得为绝对路径、不得含 ..，解析后仍在包目录内；
//   - entry 必须是包目录内存在且可执行的普通文件；
//   - timeout_sec 合法范围 1..3600（0/缺省取 30s）；
//   - manifest.json 不得超过 maxManifestBytes；
//   - accepts / accepts_kind 合法（PACKAGING 第 4 节）；
//   - capabilities 逐项校验：非法项整项丢弃并记 ScanError，但不阻断包本身（PK-23）；
//   - requires 中任一命令 exec.LookPath 失败时保留该包，但标记 Unavailable 并记录缺失项。
//
// 单个包坏掉不影响其他包；packsDir 不存在（干净的首次安装）返回空结果且不报错。
// 返回的包按 order 升序、同 order 按 name 升序排列。
//
// 注意：返回的 ScanError 既包含「被跳过的包」原因，也包含 capabilities 的非阻断提示
// （后者对应的包仍在 packages 中）。调用方统计「跳过包数」时需自行区分。
//
// 本函数只返回「生效且有效」的包，是既有调用方的兼容入口；需要展示无效/重复包
// （附加包管理列表）时用 ScanInstalled。
func Scan(packsDir string) ([]Package, []ScanError) {
	installed, scanErrs := ScanInstalled(packsDir)
	var packages []Package
	for i := range installed {
		if installed[i].Package != nil && !installed[i].Duplicate {
			packages = append(packages, *installed[i].Package)
		}
	}
	return packages, scanErrs
}

// Installed 是「附加包管理」列表（PN）的一条：每个包目录一条，含无效与重复包。
//
//   - Package 非 nil 表示该目录的 manifest 有效且是同名包中的生效项；
//   - Err 非 nil 表示该目录无效（清单损坏/缺 entry 等）或同名重复，此时 Package 为 nil；
//   - Duplicate 为 true 表示该目录与另一个目录声明了相同 name，且按 order 不是生效项；
//     条目仍返回，供管理界面展示 `* 重复` 并按目录删除（PACKAGING 4.3）。
type Installed struct {
	DirName   string
	Dir       string
	Package   *Package
	Err       *ScanError
	Duplicate bool
}

// ScanInstalled 扫描 packsDir，每个包目录都返回一条 Installed（含无效/重复包）。
//
// 与 Scan 的区别：Scan 只返回生效且有效的包，供主菜单/扩展菜单使用；本函数额外
// 返回无效清单与重复 name 的目录，供「附加包管理」列表展示与删除（PN-01/PN-02）。
//
// 重复 name 的处理（PACKAGING 4.3）：按 order 取首个生效（同 order 取目录名小者），
// 其余标 Duplicate 且 Err 指向重复原因。返回的 ScanError 与 Scan 完全一致（全量原因）。
//
// 排序：生效包按 order 升序、同 order 按 name 升序；无效/重复包按目录名升序，
// 保证 PN 列表显示顺序稳定。
// 边界：packsDir 不存在返回 nil,nil；散落文件忽略；指向目录的符号链接照旧接受。
func ScanInstalled(packsDir string) ([]Installed, []ScanError) {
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

	// 第一遍：逐目录扫描，先拿到 manifest 有效性与原始 Package（尚未判重）。
	scanned := make([]scannedPack, 0, len(entries))
	for _, entry := range entries {
		if !isPackDir(absDir, entry) {
			// packs 目录下散落的普通文件不是包，忽略。
			continue
		}
		pkg, scanErr, capabilityErrs := scanOnePack(absDir, entry.Name())
		item := scannedPack{
			dirName:        entry.Name(),
			dir:            filepath.Join(absDir, entry.Name()),
			capabilityErrs: capabilityErrs,
		}
		if scanErr != nil {
			item.scanErr = scanErr
		} else {
			item.pkg = &pkg
		}
		scanned = append(scanned, item)
	}

	// 第二遍：判重后组装 Installed 与 ScanError（错误顺序仍按目录名，稳定可测）。
	duplicates := resolveDuplicateNames(scanned)
	var installed []Installed
	var scanErrs []ScanError
	for i := range scanned {
		item := &scanned[i]
		switch {
		case item.scanErr != nil:
			scanErrs = append(scanErrs, *item.scanErr)
			installed = append(installed, Installed{
				DirName: item.dirName,
				Dir:     item.dir,
				Err:     item.scanErr,
			})
		case duplicates[i] != "":
			// manifest.name 是包的唯一标识（PACKAGING 第 4 节）：重复项不能静默并列，
			// 也不能静默丢弃——管理列表要能看到它并允许删除（PACKAGING 4.3/PK-05）。
			dupErr := &ScanError{
				Name:   item.dirName,
				Path:   filepath.Join(item.dir, manifestFilename),
				Reason: fmt.Sprintf(scanReasonDuplicateName, item.pkg.Name, duplicates[i]),
			}
			scanErrs = append(scanErrs, *dupErr)
			installed = append(installed, Installed{
				DirName:   item.dirName,
				Dir:       item.dir,
				Err:       dupErr,
				Duplicate: true,
			})
		default:
			// 合法 capability 之外的问题不阻断包；这些问题（非法 capability）
			// 仍要进 ScanError 列表，供 UI 提示（PK-23 / PK-05）。
			scanErrs = append(scanErrs, item.capabilityErrs...)
			installed = append(installed, Installed{
				DirName: item.dirName,
				Dir:     item.dir,
				Package: item.pkg,
			})
		}
	}

	sortInstalled(installed)
	return installed, scanErrs
}

// scannedPack 是扫描第一遍的中间结果：目录信息 + 有效 Package 或无效原因。
type scannedPack struct {
	dirName string
	dir     string
	pkg     *Package
	scanErr *ScanError
	// capabilityErrs 是该包 capabilities 的非阻断问题（包本身有效）。
	capabilityErrs []ScanError
}

// resolveDuplicateNames 按 PACKAGING 4.3 为同名包选出生效项。
//
// 返回 map：键是 scanned 下标，值是该下标对应目录「被谁取代」的生效目录名。
// 生效项不出现在 map 中；无重复的包也不出现。选取规则：order 升序，同 order 取目录名小者。
func resolveDuplicateNames(scanned []scannedPack) map[int]string {
	type candidate struct {
		index   int
		order   int
		dirName string
	}
	byName := make(map[string][]candidate)
	for i := range scanned {
		pkg := scanned[i].pkg
		if pkg == nil {
			continue
		}
		byName[pkg.Name] = append(byName[pkg.Name], candidate{
			index:   i,
			order:   pkg.Order,
			dirName: scanned[i].dirName,
		})
	}

	duplicates := make(map[int]string)
	for _, candidates := range byName {
		if len(candidates) < 2 {
			continue
		}
		winner := candidates[0]
		for _, current := range candidates[1:] {
			if current.order < winner.order ||
				(current.order == winner.order && current.dirName < winner.dirName) {
				winner = current
			}
		}
		for _, current := range candidates {
			if current.index == winner.index {
				continue
			}
			duplicates[current.index] = winner.dirName
		}
	}
	return duplicates
}

// sortInstalled 排序 PN 列表：生效包按 order/name 在前，无效/重复包按目录名在后。
func sortInstalled(installed []Installed) {
	sort.SliceStable(installed, func(i, j int) bool {
		left, right := installed[i], installed[j]
		leftActive := left.Package != nil && !left.Duplicate
		rightActive := right.Package != nil && !right.Duplicate
		if leftActive != rightActive {
			return leftActive
		}
		if leftActive {
			leftOrder, leftName := left.Package.SortKey()
			rightOrder, rightName := right.Package.SortKey()
			if leftOrder != rightOrder {
				return leftOrder < rightOrder
			}
			if leftName != rightName {
				return leftName < rightName
			}
		}
		return left.DirName < right.DirName
	})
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
// scanOnePack 校验单个包目录；失败返回 ScanError，成功返回已规范化的 Package。
//
// 第三个返回值是 capabilities 的非阻断问题（非法 capability 已被丢弃）：包仍然有效，
// 调用方应把它们并入 ScanError 列表供 UI 展示（PK-23 / PK-05）。
func scanOnePack(packsDir, dirName string) (Package, *ScanError, []ScanError) {
	pkgDir := filepath.Join(packsDir, dirName)
	manifestPath := filepath.Join(pkgDir, manifestFilename)

	data, err := readManifestFile(manifestPath)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return Package{}, &ScanError{Name: dirName, Path: manifestPath, Reason: scanReasonMissingManifest}, nil
		case errors.Is(err, errManifestTooLarge):
			return Package{}, &ScanError{
				Name:   dirName,
				Path:   manifestPath,
				Reason: fmt.Sprintf(scanReasonManifestTooLarge, maxManifestBytes),
			}, nil
		default:
			return Package{}, &ScanError{
				Name:   dirName,
				Path:   manifestPath,
				Reason: fmt.Sprintf(scanReasonReadManifest, err),
			}, nil
		}
	}

	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Package{}, &ScanError{
			Name:   dirName,
			Path:   manifestPath,
			Reason: fmt.Sprintf(scanReasonParseManifest, err),
		}, nil
	}

	if reason := validateManifest(pkgDir, &manifest); reason != "" {
		return Package{}, &ScanError{Name: dirName, Path: manifestPath, Reason: reason}, nil
	}

	// 缺省值按 PACKAGING 第 4 节补齐，后续调用方只需读 Package。
	// timeout_sec 的合法范围已在 validateManifest 校验；0 表示未写，取默认 30s。
	if manifest.TimeoutSec == 0 {
		manifest.TimeoutSec = defaultTimeoutSec
	}
	if manifest.Order == 0 {
		manifest.Order = defaultOrder
	}
	if manifest.AcceptsKind == "" {
		manifest.AcceptsKind = acceptsKindFile
	}

	// capabilities 校验不阻断包：非法项整项丢弃，其余保留（PK-23）。
	capabilities, capabilityErrs := sanitizeCapabilities(manifest.Capabilities, dirName, manifestPath)
	manifest.Capabilities = capabilities

	missing := missingCommands(manifest.Requires)
	return Package{
		Manifest:    manifest,
		Dir:         pkgDir,
		Unavailable: len(missing) > 0,
		Missing:     missing,
	}, nil, capabilityErrs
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
	// accepts 每项必须小写、以 "." 开头、点后有内容（PACKAGING 第 4 节）；
	// 空数组合法（= 不进「扩展…」菜单）。
	for _, accept := range manifest.Accepts {
		if accept == "" || !strings.HasPrefix(accept, ".") || len(accept) < 2 ||
			accept != strings.ToLower(accept) {
			return fmt.Sprintf(scanReasonBadAccept, accept)
		}
	}
	switch manifest.AcceptsKind {
	case "", acceptsKindFile, acceptsKindDir:
	default:
		return fmt.Sprintf(scanReasonBadAcceptsKind, manifest.AcceptsKind)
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
