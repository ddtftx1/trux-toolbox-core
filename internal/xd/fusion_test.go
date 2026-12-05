// fusion_test.go 覆盖 M8 融合扩展格式：格式表叠加、扩展名分派（最长后缀/内置优先）、
// 附加包 pack/unpack 的 argv/context/结果/失败、AR-09 文案与 40 列宽度。
package xd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// archiveCapability 构造一条 archive 能力声明。
func archiveCapability(ops []string, formats ...string) packs.Capability {
	return packs.Capability{Kind: "archive", Ops: ops, Formats: formats}
}

// writePackEntry 在 dir/bin/<name> 写可执行 shell 脚本。
func writePackEntry(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, "bin", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建附加包 bin 目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("写附加包入口失败: %v", err)
	}
}

// shellQuote 用单引号安全包裹路径（测试临时路径不含单引号）。
func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// successPackScript 生成「记录 stdin 请求到 capture 并输出成功结果行」的脚本。
func successPackScript(capture string) string {
	return "read -r req\nprintf '%s\\n' \"$req\" > " + shellQuote(capture) +
		"\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'"
}

// failurePackScript 生成输出 ok=false 结果行的脚本。
func failurePackScript(message string) string {
	return "read -r req\nprintf '{\"schema\":1,\"ok\":false,\"exit\":2,\"error\":\"" + message + "\"}\\n'"
}

// makeArchivePack 构造一个声明 archive 能力、入口为可执行脚本的附加包。
func makeArchivePack(t *testing.T, dir, name, entry, script string, caps ...packs.Capability) packs.Package {
	t.Helper()
	writePackEntry(t, dir, entry, script)
	return packs.Package{
		Manifest: packs.Manifest{
			Schema:       1,
			Name:         name,
			Display:      name,
			Version:      "0.1.0",
			Entry:        filepath.ToSlash(filepath.Join("bin", entry)),
			Capabilities: caps,
		},
		Dir: dir,
	}
}

// capturedRequest 是 fake 入口脚本落盘的请求行。
type capturedRequest struct {
	Argv    []string `json:"argv"`
	Context struct {
		Source   string   `json:"source"`
		Action   string   `json:"action"`
		Selected []string `json:"selected"`
	} `json:"context"`
}

// readCaptured 读取并解析 fake 入口脚本记录的请求。
func readCaptured(t *testing.T, path string) capturedRequest {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取附加包请求记录失败: %v", err)
	}
	var request capturedRequest
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &request); err != nil {
		t.Fatalf("解析附加包请求失败: %v（原文 %q）", err, string(data))
	}
	return request
}

// providerFormatIndex 返回压缩格式屏中指定 provider 扩展名的下标。
func providerFormatIndex(t *testing.T, m *Model, ext string) int {
	t.Helper()
	for index, format := range m.compressFormats {
		if format.provider && format.ext == ext {
			return index
		}
	}
	t.Fatalf("格式屏找不到 provider 扩展名 %q：%+v", ext, m.compressFormats)
	return -1
}

// TestBuiltinCompressFormatsWithoutPacks 无附加包时压缩格式屏与内置表逐项一致（3 项）。
func TestBuiltinCompressFormatsWithoutPacks(t *testing.T) {
	m := newTestModel(t, 80, 24)
	formats := m.buildCompressFormats()
	builtin := archive.BuiltinFormats(archive.FormatOpPack)
	if len(formats) != len(builtin) {
		t.Fatalf("无包时压缩格式数 = %d，期望 %d（内置表）", len(formats), len(builtin))
	}
	for index, spec := range builtin {
		got := formats[index]
		if got.provider {
			t.Fatalf("第 %d 项不应是 provider: %+v", index, got)
		}
		if got.label != spec.Name || got.ext != spec.Exts[0] {
			t.Fatalf("第 %d 项 = (%q,%q)，期望 (%q,%q)", index, got.label, got.ext, spec.Name, spec.Exts[0])
		}
		if got.format != formatForSpecName(spec.Name) {
			t.Fatalf("第 %d 项 archive.Format 映射错误: %v", index, got.format)
		}
	}

	m.enterCompressFormat()
	view := m.View()
	for _, spec := range builtin {
		if !strings.Contains(view, spec.Name) {
			t.Fatalf("格式屏缺少内置格式 %q：\n%s", spec.Name, view)
		}
	}
	if strings.Contains(view, ".tar.zst") {
		t.Fatalf("无附加包时不应出现扩展格式：\n%s", view)
	}
	// 没有任何归档能力包时显示灰字提示。
	if !strings.Contains(view, archivePacksHint) {
		t.Fatalf("无归档能力包时应显示灰字提示 %q：\n%s", archivePacksHint, view)
	}
}

