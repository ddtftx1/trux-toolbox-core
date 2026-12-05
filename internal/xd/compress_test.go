// compress_test.go 覆盖压缩流程：动作选择、源校验、格式可用性、默认输出名、
// 扩展名校验、覆盖确认、真实 zip roundtrip、Ctrl+C/Esc 取消、结果页与错误映射。
package xd

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// enterCompressSource 从首屏动作选择进入压缩源屏。
func enterCompressSource(t *testing.T, m *Model) *Model {
	t.Helper()
	if m.screen == screenAction {
		next, _ := update(t, m, keyDown()) // 第二项「压缩文件」
		m = next
		next, _ = update(t, m, keyEnter())
		m = next
	}
	if m.screen != screenCompressSource {
		t.Fatalf("进入压缩源屏失败，screen=%v", m.screen)
	}
	return m
}

// submitCompressSourcePath 在压缩源输入屏输入路径并提交。
func submitCompressSourcePath(t *testing.T, m *Model, path string) *Model {
	t.Helper()
	m, _ = update(t, m, keyEnter()) // 输入路径…
	m = typeText(t, m, path)
	next, _ := update(t, m, keyEnter())
	return next
}

// selectZipFormat 在格式屏选中 zip（第 0 项）并进入输出屏。
func selectZipFormat(t *testing.T, m *Model) *Model {
	t.Helper()
	if m.screen != screenCompressFormat {
		t.Fatalf("期望格式屏，实际 screen=%v", m.screen)
	}
	m.compressFormatIdx = 0
	next, _ := update(t, m, keyEnter())
	return next
}

// stubCompress 用测试替身替换压缩入口，并在测试结束后还原。
func stubCompress(t *testing.T, fn func(ctx context.Context, sources []string, dst string, opts archive.Options) error) {
	t.Helper()
	old := compressArchive
	compressArchive = fn
	t.Cleanup(func() { compressArchive = old })
}

// TestActionScreenChoosesCompress 验证首屏动作选择「压缩文件」进入压缩源屏。
func TestActionScreenChoosesCompress(t *testing.T) {
	m := newTestModel(t, 40, 12)
	if m.screen != screenAction {
		t.Fatalf("初始 screen = %v，期望动作选择屏", m.screen)
	}
	next, _ := update(t, m, keyDown())
	next, _ = update(t, next, keyEnter())
	if next.screen != screenCompressSource {
		t.Fatalf("选择「压缩文件」后 screen = %v，期望压缩源屏", next.screen)
	}
	// 压缩源屏 Esc 回首屏动作选择。
	next, _ = update(t, next, keyEsc())
	if next.screen != screenAction {
		t.Fatalf("压缩源屏 Esc 后 screen = %v，期望动作选择屏", next.screen)
	}
}

// TestCompressSourceValidation 验证压缩源输入校验：不存在/符号链接/普通文件/目录。
func TestCompressSourceValidation(t *testing.T) {
	newModel := func() *Model {
		m := newTestModel(t, 80, 24)
		return enterCompressSource(t, m)
	}

	// 不存在的路径 → 红字错误，停留输入屏。
	next := submitCompressSourcePath(t, newModel(), "/definitely/not/exists/source")
	if next.screen != screenCompressInput || next.compressSourceErr != errSourceNotExist {
		t.Fatalf("不存在源：screen=%v err=%q", next.screen, next.compressSourceErr)
	}

	// 普通文件 → 进入格式屏。
	dir := t.TempDir()
	filePath := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(filePath, []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	next = submitCompressSourcePath(t, newModel(), filePath)
	if next.screen != screenCompressFormat || next.compressSourceErr != "" {
		t.Fatalf("文件源：screen=%v err=%q", next.screen, next.compressSourceErr)
	}

	// 目录 → 进入格式屏。
	subDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	next = submitCompressSourcePath(t, newModel(), subDir)
	if next.screen != screenCompressFormat {
		t.Fatalf("目录源 screen = %v，期望格式屏", next.screen)
	}

	// 符号链接 → 红字错误。
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filePath, link); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	next = submitCompressSourcePath(t, newModel(), link)
	if next.screen != screenCompressInput || next.compressSourceErr != errSourceSymlink {
		t.Fatalf("符号链接源：screen=%v err=%q", next.screen, next.compressSourceErr)
	}
}

