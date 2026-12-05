// vfs_fake_test.go 提供内存版 vfs.FS，并覆盖 M9 的文件系统接入：
// 路径分发、位置屏「本地存储」、FM-18 灰显、跨类型复制/剪切与 SAF 解压最小路径。
package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// fakeFS 是内存文件系统：同时用于模拟 SAF 与「非 OS 能力集」。
type fakeFS struct {
	mu      sync.Mutex
	scheme  vfs.Scheme
	caps    vfs.Capability
	dirs    map[string][]vfs.Entry
	files   map[string][]byte
	removed []string
}

// newFakeSAF 创建模拟 SAF 的假文件系统（无预览/重命名/权限）。
func newFakeSAF() *fakeFS {
	fake := &fakeFS{
		scheme: vfs.SchemeSAF,
		caps:   vfs.Capability{},
		dirs:   make(map[string][]vfs.Entry),
		files:  make(map[string][]byte),
	}
	fake.dirs[vfs.SAFRoot] = nil
	return fake
}

// Scheme 实现 vfs.FS。
func (f *fakeFS) Scheme() vfs.Scheme { return f.scheme }

// Capabilities 实现 vfs.FS。
func (f *fakeFS) Capabilities() vfs.Capability { return f.caps }

// notFoundError 模拟 SAF 附加包「找不到」但不包装 fs.ErrNotExist 的错误。
func (f *fakeFS) notFound(path string) error {
	return errors.New("本地存储中找不到: " + path)
}

// List 实现 vfs.FS。
func (f *fakeFS) List(_ context.Context, path string) ([]vfs.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entries, ok := f.dirs[path]
	if !ok {
		return nil, f.notFound(path)
	}
	result := make([]vfs.Entry, 0, len(entries))
	for _, entry := range entries {
		child := joinFSPath(path, entry.Name)
		if data, exists := f.files[child]; exists {
			entry.Dir = false
			entry.Size = int64(len(data))
			entry.Mode = 0o644
			entry.ModTime = time.Unix(1700000000, 0)
		} else if _, isDir := f.dirs[child]; isDir {
			entry.Dir = true
			entry.Size = -1
			entry.Mode = os.ModeDir | 0o755
			entry.ModTime = time.Unix(1700000000, 0)
		}
		result = append(result, entry)
	}
	return result, nil
}

// Stat 实现 vfs.FS。
func (f *fakeFS) Stat(_ context.Context, path string) (vfs.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statLocked(path)
}

// statLocked 无锁版 Stat。
func (f *fakeFS) statLocked(path string) (vfs.Entry, error) {
	if _, ok := f.dirs[path]; ok {
		return vfs.Entry{Name: filepath.Base(path), Dir: true, Size: -1, Mode: os.ModeDir | 0o755, ModTime: time.Unix(1700000000, 0)}, nil
	}
	if data, ok := f.files[path]; ok {
		return vfs.Entry{Name: filepath.Base(path), Size: int64(len(data)), Mode: 0o644, ModTime: time.Unix(1700000000, 0)}, nil
	}
	return vfs.Entry{}, f.notFound(path)
}