// TestProviderFormatsAppended 装包后 provider 格式追加在内置格式之后且始终可用。
func TestProviderFormatsAppended(t *testing.T) {
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"pack", "unpack"}, ".tar.zst"),
	)
	pkg.Unavailable = true // 即使 requires 缺失/包不可用，provider 项仍始终可用
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	formats := m.buildCompressFormats()
	builtinCount := len(archive.BuiltinFormats(archive.FormatOpPack))
	if len(formats) != builtinCount+1 {
		t.Fatalf("装包后格式数 = %d，期望 %d", len(formats), builtinCount+1)
	}
	provider := formats[builtinCount]
	if !provider.provider || provider.owner != "zstpack" || provider.ext != ".tar.zst" {
		t.Fatalf("provider 项 = %+v", provider)
	}
	if !provider.available {
		t.Fatal("provider 格式应始终可用（不灰显）")
	}
	m.enterCompressFormat()
	view := m.View()
	if !strings.Contains(view, ".tar.zst") {
		t.Fatalf("格式屏缺少附加包格式：\n%s", view)
	}
	// 已有归档能力包时不再显示「需安装附加包」灰字。
	if strings.Contains(view, archivePacksHint) {
		t.Fatalf("已有归档能力包时不应显示灰字：\n%s", view)
	}
}

// TestDetectSpecsLongestSuffix 最长后缀优先：.tar.zst 优先于 .zst；内置 zip 仍归内置。
func TestDetectSpecsLongestSuffix(t *testing.T) {
	dir := t.TempDir()
	pkgZst := makeArchivePack(t, filepath.Join(dir, "zst"), "zst", "entry",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"pack", "unpack"}, ".zst"),
	)
	pkgTarZst := makeArchivePack(t, filepath.Join(dir, "tarzst"), "tarzst", "entry",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"pack", "unpack"}, ".tar.zst"),
	)
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkgZst, pkgTarZst}

	if spec, ok := m.detectPackExecution("/tmp/a.tar.zst"); !ok || spec.Owner != "tarzst" {
		t.Fatalf("a.tar.zst 应命中 tarzst 包，实际 %+v ok=%v", spec, ok)
	}
	if spec, ok := m.detectPackExecution("/tmp/a.zst"); !ok || spec.Owner != "zst" {
		t.Fatalf("a.zst 应命中 zst 包，实际 %+v ok=%v", spec, ok)
	}
	if spec, ok := m.detectPackExecution("/tmp/a.zip"); !ok || spec.Owner != "" || spec.Name != "zip" {
		t.Fatalf("a.zip 应命中内置 zip，实际 %+v ok=%v", spec, ok)
	}
	if _, ok := m.detectPackExecution("/tmp/a.txt"); ok {
		t.Fatal("a.txt 不应命中任何压缩格式")
	}

	if spec, ok := m.detectUnpackSpec("/tmp/a.tar.zst"); !ok || spec.Owner != "tarzst" {
		t.Fatalf("解压检测 a.tar.zst 应命中 tarzst，实际 %+v ok=%v", spec, ok)
	}
	if spec, ok := m.detectUnpackSpec("/tmp/a.rar"); !ok || spec.Owner != "" || spec.Name != "rar" {
		t.Fatalf("解压检测 a.rar 应命中内置 rar，实际 %+v ok=%v", spec, ok)
	}
}