// TestCompressSourcePicker 验证用文件管理器选择压缩源（文件）。
func TestCompressSourcePicker(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(filePath, []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.PickerOptions = files.Options{StartDir: dir}
	m = enterCompressSource(t, m)
	// ↓ 到「用文件管理器选择」。
	m, _ = update(t, m, keyDown())
	m, _ = update(t, m, keyEnter())
	if m.screen != screenPicker || m.picker == nil {
		t.Fatalf("未进入选择模式：screen=%v picker=%v", m.screen, m.picker)
	}
	m, _ = update(t, m, files.SelectedMsg{Path: filePath})
	if m.screen != screenCompressFormat {
		t.Fatalf("选中文件后 screen = %v，期望格式屏", m.screen)
	}
	// 选择取消回到压缩源屏。
	m = enterCompressSource(t, newTestModel(t, 80, 24))
	m, _ = update(t, m, keyDown())
	m, _ = update(t, m, keyEnter())
	m, _ = update(t, m, files.SelectCanceledMsg{})
	if m.screen != screenCompressSource {
		t.Fatalf("选择取消后 screen = %v，期望压缩源屏", m.screen)
	}
}

// TestCompressFormatAvailability 验证格式可用性：zip 恒可用，其余按 LookPath 标记，
// 不可用项 Enter 只提示不执行（rar 带 unrar 只能解压说明）。
func TestCompressFormatAvailability(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(filePath, []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}

	// 所有外部工具缺失：只剩 zip，按 XC-02 跳过格式屏直接进输出屏。
	m := newTestModel(t, 40, 16)
	m.opts.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, filePath)
	if m.screen != screenCompressOutput {
		t.Fatalf("只剩 zip 时应直接进入输出屏，实际 screen = %v", m.screen)
	}
	if !strings.HasSuffix(m.compressOutput.Value(), formatZipExt) {
		t.Fatalf("只剩 zip 时输出默认应为 .zip，实际 %q", m.compressOutput.Value())
	}

	// 仅 tar 可用：显示格式屏，7z/rar 灰显且光标跳过不可用项。
	partial := newTestModel(t, 40, 16)
	partial.opts.LookPath = func(name string) (string, error) {
		if name == toolTarName {
			return "/bin/tar", nil
		}
		return "", os.ErrNotExist
	}
	partial = enterCompressSource(t, partial)
	partial = submitCompressSourcePath(t, partial, filePath)
	if partial.screen != screenCompressFormat {
		t.Fatalf("有 tar 可用时应显示格式屏，实际 screen = %v", partial.screen)
	}
	view := partial.View()
	for _, want := range []string{formatZipLabel, tool7zName, toolTarName, toolRarName, "缺少"} {
		if !strings.Contains(view, want) {
			t.Fatalf("格式屏缺少 %q：\n%s", want, view)
		}
	}
	// 光标跳过不可用的 7z：zip(0) 下移应到 tar(2)。
	partial.compressFormatIdx = 0
	partial, _ = update(t, partial, keyDown())
	if partial.compressFormats[partial.compressFormatIdx].format != archive.TarGz {
		t.Fatalf("下移应跳过不可用 7z 到 tar，实际下标 %d", partial.compressFormatIdx)
	}
	// 7z 不可用：构造 Enter 场景（光标强制到 7z，仍只提示、不执行）。
	partial.compressFormatIdx = 1
	next, _ := update(t, partial, keyEnter())
	if next.screen != screenCompressFormat {
		t.Fatalf("不可用格式 Enter 后 screen = %v，期望停留格式屏", next.screen)
	}
	if !strings.Contains(next.compressNotice, tool7zName) || !strings.Contains(next.compressNotice, pkg7zName) {
		t.Fatalf("不可用提示 = %q，应包含工具与包名", next.compressNotice)
	}
	// rar 不可用时提示包含 unrar 只能解压说明。
	partial.compressFormatIdx = 3
	var rar compressFormat
	for index := range partial.compressFormats {
		if partial.compressFormats[index].rar {
			rar = partial.compressFormats[index]
			partial.compressFormatIdx = index
			break
		}
	}
	next, _ = update(t, partial, keyEnter())
	if !strings.Contains(next.compressNotice, rarCreateHint) {
		t.Fatalf("rar 不可用提示 = %q，应包含 %q", next.compressNotice, rarCreateHint)
	}
	if rar.available {
		t.Fatalf("rar 在工具缺失时应不可用")
	}

	// 所有工具可用：7z 可选并进入输出屏。
	available := newTestModel(t, 40, 16)
	available.opts.LookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	available = enterCompressSource(t, available)
	available = submitCompressSourcePath(t, available, filePath)
	available.compressFormatIdx = 1
	available, _ = update(t, available, keyEnter())
	if available.screen != screenCompressOutput {
		t.Fatalf("可用 7z 选择后 screen = %v，期望输出屏", available.screen)
	}
}