// ReadFile 实现 vfs.FS。
func (f *fakeFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
	reader, err := f.OpenRead(ctx, path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

// OpenRead 实现 vfs.FS。
func (f *fakeFS) OpenRead(_ context.Context, path string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.files[path]
	if !ok {
		return nil, f.notFound(path)
	}
	return io.NopCloser(bytes.NewReader(append([]byte(nil), data...))), nil
}

// WriteFile 实现 vfs.FS。
func (f *fakeFS) WriteFile(_ context.Context, path string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureParentsLocked(path)
	f.files[path] = append([]byte(nil), data...)
	return nil
}

// Create 实现 vfs.FS；Close 时写入内容。
func (f *fakeFS) Create(_ context.Context, path string) (io.WriteCloser, error) {
	f.mu.Lock()
	f.ensureParentsLocked(path)
	f.mu.Unlock()
	return &fakeWriteCloser{fs: f, path: path}, nil
}

// Mkdir 实现 vfs.FS。
func (f *fakeFS) Mkdir(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureParentsLocked(path)
	if _, ok := f.dirs[path]; !ok {
		f.dirs[path] = nil
	}
	return nil
}

// Remove 实现 vfs.FS。
func (f *fakeFS) Remove(_ context.Context, path string, recursive bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, path)
	if _, ok := f.files[path]; ok {
		delete(f.files, path)
		return nil
	}
	if _, ok := f.dirs[path]; ok {
		if !recursive {
			if len(f.dirs[path]) > 0 {
				return errors.New("目录非空")
			}
		}
		for child := range f.files {
			if strings.HasPrefix(child, strings.TrimSuffix(path, "/")+"/") {
				delete(f.files, child)
			}
		}
		for child := range f.dirs {
			if strings.HasPrefix(child, strings.TrimSuffix(path, "/")+"/") {
				delete(f.dirs, child)
			}
		}
		delete(f.dirs, path)
		return nil
	}
	return nil
}

// ensureParentsLocked 确保父目录存在，并把新建条目挂到父目录列表中。
func (f *fakeFS) ensureParentsLocked(path string) {
	parent := parentFSPath(path)
	if parent == path {
		return
	}
	f.ensureDirLocked(parent)
	name := filepath.Base(path)
	entries := f.dirs[parent]
	for _, entry := range entries {
		if entry.Name == name {
			return
		}
	}
	entry := vfs.Entry{Name: name}
	if _, ok := f.dirs[path]; ok {
		entry.Dir = true
	}
	f.dirs[parent] = append(entries, entry)
}

// ensureDirLocked 递归确保目录存在。
func (f *fakeFS) ensureDirLocked(path string) {
	if _, ok := f.dirs[path]; ok {
		return
	}
	parent := parentFSPath(path)
	if parent != path {
		f.ensureDirLocked(parent)
	}
	f.dirs[path] = append([]vfs.Entry(nil), f.dirs[path]...)
	if parent != path {
		name := filepath.Base(path)
		found := false
		for _, entry := range f.dirs[parent] {
			if entry.Name == name {
				found = true
				break
			}
		}
		if !found {
			f.dirs[parent] = append(f.dirs[parent], vfs.Entry{Name: name, Dir: true})
		}
	}
}

// addDir 添加目录及其条目。
func (f *fakeFS) addDir(path string, names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureDirLocked(path)
	for _, name := range names {
		child := joinFSPath(path, name)
		if strings.HasSuffix(name, "/") {
			f.ensureDirLocked(strings.TrimSuffix(child, "/"))
			continue
		}
		if _, ok := f.files[child]; !ok {
			f.files[child] = []byte(name)
		}
		f.dirs[path] = append(f.dirs[path], vfs.Entry{
			Name: name, Size: int64(len(f.files[child])), Mode: 0o644, ModTime: time.Unix(1700000000, 0),
		})
	}
}

// fakeWriteCloser 是 fakeFS.Create 的写入端。
type fakeWriteCloser struct {
	fs     *fakeFS
	path   string
	buffer bytes.Buffer
	closed bool
}

// Write 实现 io.Writer。
func (w *fakeWriteCloser) Write(data []byte) (int, error) {
	if w.closed {
		return 0, errors.New("写入已关闭的文件")
	}
	return w.buffer.Write(data)
}

// Close 提交内容。
func (w *fakeWriteCloser) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	w.fs.mu.Lock()
	defer w.fs.mu.Unlock()
	w.fs.files[w.path] = append([]byte(nil), w.buffer.Bytes()...)
	return nil
}

// testStoragePkg 构造一个可用的 storage 能力包。
func testStoragePkg() packs.Package {
	return packs.Package{Manifest: packs.Manifest{
		Name:         "storage-pack",
		Display:      "本地存储",
		Capabilities: []packs.Capability{{Kind: "storage"}},
	}}
}