// TestResolveCompressOutputProvider 输出扩展名决定执行格式（XC-03）：provider 命中/切换提示。
func TestResolveCompressOutputProvider(t *testing.T) {
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"pack"}, ".tar.zst"),
	)
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m.compressFormats = m.buildCompressFormats()
	zipFormat := m.compressFormatFor(archive.Zip)
	providerFormat := m.compressFormats[providerFormatIndex(t, m, ".tar.zst")]

	path, notice, errText := m.resolveCompressOutput("/tmp/a.tar.zst", zipFormat)
	if path != "/tmp/a.tar.zst" || errText != "" {
		t.Fatalf("provider 扩展名输出 = (%q,%q)，期望路径且无错误", path, errText)
	}
	if notice != sprintf(compressByExtFormat, ".tar.zst") {
		t.Fatalf("与所选不一致的提示 = %q，期望按扩展名提示", notice)
	}

	path, notice, errText = m.resolveCompressOutput("/tmp/a", providerFormat)
	if path != "/tmp/a.tar.zst" || notice != "" || errText != "" {
		t.Fatalf("provider 选中缺扩展自动补 = (%q,%q,%q)", path, notice, errText)
	}

	path, notice, errText = m.resolveCompressOutput("/tmp/a.zip", providerFormat)
	if path != "/tmp/a.zip" || errText != "" {
		t.Fatalf("改回内置扩展 = (%q,%q)", path, errText)
	}
	if notice != sprintf(compressByExtFormat, ".zip") {
		t.Fatalf("切换为内置格式提示 = %q", notice)
	}

	if _, _, errText := m.resolveCompressOutput("/tmp/a.unknown", zipFormat); errText != errOutputExtUnknown {
		t.Fatalf("未知扩展名错误 = %q，期望 %q", errText, errOutputExtUnknown)
	}
}

// TestProviderPackRun 用 fake 入口脚本验证压缩 argv/context、成功结果页与输出路径。
func TestProviderPackRun(t *testing.T) {
	dir := t.TempDir()
	capture := filepath.Join(dir, "req-pack.json")
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst", successPackScript(capture),
		archiveCapability([]string{"pack"}, ".tar.zst"))
	source := filepath.Join(dir, "payload.txt")
	if err := os.WriteFile(source, []byte("payload"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}

	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	if m.screen != screenCompressFormat {
		t.Fatalf("提交源后 screen = %v，期望格式屏", m.screen)
	}
	m.compressFormatIdx = providerFormatIndex(t, m, ".tar.zst")
	m, _ = update(t, m, keyEnter())
	if m.screen != screenCompressOutput {
		t.Fatalf("选择 provider 后 screen = %v，期望输出屏", m.screen)
	}
	wantOutput := filepath.Join(dir, "payload.txt.tar.zst")
	if got := m.compressOutput.Value(); got != wantOutput {
		t.Fatalf("默认输出 = %q，期望 %q", got, wantOutput)
	}

	m, cmd := update(t, m, keyEnter())
	if m.screen != screenRunning {
		t.Fatalf("开始压缩后 screen = %v，期望执行屏", m.screen)
	}
	result := drainToResult(t, m, cmd)
	if result.result.status != resultSuccess {
		t.Fatalf("provider 压缩结果 = %v（err=%q），期望成功", result.result.status, result.result.errText)
	}
	if result.result.target != wantOutput {
		t.Fatalf("结果输出路径 = %q，期望 %q", result.result.target, wantOutput)
	}
	view := result.View()
	for _, want := range []string{compressSuccessTitle, btnCompressAgain, "大小:", "耗时:"} {
		if !strings.Contains(view, want) {
			t.Fatalf("provider 压缩结果页缺少 %q：\n%s", want, view)
		}
	}

	request := readCaptured(t, capture)
	wantArgv := []string{"--op", "pack", "--src", source, "--dest", wantOutput}
	if strings.Join(request.Argv, "\x00") != strings.Join(wantArgv, "\x00") {
		t.Fatalf("argv = %q，期望 %q", request.Argv, wantArgv)
	}
	if request.Context.Source != packs.InvokeSourceXD || request.Context.Action != "pack" {
		t.Fatalf("context = %+v，期望 source=xd action=pack", request.Context)
	}
	if len(request.Context.Selected) != 1 || request.Context.Selected[0] != source {
		t.Fatalf("context.selected = %v，期望 [%q]", request.Context.Selected, source)
	}
}