// TestDefaultCompressOutput 验证默认输出名：源名 + 格式扩展名（文件与目录）。
func TestDefaultCompressOutput(t *testing.T) {
	formats := map[string]compressFormat{
		formatZipLabel:   {format: archive.Zip, label: formatZipLabel, ext: formatZipExt},
		format7zLabel:    {format: archive.SevenZ, label: format7zLabel, ext: format7zExt},
		formatTarGzLabel: {format: archive.TarGz, label: formatTarGzLabel, ext: formatTarGzExt},
		formatRarLabel:   {format: archive.Rar, label: formatRarLabel, ext: formatRarExt},
	}
	cases := []struct{ source, label, want string }{
		{"/tmp/dir/a.txt", formatZipLabel, "/tmp/dir/a.txt.zip"},
		{"/tmp/dir/a.txt", format7zLabel, "/tmp/dir/a.txt.7z"},
		{"/tmp/dir/a.txt", formatTarGzLabel, "/tmp/dir/a.txt.tar.gz"},
		{"/tmp/dir/a.txt", formatRarLabel, "/tmp/dir/a.txt.rar"},
		{"/tmp/dir/sub", formatZipLabel, "/tmp/dir/sub.zip"},
		{"/tmp/dir/sub", formatTarGzLabel, "/tmp/dir/sub.tar.gz"},
	}
	for _, tc := range cases {
		if got := defaultCompressOutput(tc.source, formats[tc.label]); got != tc.want {
			t.Errorf("defaultCompressOutput(%q, %s) = %q，期望 %q", tc.source, tc.label, got, tc.want)
		}
	}
}