// newSAFModel 构造带假 SAF 的模型，并进入 saf:/ 根。
func newSAFModel(t *testing.T, fake *fakeFS) *Model {
	t.Helper()
	root := t.TempDir()
	model := New(Options{
		StartDir:     root,
		StoragePacks: []packs.Package{testStoragePkg()},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	model.safFS = fake
	model.safOK = true
	model.enterDir(vfs.SAFRoot)
	if model.dir != vfs.SAFRoot {
		t.Fatalf("应进入 saf:/ 根，dir=%q", model.dir)
	}
	return model
}

// menuLabels 返回操作菜单全部标签。
func menuLabels(model *Model) []string {
	labels := make([]string, 0, 12)
	for _, cell := range model.menu.cells() {
		labels = append(labels, cell.item.label)
	}
	return labels
}

// TestFSDispatch 验证路径分发：本地→OSFS，saf:/→SAFFS，无 storage 包时不可用（V-01/V-02）。
func TestFSDispatch(t *testing.T) {
	root := t.TempDir()
	model := newTestModel(t, root)
	fsys, err := model.fsForPath(filepath.Join(root, "a.txt"))
	if err != nil || fsys.Scheme() != vfs.SchemeOS {
		t.Fatalf("本地路径应分发到 OSFS，err=%v scheme=%v", err, fsys)
	}
	if _, err := model.fsForPath(vfs.SAFRoot + "Download"); !errors.Is(err, vfs.ErrUnavailable) {
		t.Fatalf("无 storage 包时 saf:/ 应不可用，err=%v", err)
	}

	withStorage := New(Options{
		StartDir:     root,
		StoragePacks: []packs.Package{testStoragePkg()},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	fake := newFakeSAF()
	withStorage.safFS = fake
	withStorage.safOK = true
	got, err := withStorage.fsForPath(vfs.SAFRoot + "Download")
	if err != nil || got != fake {
		t.Fatalf("有 storage 包时 saf:/ 应使用 SAFFS，err=%v", err)
	}
}

// TestStoragePackAutoSAF 验证 New 会根据 StoragePacks 准备 SAFFS 能力。
func TestStoragePackAutoSAF(t *testing.T) {
	model := New(Options{
		StartDir:     t.TempDir(),
		StoragePacks: []packs.Package{testStoragePkg()},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	if !model.safAvailable() {
		t.Fatalf("有 storage 包时 SAF 应可用")
	}
	without := newTestModel(t, t.TempDir())
	if without.safAvailable() {
		t.Fatalf("无 storage 包时 SAF 不可用")
	}
}

// TestStorageProviderFiltersCapability 验证 StoragePacks 里只有 storage 能力包才启用 SAF。
func TestStorageProviderFiltersCapability(t *testing.T) {
	plain := packs.Package{Manifest: packs.Manifest{Name: "plain-pack", Display: "普通包"}}
	model := New(Options{
		StartDir:     t.TempDir(),
		StoragePacks: []packs.Package{plain},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	if model.safAvailable() {
		t.Fatalf("普通包不应启用 SAF")
	}
	model.openLocation()
	for _, item := range model.location.items {
		if item.label == locLocalLabel {
			t.Fatalf("没有 storage 能力包时不应出现「本地存储」")
		}
	}
}

// TestStartDirSAFDispatch 验证 StartDir 为 saf:/ 时直接分发到 SAFFS（V-01）。
func TestStartDirSAFDispatch(t *testing.T) {
	model := New(Options{
		StartDir:     vfs.SAFRoot + "Download",
		StoragePacks: []packs.Package{testStoragePkg()},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	if model.dir != vfs.SAFRoot+"Download" {
		t.Fatalf("SAF 起始目录被改写: %q", model.dir)
	}
	if model.fs == nil || model.fs.Scheme() != vfs.SchemeSAF {
		t.Fatalf("saf:/ 起始目录应分发到 SAFFS")
	}
	if !strings.Contains(model.notice, "本地存储") {
		t.Fatalf("SAF 提供者不可用时应提示原因，notice=%q", model.notice)
	}
}

// TestSubmitPathSAF 验证位置屏「输入路径」接受 saf:/ 且不被 ~ 展开破坏（V-01）。
func TestSubmitPathSAF(t *testing.T) {
	if got := expandHome(vfs.SAFRoot+"Download", "/home/u"); got != vfs.SAFRoot+"Download" {
		t.Fatalf("expandHome 不应改写 SAF 路径: %q", got)
	}
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "Download/")
	model := newSAFModel(t, fake)
	model.modal = &modalState{kind: modalInput}
	model.submitPath(vfs.SAFRoot + "Download")
	if model.dir != vfs.SAFRoot+"Download" {
		t.Fatalf("输入 SAF 路径后 dir = %q", model.dir)
	}
	if model.modal != nil {
		t.Fatalf("输入合法 SAF 路径后应关闭输入框")
	}
}

// TestLocationLocalStorage 验证位置屏「本地存储」的条件显示与进入/返回（FM-11/V-05）。
func TestLocationLocalStorage(t *testing.T) {
	without := newTestModel(t, t.TempDir())
	without.openLocation()
	if got := len(without.location.items); got != 5 {
		t.Fatalf("无 storage 包时位置项数 = %d, want 5", got)
	}
	for _, item := range without.location.items {
		if item.label == locLocalLabel {
			t.Fatalf("无 storage 包时不应出现「本地存储」")
		}
	}

	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "Download/")
	model := newSAFModel(t, fake)
	// 回到位置屏检查条目顺序：dcim 之后、输入路径之前。
	model.openLocation()
	items := model.location.items
	if len(items) != 6 {
		t.Fatalf("有 storage 包时位置项数 = %d, want 6", len(items))
	}
	if items[4].label != locLocalLabel || items[4].path != vfs.SAFRoot {
		t.Fatalf("本地存储项位置/路径错误: %+v", items[4])
	}
	if items[5].label != locInputLabel {
		t.Fatalf("输入路径应排在本地存储之后: %+v", items[5])
	}
	// 选中「本地存储」进入 saf:/。
	model.location.cursor = 4
	update(model, keyEnter)
	if model.dir != vfs.SAFRoot || model.fs != fake {
		t.Fatalf("选中本地存储应进入 saf:/，dir=%q", model.dir)
	}
	// V-05：saf:/ 根 Esc 返回位置屏（不是本地父目录）。
	update(model, keyEsc)
	if model.screen != screenLocation || model.location == nil {
		t.Fatalf("saf:/ 根 Esc 应回位置屏，screen=%v", model.screen)
	}
}

// TestLocationLocalStorageUnavailable 验证 storage 包 requires 缺失时本地存储灰显。
func TestLocationLocalStorageUnavailable(t *testing.T) {
	pkg := testStoragePkg()
	pkg.Unavailable = true
	pkg.Missing = []string{"termux-api"}
	model := New(Options{
		StartDir:     t.TempDir(),
		StoragePacks: []packs.Package{pkg},
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	model.openLocation()
	var local *locItem
	for index := range model.location.items {
		if model.location.items[index].label == locLocalLabel {
			local = &model.location.items[index]
		}
	}
	if local == nil || local.available {
		t.Fatalf("requires 缺失时应灰显本地存储: %+v", local)
	}
	model.location.cursor = 4
	update(model, keyEnter)
	if model.screen != screenLocation {
		t.Fatalf("不可用本地存储 Enter 不应跳转")
	}
	if model.location.notice == "" {
		t.Fatalf("不可用本地存储 Enter 应提示原因")
	}
}

// TestSAFMenuGray 验证 FM-18：SAF 下「打开（预览）」「重命名」灰显并显示原因。
func TestSAFMenuGray(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "sub/", "a.txt")
	model := newSAFModel(t, fake)
	model.cursor = 2 // 目录在前、文件在后
	if entry, ok := model.currentEntry(); !ok || entry.IsDir {
		t.Fatalf("光标应落在文件上，实际 %+v", entry)
	}
	openActionMenuFor(t, model)
	labels := strings.Join(menuLabels(model), "\n")
	for _, want := range []string{"* " + safReasonPreview, "* " + safReasonRename} {
		if !strings.Contains(labels, want) {
			t.Fatalf("SAF 菜单应包含灰显项 %q，实际:\n%s", want, labels)
		}
	}
	// 不可用「打开」项 Enter 只提示原因，不打开文件。
	cell, ok := findMenuCell(model, actionOpen)
	if !ok {
		t.Fatalf("菜单应有打开项")
	}
	if !cell.item.disabled {
		t.Fatalf("SAF 文件打开项应标记 disabled")
	}
	model.menu.setFlatIndex(cell.flat)
	update(model, keyEnter)
	if model.screen != screenList || model.detail != nil {
		t.Fatalf("灰显项 Enter 不应打开文件")
	}
	if !strings.Contains(model.notice, safReasonPreview) {
		t.Fatalf("灰显项 Enter 应提示原因，notice=%q", model.notice)
	}
}

// TestSAFMenuArchiveOpenAllowed 验证 SAF 下归档「打开」仍允许解压（FM-18）。
func TestSAFMenuArchiveOpenAllowed(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "demo.zip")
	model := newSAFModel(t, fake)
	model.cursor = 1
	openActionMenuFor(t, model)
	cell, ok := findMenuCell(model, actionOpen)
	if !ok {
		t.Fatalf("菜单应有打开项")
	}
	if cell.item.disabled || strings.Contains(cell.item.label, safReasonPreview) {
		t.Fatalf("SAF 归档打开项不应灰显: %+v", cell.item)
	}
}

// TestSAFDetailGray 验证详情页 SAF 字段显示 —、重命名按钮灰显（FM-18）。
func TestSAFDetailGray(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "a.txt")
	model := newSAFModel(t, fake)
	model.cursor = 1
	model.openDetail()
	if model.detail == nil {
		t.Fatalf("应打开详情页")
	}
	joined := rowsJoined(model.detailRows(100, 18))
	for _, want := range []string{safFieldDash, safReasonOwner, safReasonMode, safReasonTime, "* " + safReasonRename} {
		if !strings.Contains(joined, want) {
			t.Fatalf("SAF 详情缺少 %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "0:0") {
		t.Fatalf("SAF 详情不应显示 uid:gid: %s", joined)
	}
	// 重命名按钮 Enter 只提示原因。
	model.detail.focus = detailButtonFocus
	model.detail.button = detailBtnRename
	update(model, keyEnter)
	if model.modal != nil {
		t.Fatalf("SAF 重命名不应打开输入框")
	}
	if !strings.Contains(model.detail.notice, safReasonRename) {
		t.Fatalf("SAF 重命名应提示原因，notice=%q", model.detail.notice)
	}
}

// TestSAFToOSCopy 验证 SAF→本地跨类型粘贴使用 fs.ReadFile/WriteFile。
func TestSAFToOSCopy(t *testing.T) {
	root := t.TempDir()
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "a.txt")
	fake.files[vfs.SAFRoot+"a.txt"] = []byte("saf-content")
	model := newTestModel(t, root)
	model.safFS = fake
	model.safOK = true
	model.clipboard = &clipboard{paths: []string{vfs.SAFRoot + "a.txt"}}
	drain(t, model, update(model, tea.KeyMsg{Type: tea.KeyCtrlV}))
	data, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(data) != "saf-content" {
		t.Fatalf("SAF→本地复制失败: %v data=%q", err, string(data))
	}
}

// TestOSToSAFCopy 验证本地→SAF 跨类型粘贴写入 SAF 文件系统。
func TestOSToSAFCopy(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "note.txt")
	if err := os.WriteFile(src, []byte("local-content"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	fake := newFakeSAF()
	model := newSAFModel(t, fake)
	model.clipboard = &clipboard{paths: []string{src}}
	drain(t, model, update(model, tea.KeyMsg{Type: tea.KeyCtrlV}))
	data, ok := fake.files[vfs.SAFRoot+"note.txt"]
	if !ok || string(data) != "local-content" {
		t.Fatalf("本地→SAF 复制失败: ok=%v data=%q", ok, string(data))
	}
}

// TestSAFCutRemovesSource 验证 SAF 剪切为复制+删除源（FM-18）。
func TestSAFCutRemovesSource(t *testing.T) {
	root := t.TempDir()
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "a.txt")
	fake.files[vfs.SAFRoot+"a.txt"] = []byte("cut-me")
	model := newTestModel(t, root)
	model.safFS = fake
	model.safOK = true
	model.clipboard = &clipboard{paths: []string{vfs.SAFRoot + "a.txt"}, cut: true}
	drain(t, model, update(model, tea.KeyMsg{Type: tea.KeyCtrlV}))
	data, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(data) != "cut-me" {
		t.Fatalf("SAF 剪切目标内容错误: %v data=%q", err, string(data))
	}
	if _, ok := fake.files[vfs.SAFRoot+"a.txt"]; ok {
		t.Fatalf("SAF 剪切后源文件应被删除")
	}
}

// TestOSToSAFCut 验证本地→SAF 剪切走复制+删除源（跨类型不能用 rename）。
func TestOSToSAFCut(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "cut.txt")
	if err := os.WriteFile(src, []byte("cut-local"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	fake := newFakeSAF()
	model := newSAFModel(t, fake)
	model.clipboard = &clipboard{paths: []string{src}, cut: true}
	drain(t, model, update(model, tea.KeyMsg{Type: tea.KeyCtrlV}))
	data, ok := fake.files[vfs.SAFRoot+"cut.txt"]
	if !ok || string(data) != "cut-local" {
		t.Fatalf("本地→SAF 剪切失败: ok=%v data=%q notice=%q", ok, string(data), model.notice)
	}
	if _, statErr := os.Lstat(src); !os.IsNotExist(statErr) {
		t.Fatalf("本地→SAF 剪切后源文件应删除，statErr=%v", statErr)
	}
}

// TestSAFExtractToLocal 验证 SAF 归档先转 $TMPDIR 再解压的最小路径（FM-18/V-10）。
func TestSAFExtractToLocal(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "demo.zip")
	createTestZip(t, zipPath, []struct{ name, content string }{{"a.txt", "hello"}})
	zipBytes, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("读取 zip 失败: %v", err)
	}
	root := t.TempDir()
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "demo.zip")
	fake.files[vfs.SAFRoot+"demo.zip"] = zipBytes
	model := newTestModel(t, root)
	model.safFS = fake
	model.safOK = true
	cmd := model.startExtract(vfs.SAFRoot + "demo.zip")
	drain(t, model, cmd)
	data, readErr := os.ReadFile(filepath.Join(root, "a.txt"))
	if readErr != nil || string(data) != "hello" {
		t.Fatalf("SAF 归档解压到本机失败: %v data=%q notice=%q", readErr, string(data), model.notice)
	}
}

// TestSAFExtractToSAF 验证目标为 SAF 时先解到 $TMPDIR 再逐文件写回（FM-18/V-10）。
func TestSAFExtractToSAF(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "demo.zip")
	createTestZip(t, zipPath, []struct{ name, content string }{{"a.txt", "hello"}})
	fake := newFakeSAF()
	model := newSAFModel(t, fake)
	cmd := model.startExtract(zipPath)
	drain(t, model, cmd)
	data, ok := fake.files[vfs.SAFRoot+"a.txt"]
	if !ok || string(data) != "hello" {
		t.Fatalf("本地→SAF 解压回写失败: ok=%v data=%q notice=%q", ok, string(data), model.notice)
	}
}

// TestSAFToSAFCopy 验证 SAF→SAF 复制先读临时再写（FM-18 族内复制）。
func TestSAFToSAFCopy(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "src/")
	fake.addDir(vfs.SAFRoot+"src", "a.txt")
	fake.files[vfs.SAFRoot+"src/a.txt"] = []byte("zz")
	model := newSAFModel(t, fake)
	model.clipboard = &clipboard{paths: []string{vfs.SAFRoot + "src/a.txt"}}
	drain(t, model, update(model, tea.KeyMsg{Type: tea.KeyCtrlV}))
	data, ok := fake.files[vfs.SAFRoot+"a.txt"]
	if !ok || string(data) != "zz" {
		t.Fatalf("SAF→SAF 复制失败: ok=%v data=%q notice=%q", ok, string(data), model.notice)
	}
}

// TestSAFScanAndHash 验证 SAF 目录扫描/计数/SHA 均走 vfs.FS（V-03/V-10）。
func TestSAFScanAndHash(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "sub/", "a.txt")
	fake.addDir(vfs.SAFRoot+"sub", "b.txt")
	fake.files[vfs.SAFRoot+"a.txt"] = []byte("12345")
	fake.files[vfs.SAFRoot+"sub/b.txt"] = []byte("123")
	progress, err := scanDirFS(context.Background(), fake, vfs.SAFRoot, nil)
	if err != nil {
		t.Fatalf("SAF 扫描失败: %v", err)
	}
	if progress.Count != 3 || progress.Bytes != 8 {
		t.Fatalf("SAF 扫描 = %+v, want count=3 bytes=8", progress)
	}
	count, err := countEntriesFS(context.Background(), fake, vfs.SAFRoot, nil)
	if err != nil || count != 3 {
		t.Fatalf("SAF 计数 = %d err=%v, want 3", count, err)
	}
	sum, err := hashFileSHA256FS(context.Background(), fake, vfs.SAFRoot+"a.txt", nil)
	if err != nil || len(sum) != 64 {
		t.Fatalf("SAF SHA 失败: %v sum=%q", err, sum)
	}
}

// TestSAFNewAndDelete 验证 SAF 新建/删除通过 vfs.FS。
func TestSAFNewAndDelete(t *testing.T) {
	fake := newFakeSAF()
	model := newSAFModel(t, fake)
	if err := CreateEntryFS(context.Background(), model.fs, model.dir, "newdir", true); err != nil {
		t.Fatalf("SAF 新建目录失败: %v", err)
	}
	if _, ok := fake.dirs[vfs.SAFRoot+"newdir"]; !ok {
		t.Fatalf("SAF 新目录未创建")
	}
	if err := RemovePathFS(context.Background(), model.fs, vfs.SAFRoot+"newdir", nil); err != nil {
		t.Fatalf("SAF 删除失败: %v", err)
	}
	if _, ok := fake.dirs[vfs.SAFRoot+"newdir"]; ok {
		t.Fatalf("SAF 目录应被删除")
	}
}

// TestSAFRenameUnsupported 验证 SAF 重命名返回不可用（FM-18）。
func TestSAFRenameUnsupported(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "a.txt")
	if _, err := RenameEntryFS(context.Background(), fake, vfs.SAFRoot+"a.txt", "b.txt"); !errors.Is(err, errRenameUnsupported) {
		t.Fatalf("SAF 重命名 err = %v, want errRenameUnsupported", err)
	}
}

// TestSAFRootEscBackToLocation 验证 V-05：saf:/ 根 Esc 回位置屏而非主菜单。
func TestSAFRootEscBackToLocation(t *testing.T) {
	fake := newFakeSAF()
	model := newSAFModel(t, fake)
	update(model, keyEsc)
	if model.screen != screenLocation {
		t.Fatalf("saf:/ 根 Esc 应回位置屏，screen=%v", model.screen)
	}
}

// TestSAFViewDimensions 验证 SAF 列表/详情在窄屏下不越界（U-03/U-10）。
func TestSAFViewDimensions(t *testing.T) {
	fake := newFakeSAF()
	fake.addDir(vfs.SAFRoot, "一个很长名字的目录/", "一个很长名字的文件.txt")
	model := newSAFModel(t, fake)
	for _, size := range [][2]int{{20, 6}, {40, 12}, {80, 20}} {
		assertViewSize(t, model, size[0], size[1])
	}
	model.cursor = 1
	model.openDetail()
	for _, size := range [][2]int{{20, 6}, {40, 12}, {80, 20}} {
		assertViewSize(t, model, size[0], size[1])
	}
}