// TestProviderPackFailure ok=false 时结果页显示附加包返回的错误。
func TestProviderPackFailure(t *testing.T) {
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst", failurePackScript("boom"),
		archiveCapability([]string{"pack"}, ".tar.zst"))
	source := filepath.Join(dir, "payload.txt")
	if err := os.WriteFile(source, []byte("payload"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	m.compressFormatIdx = providerFormatIndex(t, m, ".tar.zst")
	m, _ = update(t, m, keyEnter())
	m, cmd := update(t, m, keyEnter())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultError {
		t.Fatalf("provider 失败结果 status = %v，期望失败", result.result.status)
	}
	if result.result.errText != "boom" {
		t.Fatalf("错误文案 = %q，期望 boom", result.result.errText)
	}
	if strings.Contains(result.View(), btnCompressAgain) {
		t.Fatalf("失败结果页不应出现「再压缩一个」：\n%s", result.View())
	}
}

// TestProviderUnpack 附加包解压格式：输出目录默认去掉完整扩展名，argv/context 正确。
func TestProviderUnpack(t *testing.T) {
	dir := t.TempDir()
	capture := filepath.Join(dir, "req-unpack.json")
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst", successPackScript(capture),
		archiveCapability([]string{"unpack"}, ".tar.zst"))
	source := filepath.Join(dir, "demo.tar.zst")
	if err := os.WriteFile(source, []byte("not-a-real-archive"), 0o644); err != nil {
		t.Fatalf("写源归档失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m = submitArchivePath(t, m, source)
	if m.screen != screenTarget {
		t.Fatalf("扩展格式选择后 screen = %v，期望目标屏", m.screen)
	}
	wantTarget := filepath.Join(dir, "demo")
	if got := m.targetInput.Value(); got != wantTarget {
		t.Fatalf("默认解压目标 = %q，期望 %q", got, wantTarget)
	}
	m, cmd := update(t, m, keyEnter())
	if m.screen != screenRunning {
		t.Fatalf("开始解压后 screen = %v，期望执行屏", m.screen)
	}
	result := drainToResult(t, m, cmd)
	if result.result.status != resultSuccess {
		t.Fatalf("provider 解压结果 = %v（err=%q），期望成功", result.result.status, result.result.errText)
	}
	if result.result.target != wantTarget {
		t.Fatalf("结果目标 = %q，期望 %q", result.result.target, wantTarget)
	}

	request := readCaptured(t, capture)
	wantArgv := []string{"--op", "unpack", "--src", source, "--dest", wantTarget}
	if strings.Join(request.Argv, "\x00") != strings.Join(wantArgv, "\x00") {
		t.Fatalf("argv = %q，期望 %q", request.Argv, wantArgv)
	}
	if request.Context.Source != packs.InvokeSourceXD || request.Context.Action != "unpack" {
		t.Fatalf("context = %+v，期望 source=xd action=unpack", request.Context)
	}
	if len(request.Context.Selected) != 1 || request.Context.Selected[0] != source {
		t.Fatalf("context.selected = %v，期望 [%q]", request.Context.Selected, source)
	}
}

// TestProviderUnpackFailure 附加包解压 ok=false 时显示错误。
func TestProviderUnpackFailure(t *testing.T) {
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst", failurePackScript("unpack boom"),
		archiveCapability([]string{"unpack"}, ".tar.zst"))
	source := filepath.Join(dir, "demo.tar.zst")
	if err := os.WriteFile(source, []byte("data"), 0o644); err != nil {
		t.Fatalf("写源归档失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m = submitArchivePath(t, m, source)
	m, cmd := update(t, m, keyEnter())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultError {
		t.Fatalf("provider 解压失败 status = %v", result.result.status)
	}
	if result.result.errText != "unpack boom" {
		t.Fatalf("错误文案 = %q，期望 unpack boom", result.result.errText)
	}
}

// TestBuiltinUnpackStillUsesArchive 装包后内置 zip 仍走 archive.ExtractWithOptions。
func TestBuiltinUnpackStillUsesArchive(t *testing.T) {
	called := false
	stubExtract(t, func(context.Context, string, string, archive.Options) error {
		called = true
		return nil
	})
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst", successPackScript(filepath.Join(dir, "cap.json")),
		archiveCapability([]string{"unpack", "pack"}, ".tar.zst"))
	zipPath := filepath.Join(dir, "a.zip")
	if err := os.WriteFile(zipPath, []byte("PK"), 0o644); err != nil {
		t.Fatalf("写 zip 失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m = submitArchivePath(t, m, zipPath)
	if m.screen != screenTarget {
		t.Fatalf("zip 选择后 screen = %v，期望目标屏", m.screen)
	}
	if m.pendingUnpackSpec.Owner != "" {
		t.Fatalf("内置 zip 不应带 provider owner：%+v", m.pendingUnpackSpec)
	}
	m, cmd := update(t, m, keyEnter())
	result := drainToResult(t, m, cmd)
	if !called {
		t.Fatal("内置 zip 解压未走 archive.ExtractWithOptions")
	}
	if result.result.status != resultSuccess {
		t.Fatalf("内置解压结果 = %v", result.result.status)
	}
}

// TestAR09TextAndArchivePacksHint AR-09 文案与「无归档能力包」灰字提示。
func TestAR09TextAndArchivePacksHint(t *testing.T) {
	dir := t.TempDir()
	extendedPath := filepath.Join(dir, "demo.tar.zst")
	if err := os.WriteFile(extendedPath, []byte("data"), 0o644); err != nil {
		t.Fatalf("写扩展归档失败: %v", err)
	}

	// 无任何附加包：扩展提示屏显示 M8 文案 + 灰字提示。
	m := newTestModel(t, 80, 24)
	m = submitArchivePath(t, m, extendedPath)
	if m.screen != screenExtendedFormat {
		t.Fatalf("扩展归档 screen = %v，期望 AR-09 屏", m.screen)
	}
	view := m.View()
	if !strings.Contains(view, extendedText) {
		t.Fatalf("AR-09 屏缺少 M8 文案 %q：\n%s", extendedText, view)
	}
	if !strings.Contains(view, archivePacksHint) {
		t.Fatalf("无归档能力包时应显示灰字 %q：\n%s", archivePacksHint, view)
	}

	// 装了 archive 能力包（但不覆盖 .tar.zst）：仍提示安装，但不显示灰字。
	pkg := makeArchivePack(t, dir, "cabpack", "entry-cab",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"unpack"}, ".cab"),
	)
	withPacks := newTestModel(t, 80, 24)
	withPacks.opts.ArchivePacks = []packs.Package{pkg}
	withPacks = submitArchivePath(t, withPacks, extendedPath)
	if withPacks.screen != screenExtendedFormat {
		t.Fatalf("装包后扩展归档 screen = %v，期望 AR-09 屏", withPacks.screen)
	}
	if strings.Contains(withPacks.View(), archivePacksHint) {
		t.Fatalf("已有归档能力包时不应显示灰字：\n%s", withPacks.View())
	}

	// 普通未知格式走 XD-03 提示，同样按能力显示灰字。
	unknownPath := filepath.Join(dir, "note.foo")
	if err := os.WriteFile(unknownPath, []byte("data"), 0o644); err != nil {
		t.Fatalf("写未知格式失败: %v", err)
	}
	unsupported := submitArchivePath(t, newTestModel(t, 80, 24), unknownPath)
	if unsupported.screen != screenUnsupported {
		t.Fatalf("未知格式 screen = %v，期望非归档提示屏", unsupported.screen)
	}
	if !strings.Contains(unsupported.View(), archivePacksHint) {
		t.Fatalf("无归档能力包时非归档屏应显示灰字：\n%s", unsupported.View())
	}
}

// TestFusionViews40Columns 融合格式相关屏幕在 40 列下不折行、不注入控制字符。
func TestFusionViews40Columns(t *testing.T) {
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"pack", "unpack"}, ".tar.zst", ".zst"),
	)

	// provider 格式屏。
	formatModel := newTestModel(t, 40, 12)
	formatModel.opts.ArchivePacks = []packs.Package{pkg}
	formatModel.enterCompressFormat()
	assertViewFits(t, formatModel, 40, 12)

	// AR-09 屏（带灰字）。
	extended := newTestModel(t, 40, 12)
	extended.screen = screenExtendedFormat
	extended.extendedSuffix = ".tar.zst"
	assertViewFits(t, extended, 40, 12)

	// 附加包压缩执行屏（进度未知 + 已运行时长）。
	running := newTestModel(t, 40, 12)
	running.screen = screenRunning
	running.runningMode = modeCompress
	running.targetPath = "/tmp/evil\x1b[2Jout.tar.zst"
	running.runningElapsed = 2 * time.Second
	running.logs = []string{"注入日志\x1b[2Jevil", strings.Repeat("x", 90)}
	assertViewFits(t, running, 40, 12)
}