// TestResolveCompressOutput 验证扩展名自动补/冲突与路径错误。
func TestResolveCompressOutput(t *testing.T) {
	m := newTestModel(t, 80, 24)
	m.compressFormats = []compressFormat{
		{format: archive.Zip, label: formatZipLabel, ext: formatZipExt, available: true},
		{format: archive.SevenZ, label: format7zLabel, ext: format7zExt, available: true},
		{format: archive.TarGz, label: formatTarGzLabel, ext: formatTarGzExt, available: true},
		{format: archive.Rar, label: formatRarLabel, ext: formatRarExt, available: true},
	}
	zipFormat := m.compressFormatFor(archive.Zip)
	tarFormat := m.compressFormatFor(archive.TarGz)

	cases := []struct {
		raw    string
		format compressFormat
		want   string
		notice string
		err    string
	}{
		{"/tmp/a", zipFormat, "/tmp/a.zip", "", ""},
		{"/tmp/a.zip", zipFormat, "/tmp/a.zip", "", ""},
		{"/tmp/a.7z", zipFormat, "/tmp/a.7z", sprintf(compressByExtFormat, format7zExt), ""},
		{"/tmp/a.txt", zipFormat, "", "", errOutputExtUnknown},
		{"/tmp/a", tarFormat, "/tmp/a.tar.gz", "", ""},
		{"/tmp/a.tgz", tarFormat, "/tmp/a.tgz", "", ""},
		{"", zipFormat, "", "", errOutputEmpty},
		{"/tmp/dir/", zipFormat, "", "", errOutputIsDir},
	}
	for _, tc := range cases {
		got, notice, errText := m.resolveCompressOutput(tc.raw, tc.format)
		if got != tc.want || notice != tc.notice || errText != tc.err {
			t.Errorf("resolveCompressOutput(%q) = (%q,%q,%q)，期望 (%q,%q,%q)", tc.raw, got, notice, errText, tc.want, tc.notice, tc.err)
		}
	}
}

// TestCompressOverwriteConfirmDefaultsToCancel 验证输出已存在时默认焦点取消，取消回输出屏。
func TestCompressOverwriteConfirmDefaultsToCancel(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(filePath, []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	output := filepath.Join(dir, "a.txt.zip")
	if err := os.WriteFile(output, []byte("old"), 0o644); err != nil {
		t.Fatalf("写已存在输出失败: %v", err)
	}

	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, filePath)
	m = selectZipFormat(t, m)
	if m.screen != screenCompressOutput {
		t.Fatalf("进入输出屏失败 screen=%v", m.screen)
	}
	if got := m.compressOutput.Value(); got != output {
		t.Fatalf("默认输出 = %q，期望 %q", got, output)
	}
	next, _ := update(t, m, keyEnter())
	if next.screen != screenConfirmOverwrite {
		t.Fatalf("输出已存在后 screen = %v，期望覆盖确认", next.screen)
	}
	if next.confirmFocus != 1 {
		t.Fatalf("覆盖确认默认焦点 = %d，期望 1（取消）", next.confirmFocus)
	}
	// 默认焦点下 Enter = 取消，回输出屏且文件未被改。
	next, _ = update(t, next, keyEnter())
	if next.screen != screenCompressOutput {
		t.Fatalf("取消覆盖后 screen = %v，期望输出屏", next.screen)
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "old" {
		t.Fatalf("取消后输出文件不应变化：data=%q err=%v", data, err)
	}
}

// TestCompressOutputValidation 验证父目录不存在、输出位于源目录内部、输出与源相同。
func TestCompressOutputValidation(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("创建源目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}

	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, sourceDir)
	m = selectZipFormat(t, m)

	// 父目录不存在。
	m.compressOutput = ui.NewInput()
	m.compressOutput.SetValue(filepath.Join(dir, "missing", "out.zip"))
	next, _ := update(t, m, keyEnter())
	if next.screen != screenCompressOutput || next.compressOutputErr != errParentNotExist {
		t.Fatalf("父目录不存在：screen=%v err=%q", next.screen, next.compressOutputErr)
	}

	// 输出位于源目录内部。
	m.compressOutput = ui.NewInput()
	m.compressOutput.SetValue(filepath.Join(sourceDir, "out.zip"))
	next, _ = update(t, m, keyEnter())
	if next.screen != screenCompressOutput || next.compressOutputErr != errOutputInsideSource {
		t.Fatalf("输出在源目录内：screen=%v err=%q", next.screen, next.compressOutputErr)
	}

	// 输出与源相同（源本身是 .zip 文件）。
	zipSource := filepath.Join(dir, "same.zip")
	if err := os.WriteFile(zipSource, []byte("PK"), 0o644); err != nil {
		t.Fatalf("写源 zip 失败: %v", err)
	}
	other := newTestModel(t, 80, 24)
	other = enterCompressSource(t, other)
	other = submitCompressSourcePath(t, other, zipSource)
	other = selectZipFormat(t, other)
	other.compressOutput = ui.NewInput()
	other.compressOutput.SetValue(zipSource)
	next, _ = update(t, other, keyEnter())
	if next.screen != screenCompressOutput || next.compressOutputErr != errOutputIsSource {
		t.Fatalf("输出与源相同：screen=%v err=%q", next.screen, next.compressOutputErr)
	}
}

// TestRealZipCompressRoundtrip 用真实 zip 压缩（archive.Compress）验证产物可被标准库读回。
func TestRealZipCompressRoundtrip(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "payload")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("创建源目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "hello.txt"), []byte("hello, compress"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}

	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, sourceDir)
	m = selectZipFormat(t, m)
	output := m.compressOutput.Value()
	wantOutput := filepath.Join(dir, "payload.zip")
	if output != wantOutput {
		t.Fatalf("默认输出 = %q，期望 %q", output, wantOutput)
	}

	m, cmd := update(t, m, keyEnter())
	if m.screen != screenRunning {
		t.Fatalf("开始压缩后 screen = %v，期望执行屏", m.screen)
	}
	result := drainToResult(t, m, cmd)
	if result.result.status != resultSuccess {
		t.Fatalf("压缩结果 = %v（err=%q），期望成功", result.result.status, result.result.errText)
	}
	if result.resultMode != modeCompress {
		t.Fatalf("结果模式 = %v，期望压缩", result.resultMode)
	}
	if result.result.target != output {
		t.Fatalf("结果输出路径 = %q，期望 %q", result.result.target, output)
	}
	if result.result.size <= 0 {
		t.Fatalf("结果大小 = %d，期望 > 0", result.result.size)
	}
	view := result.View()
	for _, want := range []string{compressSuccessTitle, btnCompressAgain, "大小:", "耗时:"} {
		if !strings.Contains(view, want) {
			t.Fatalf("结果页缺少 %q：\n%s", want, view)
		}
	}

	// 用标准库 zip 读回产物，校验归档内文件内容。
	reader, err := zip.OpenReader(output)
	if err != nil {
		t.Fatalf("打开压缩产物失败: %v", err)
	}
	defer reader.Close()
	found := false
	for _, file := range reader.File {
		if strings.HasSuffix(file.Name, "hello.txt") {
			found = true
			rc, openErr := file.Open()
			if openErr != nil {
				t.Fatalf("打开归档条目失败: %v", openErr)
			}
			content, readErr := io.ReadAll(rc)
			rc.Close()
			if readErr != nil {
				t.Fatalf("读取归档条目失败: %v", readErr)
			}
			if string(content) != "hello, compress" {
				t.Fatalf("归档内容 = %q", string(content))
			}
		}
	}
	if !found {
		t.Fatalf("压缩产物中找不到 hello.txt：%+v", reader.File)
	}
}

// TestCompressCancelWithCtrlC 验证压缩执行中 Ctrl+C：取消 ctx，进入「已中断」结果页。
func TestCompressCancelWithCtrlC(t *testing.T) {
	stubCompress(t, func(ctx context.Context, _ []string, _ string, opts archive.Options) error {
		opts.Progress(0, 0)
		<-ctx.Done()
		return ctx.Err()
	})

	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	m = selectZipFormat(t, m)
	m, cmd := update(t, m, keyEnter())
	if m.screen != screenRunning {
		t.Fatalf("压缩未开始，screen=%v", m.screen)
	}
	m, _ = update(t, m, keyCtrlC())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultInterrupted {
		t.Fatalf("取消结果 status = %v，期望已中断", result.result.status)
	}
	if result.result.errText != compressInterruptedText {
		t.Fatalf("取消文案 = %q，期望 %q", result.result.errText, compressInterruptedText)
	}
	// 非成功结果只保留「返回」按钮。
	view := result.View()
	if strings.Contains(view, btnCompressAgain) {
		t.Fatalf("取消结果页不应出现「再压缩一个」：\n%s", view)
	}
}