// TestTickUpdatesRunningElapsed 验证附加包压缩的秒级心跳会刷新执行屏「已运行时长」。
func TestTickUpdatesRunningElapsed(t *testing.T) {
	m := newTestModel(t, 40, 12)
	m.screen = screenRunning
	m.runningMode = modeCompress
	m.runID = 7
	m.runStarted = time.Now().Add(-2 * time.Second)
	next, _ := update(t, m, tickMsg{runID: 7})
	if next.runningElapsed < 2*time.Second {
		t.Fatalf("runningElapsed = %v，期望 >= 2s", next.runningElapsed)
	}
	if view := next.View(); !strings.Contains(view, "已运行") {
		t.Fatalf("执行屏缺少已运行时长：\n%s", view)
	}
	// 旧 runID 的心跳必须丢弃。
	stale, _ := update(t, next, tickMsg{runID: 6})
	if stale.runningElapsed < 2*time.Second {
		t.Fatalf("旧 runID 心跳不应更新 runningElapsed")
	}
}

// TestProviderInterruptedText 附加包中断使用「可能留下不完整输出」文案，不谎称已清理。
func TestProviderInterruptedText(t *testing.T) {
	m := newTestModel(t, 80, 24)
	m.runningProvider = true
	m.screen = screenRunning
	m.targetPath = "/tmp/out.tar.zst"
	m.handleCompressDone(compressDoneMsg{runID: m.runID, err: context.Canceled, dst: "/tmp/out.tar.zst"})
	if m.result.status != resultInterrupted {
		t.Fatalf("结果 status = %v，期望已中断", m.result.status)
	}
	if m.result.errText != providerInterruptedText {
		t.Fatalf("附加包中断文案 = %q，期望 %q", m.result.errText, providerInterruptedText)
	}
}

// TestProviderUnavailableShowsError 包 Unavailable 时仍可选，但执行显示 packrun 错误（A-11）。
func TestProviderUnavailableShowsError(t *testing.T) {
	dir := t.TempDir()
	pkg := makeArchivePack(t, dir, "zstpack", "entry-zst",
		"read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'",
		archiveCapability([]string{"pack"}, ".tar.zst"),
	)
	pkg.Unavailable = true
	pkg.Missing = []string{"zstd"}
	source := filepath.Join(dir, "payload.txt")
	if err := os.WriteFile(source, []byte("payload"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.ArchivePacks = []packs.Package{pkg}
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	m.compressFormatIdx = providerFormatIndex(t, m, ".tar.zst")
	m, _ = update(t, m, keyEnter())
	m, cmd := update(t, m, keyEnter())
	result := drainToResult(t, m, cmd)
	if result.result.status != resultError {
		t.Fatalf("不可用包结果 status = %v，期望失败", result.result.status)
	}
	if !strings.Contains(result.result.errText, "zstd") {
		t.Fatalf("错误文案 = %q，应包含缺少的命令 zstd", result.result.errText)
	}
}