// TestCompressCancelWithEsc 验证压缩执行中 Esc 也可取消（任务书要求 Ctrl+C/Esc）。
func TestCompressCancelWithEsc(t *testing.T) {
	stubCompress(t, func(ctx context.Context, _ []string, _ string, _ archive.Options) error {
		<-ctx.Done()
		return ctx.Err()
	})
	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	m = selectZipFormat(t, m)
	m, cmd := update(t, m, keyEnter())
	m, _ = update(t, m, keyEsc())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultInterrupted {
		t.Fatalf("Esc 取消结果 status = %v，期望已中断", result.result.status)
	}
}

// TestCompressResultActions 验证压缩结果页：成功两按钮（返回/再压缩一个），失败只有返回。
func TestCompressResultActions(t *testing.T) {
	success := newTestModel(t, 80, 24)
	success.screen = screenResult
	success.resultMode = modeCompress
	success.result = resultState{status: resultSuccess, target: "/tmp/out.zip", size: 1024}
	// ←→ 到「再压缩一个」→ 压缩源屏。
	success, _ = update(t, success, keyRight())
	success, _ = update(t, success, keyEnter())
	if success.screen != screenCompressSource {
		t.Fatalf("再压缩一个后 screen = %v，期望压缩源屏", success.screen)
	}
	// 默认「返回」→ 主菜单。
	success = newTestModel(t, 80, 24)
	success.screen = screenResult
	success.resultMode = modeCompress
	success.result = resultState{status: resultSuccess, target: "/tmp/out.zip"}
	_, cmd := update(t, success, keyEnter())
	if cmd == nil {
		t.Fatal("返回按钮应返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("返回命令 = %T，期望 ui.BackToMenuMsg", cmd())
	}

	// 失败结果：只有「返回」，Enter → 主菜单。
	failure := newTestModel(t, 80, 24)
	failure.screen = screenResult
	failure.resultMode = modeCompress
	failure.result = resultState{status: resultError, target: "/tmp/out.zip", errText: "boom"}
	if view := failure.View(); strings.Contains(view, btnCompressAgain) {
		t.Fatalf("失败结果页不应出现「再压缩一个」：\n%s", view)
	}
	_, cmd = update(t, failure, keyEnter())
	if cmd == nil {
		t.Fatal("失败结果页返回应返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("失败返回命令 = %T，期望 ui.BackToMenuMsg", cmd())
	}
}

// TestCompressToolMissingDetail 验证缺工具时结果页显示 ErrToolMissing 的 Detail。
func TestCompressToolMissingDetail(t *testing.T) {
	stubCompress(t, func(context.Context, []string, string, archive.Options) error {
		return archive.ErrToolMissing{Tool: toolRarName, Pkg: pkgRarName, Detail: rarCreateHint}
	})
	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	// 直接选 rar 格式（第 3 项），跳过 LookPath 探测：测试注入的压缩替身会返回缺工具。
	m.compressFormats = []compressFormat{{format: archive.Rar, label: formatRarLabel, ext: formatRarExt, tool: toolRarName, pkg: pkgRarName, rar: true, available: true}}
	m.compressFormatIdx = 0
	m, _ = update(t, m, keyEnter())
	m, cmd := update(t, m, keyEnter())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultError {
		t.Fatalf("缺工具结果 status = %v，期望失败", result.result.status)
	}
	for _, want := range []string{toolRarName, pkgRarName, rarCreateHint} {
		if !strings.Contains(result.result.errText, want) {
			t.Fatalf("错误文案缺少 %q：%q", want, result.result.errText)
		}
	}
	if !strings.Contains(result.View(), rarCreateHint) {
		t.Fatalf("结果页应显示 Detail：\n%s", result.View())
	}
}

// TestCompressRunningFits40Columns 验证压缩执行屏/结果屏在 40 列下不折行、不注入控制字符。
func TestCompressRunningFits40Columns(t *testing.T) {
	m := newTestModel(t, 40, 12)
	m.screen = screenRunning
	m.runningMode = modeCompress
	m.targetPath = "/tmp/evil\x1b[2Jname.zip"
	m.logs = []string{"注入日志\x1b[2Jevil", strings.Repeat("y", 90)}
	m.runningDone = 1
	m.runningTotal = 3
	assertViewFits(t, m, 40, 12)
}

// TestCompressSourceTildeExpansion 验证压缩源路径支持 ~ 展开，默认输出落在主目录。
func TestCompressSourceTildeExpansion(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "a.txt")
	if err := os.WriteFile(source, []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	m := New(Options{HomeDir: home})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model := next.(*Model)
	model = enterCompressSource(t, model)
	model = submitCompressSourcePath(t, model, "~/a.txt")
	if model.screen != screenCompressFormat {
		t.Fatalf("~ 源路径提交后 screen = %v，期望格式屏（err=%q）", model.screen, model.compressSourceErr)
	}
	model = selectZipFormat(t, model)
	if want := filepath.Join(home, "a.txt.zip"); model.compressOutput.Value() != want {
		t.Fatalf("默认输出 = %q，期望 %q", model.compressOutput.Value(), want)
	}
}

// TestCompressGenericError 验证普通压缩错误在结果页显示原因，且只有「返回」按钮。
func TestCompressGenericError(t *testing.T) {
	stubCompress(t, func(context.Context, []string, string, archive.Options) error {
		return errors.New("disk full")
	})
	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	m = selectZipFormat(t, m)
	m, cmd := update(t, m, keyEnter())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultError {
		t.Fatalf("结果 status = %v，期望失败", result.result.status)
	}
	if result.result.errText != "disk full" {
		t.Fatalf("错误文案 = %q，期望 disk full", result.result.errText)
	}
	view := result.View()
	if !strings.Contains(view, compressErrorTitle) {
		t.Fatalf("结果页缺少失败标题：\n%s", view)
	}
	if strings.Contains(view, btnCompressAgain) {
		t.Fatalf("失败结果页不应出现「再压缩一个」：\n%s", view)
	}
}

// TestCompressProgressAndLogEvents 验证 archive.Compress 的 Progress/Log 回调接入执行屏。
func TestCompressProgressAndLogEvents(t *testing.T) {
	stubCompress(t, func(_ context.Context, _ []string, _ string, opts archive.Options) error {
		opts.Progress(1, 2)
		opts.Log("压缩日志：a.txt")
		return nil
	})
	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	m = selectZipFormat(t, m)
	m, cmd := update(t, m, keyEnter())

	sawProgress := false
	sawLog := false
	for step := 0; step < 20 && m.screen != screenResult; step++ {
		if cmd == nil {
			t.Fatalf("压缩事件中断（screen=%v）", m.screen)
		}
		msg := cmd()
		if msg == nil {
			t.Fatalf("压缩事件通道提前关闭")
		}
		next, nextCmd := update(t, m, msg)
		m, cmd = next, nextCmd
		if m.runningTotal == 2 {
			sawProgress = true
		}
		if strings.Contains(strings.Join(m.logs, "\n"), "压缩日志：a.txt") {
			sawLog = true
		}
	}
	if m.screen != screenResult {
		t.Fatalf("未到达结果页，screen=%v", m.screen)
	}
	if !sawProgress {
		t.Error("未收到压缩进度事件（runningTotal 未变为 2）")
	}
	if !sawLog {
		t.Error("未收到压缩日志事件")
	}
}
