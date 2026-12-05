// algo_test.go 覆盖 M8 VF 融合：算法列表（去重/顺序）、算法选择屏、按算法校验长度、
// 附加包融合调用参数/结果/失败、粘贴自动识别算法与不确定进度/40 列。
package vf

import (
	"context"
	"crypto/md5"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/packrun"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// fakeHashPack 构造只声明 hash 能力的假附加包。
func fakeHashPack(name string, algos ...string) packs.Package {
	return packs.Package{
		Manifest: packs.Manifest{
			Name:  name,
			Entry: "hash-provider",
			Capabilities: []packs.Capability{
				{Kind: "hash", Algos: algos},
			},
		},
		Dir: filepath.Join(os.TempDir(), "vf-test", name),
	}
}

// newAlgoModel 构造带 HashPacks 的模块（外部命令默认缺失）。
func newAlgoModel(t *testing.T, home string, hashPacks []packs.Package) *Model {
	t.Helper()
	lookPath := func(string) (string, error) { return "", os.ErrNotExist }
	model := New(Options{
		HomeDir:       home,
		LookPath:      lookPath,
		HashPacks:     hashPacks,
		PickerOptions: files.Options{StartDir: home, LookPath: lookPath},
	})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	return model
}

// stubRunProvider 临时替换融合调用入口，测试结束恢复。
func stubRunProvider(t *testing.T, fn func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error)) {
	t.Helper()
	orig := runProvider
	runProvider = fn
	t.Cleanup(func() { runProvider = orig })
}

// chooseFileWithAlgorithmScreen 通过输入路径选文件并停在算法选择屏。
func chooseFileWithAlgorithmScreen(t *testing.T, model *Model, path string) {
	t.Helper()
	openInput(t, model)
	model.input.SetValue(path)
	update(model, keyEnter)
	if model.screen != screenAlgorithm {
		t.Fatalf("多算法时应先进入算法选择屏，screen=%v", model.screen)
	}
}

// selectAlgorithm 在算法屏选中指定算法并确认。
func selectAlgorithm(t *testing.T, model *Model, name string) {
	t.Helper()
	if model.screen != screenAlgorithm {
		t.Fatalf("当前不在算法选择屏，screen=%v", model.screen)
	}
	index := -1
	for i := range model.algos {
		if model.algos[i].name == name {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatalf("算法列表里没有 %q", name)
	}
	model.algoCursor = index
	update(model, keyEnter)
	if model.screen != screenExpected {
		t.Fatalf("确认算法后应进入期望值屏，screen=%v", model.screen)
	}
	if got := model.algorithm().name; got != name {
		t.Fatalf("当前算法 = %q, want %q", got, name)
	}
}

// TestNoHashPacksSingleAlgorithm 验证无附加包时算法列表只有内置 SHA-256，跳过算法屏。
func TestNoHashPacksSingleAlgorithm(t *testing.T) {
	home := t.TempDir()
	model := newTestModel(t, home)
	if len(model.algos) != 1 || model.algos[0].name != builtinAlgoName {
		t.Fatalf("无附加包时算法列表 = %+v, want 仅 %s", model.algos, builtinAlgoName)
	}
	if view := stripANSI(model.View()); !strings.Contains(view, algoHintNoPack) {
		t.Fatalf("无附加包时选择方式屏底应显示灰字 %q:\n%s", algoHintNoPack, view)
	}
	path, _ := writeTestFile(t, home, "a.txt", "abc")
	chooseFileViaInput(t, model, path)
	if model.screen != screenExpected {
		t.Fatalf("单算法时选完文件应直接进入期望值屏，screen=%v", model.screen)
	}
	if view := stripANSI(model.View()); !strings.Contains(view, algoHintNoPack) {
		t.Fatalf("无附加包时期望值屏底应显示灰字 %q:\n%s", algoHintNoPack, view)
	}
	if model.algorithm().name != builtinAlgoName {
		t.Fatalf("当前算法 = %q", model.algorithm().name)
	}
}

// TestAlgorithmListDedup 验证算法列表顺序/去重：内置 SHA-256 在首，重复算法只留首个。
func TestAlgorithmListDedup(t *testing.T) {
	home := t.TempDir()
	model := newAlgoModel(t, home, []packs.Package{
		fakeHashPack("pack-a", "MD5", "SHA-1"),
		fakeHashPack("pack-b", "MD5", "sha-256"),
	})
	names := make([]string, len(model.algos))
	for i := range model.algos {
		names[i] = model.algos[i].name
	}
	want := []string{builtinAlgoName, "MD5", "SHA-1"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("算法列表 = %v, want %v", names, want)
	}
	if model.algos[0].length != 64 || model.algos[1].length != 32 || model.algos[2].length != 40 {
		t.Fatalf("算法长度 = %d/%d/%d", model.algos[0].length, model.algos[1].length, model.algos[2].length)
	}
}

// TestAlgorithmScreenNavigation 验证算法选择屏 ↑↓/Enter/Esc 与默认 SHA-256。
func TestAlgorithmScreenNavigation(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "a.txt", "abc")
	model := newAlgoModel(t, home, []packs.Package{
		fakeHashPack("pack-a", "MD5"),
		fakeHashPack("pack-b", "SHA-512"),
	})
	chooseFileWithAlgorithmScreen(t, model, path)
	assertScreen(t, model, 40, 20)
	view := stripANSI(model.View())
	if !strings.Contains(view, algorithmTitle) {
		t.Fatalf("算法屏缺少标题:\n%s", view)
	}
	for _, name := range []string{builtinAlgoName, "MD5", "SHA-512"} {
		if !strings.Contains(view, name) {
			t.Fatalf("算法屏缺少 %q:\n%s", name, view)
		}
	}
	if model.Context() != contextAlgorithm {
		t.Fatalf("算法屏 Context = %q", model.Context())
	}
	if model.algoCursor != 0 {
		t.Fatalf("算法屏默认光标 = %d, want 0（SHA-256）", model.algoCursor)
	}
	// 默认 Enter → SHA-256。
	update(model, keyEnter)
	if model.screen != screenExpected || model.algorithm().name != builtinAlgoName {
		t.Fatalf("默认算法应为 SHA-256，实际 %q", model.algorithm().name)
	}
	// 重新来一次，↓ + Enter → MD5。
	model = newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-a", "MD5")})
	chooseFileWithAlgorithmScreen(t, model, path)
	update(model, keyDown)
	update(model, keyEnter)
	if model.algorithm().name != "MD5" {
		t.Fatalf("↓ 后应选中 MD5，实际 %q", model.algorithm().name)
	}
	// Esc 回方式屏。
	model = newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-a", "MD5")})
	chooseFileWithAlgorithmScreen(t, model, path)
	update(model, keyEsc)
	if model.screen != screenChoice {
		t.Fatalf("算法屏 Esc 应回方式屏，screen=%v", model.screen)
	}
}

// TestExpectedLengthValidationPerAlgorithm 验证 MD5/SHA-1/SHA-512 的长度/十六进制校验与匹配。
func TestExpectedLengthValidationPerAlgorithm(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	cases := []struct {
		algo   string
		length int
	}{
		{"MD5", 32},
		{"SHA-1", 40},
		{"SHA-512", 128},
	}
	for _, test := range cases {
		t.Run(test.algo, func(t *testing.T) {
			expected := strings.Repeat("a", test.length)
			stubRunProvider(t, func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error) {
				return packrun.Result{OK: true, Data: map[string]string{"algo": test.algo, "value": expected}}, nil
			})
			model := newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-hash", "MD5", "SHA-1", "SHA-512")})
			chooseFileWithAlgorithmScreen(t, model, path)
			selectAlgorithm(t, model, test.algo)

			// 空值 → 提示。
			update(model, keyEnter)
			if !strings.Contains(model.notice, expectedEmptyNotice(test.algo)) || model.screen != screenExpected {
				t.Fatalf("空期望值提示 = %q", model.notice)
			}
			// 长度错误 / 非 hex → 红字且不跳转。
			for _, invalid := range []string{
				strings.Repeat("a", test.length-1),
				strings.Repeat("a", test.length+1),
				strings.Repeat("z", test.length),
			} {
				model.expectedInput.SetValue(invalid)
				update(model, keyEnter)
				if !strings.Contains(model.notice, expectedInvalidNotice(test.algo, test.length)) ||
					model.screen != screenExpected {
					t.Fatalf("非法期望值 %q 提示 = %q screen=%v", invalid, model.notice, model.screen)
				}
			}
			// 合法值 → 计算并匹配。
			cmd := submitExpected(t, model, expected)
			drive(t, model, cmd)
			if model.result.status != resultOK || !model.result.match {
				t.Fatalf("结果 = %+v, want 匹配", model.result)
			}
			if model.result.algorithm != test.algo {
				t.Fatalf("结果算法 = %q, want %q", model.result.algorithm, test.algo)
			}
		})
	}
}

// TestProviderInvocationArgs 验证融合调用参数/context 与 data.value 结果。
func TestProviderInvocationArgs(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	expected := md5Hex("abc")
	var (
		gotPkg  packs.Package
		gotArgv []string
		gotCtx  packrun.InvokeContext
	)
	stubRunProvider(t, func(_ context.Context, pkg packs.Package, argv []string, ictx packrun.InvokeContext) (packrun.Result, error) {
		gotPkg = pkg
		gotArgv = append([]string(nil), argv...)
		gotCtx = ictx
		return packrun.Result{OK: true, Data: map[string]string{"algo": "MD5", "value": expected}}, nil
	})
	model := newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-hash", "MD5")})
	chooseFileWithAlgorithmScreen(t, model, path)
	selectAlgorithm(t, model, "MD5")
	drive(t, model, submitExpected(t, model, expected))

	if gotPkg.Name != "pack-hash" {
		t.Fatalf("调用包 = %q, want pack-hash", gotPkg.Name)
	}
	wantArgv := []string{"--op", "hash", "--algo", "MD5", "--src", path}
	if !reflect.DeepEqual(gotArgv, wantArgv) {
		t.Fatalf("argv = %v, want %v", gotArgv, wantArgv)
	}
	if gotCtx.Source != packs.InvokeSourceVF || gotCtx.Action != "hash" {
		t.Fatalf("context = %+v, want source=%q action=hash", gotCtx, packs.InvokeSourceVF)
	}
	if !reflect.DeepEqual(gotCtx.Selected, []string{path}) {
		t.Fatalf("context.Selected = %v, want [%q]", gotCtx.Selected, path)
	}
	if model.result.status != resultOK || !model.result.match {
		t.Fatalf("结果 = %+v, want 匹配", model.result)
	}
	if model.result.algorithm != "MD5" || model.result.actual != expected {
		t.Fatalf("结果算法/实际值 = %q/%q", model.result.algorithm, model.result.actual)
	}
}

// TestAutoSwitchByLengthOnPaste 验证粘贴 64 位值在 MD5 下自动切换到 SHA-256 并提示。
func TestAutoSwitchByLengthOnPaste(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	stubRunProvider(t, func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error) {
		t.Errorf("64 位值应切换到内置 SHA-256，不应调用附加包")
		return packrun.Result{}, nil
	})
	model := newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-hash", "MD5")})
	chooseFileWithAlgorithmScreen(t, model, path)
	selectAlgorithm(t, model, "MD5")
	// 模拟粘贴一个 SHA-256 长度的合法值。
	update(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(knownABC), Paste: true})
	if got := model.algorithm().name; got != builtinAlgoName {
		t.Fatalf("粘贴 64 位值后算法应自动切换为 %s，实际 %q", builtinAlgoName, got)
	}
	if !strings.Contains(model.notice, autoSwitchedNotice(builtinAlgoName)) {
		t.Fatalf("自动切换提示 = %q", model.notice)
	}
	// 提交后按 SHA-256 计算并匹配。
	drive(t, model, update(model, keyEnter))
	if !model.result.match {
		t.Fatalf("自动切换后应匹配成功，actual=%q", model.result.actual)
	}
	if model.result.algorithm != builtinAlgoName {
		t.Fatalf("结果算法 = %q, want %s", model.result.algorithm, builtinAlgoName)
	}
}

// TestProviderFailureStatus 验证附加包失败/缺 value/调用错误的展示。
func TestProviderFailureStatus(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	md5Value := md5Hex("abc")
	cases := []struct {
		name  string
		run   func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error)
		check string
	}{
		{
			name: "包返回 ok=false",
			run: func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error) {
				return packrun.Result{OK: false, Error: "boom"}, nil
			},
			check: "校验失败：boom",
		},
		{
			name: "调用错误",
			run: func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error) {
				return packrun.Result{}, errors.New("exec failed")
			},
			check: "校验失败：exec failed",
		},
		{
			name: "缺少 data.value",
			run: func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error) {
				return packrun.Result{OK: true, Data: map[string]string{"algo": "MD5"}}, nil
			},
			check: noticeProviderNoValue,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			stubRunProvider(t, test.run)
			model := newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-hash", "MD5")})
			chooseFileWithAlgorithmScreen(t, model, path)
			selectAlgorithm(t, model, "MD5")
			drive(t, model, submitExpected(t, model, md5Value))
			if model.result.status != resultFailed {
				t.Fatalf("结果状态 = %v, want failed", model.result.status)
			}
			if !strings.Contains(stripANSI(model.View()), test.check) {
				t.Fatalf("结果页缺少 %q:\n%s", test.check, stripANSI(model.View()))
			}
		})
	}
}

// TestProviderIndeterminateProgress 验证扩展算法显示不确定进度 + 已运行时长，且可中断。
func TestProviderIndeterminateProgress(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	started := make(chan struct{})
	stubRunProvider(t, func(ctx context.Context, _ packs.Package, _ []string, _ packrun.InvokeContext) (packrun.Result, error) {
		close(started)
		<-ctx.Done()
		return packrun.Result{}, ctx.Err()
	})
	model := newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-hash", "MD5")})
	chooseFileWithAlgorithmScreen(t, model, path)
	selectAlgorithm(t, model, "MD5")
	cmd := submitExpected(t, model, md5Hex("abc"))
	<-started
	if model.screen != screenProgress {
		t.Fatalf("扩展算法运行中应停留在进度屏，screen=%v", model.screen)
	}
	view := stripANSI(model.View())
	if !strings.Contains(view, progressIndeterminateText) {
		t.Fatalf("扩展算法应显示不确定进度:\n%s", view)
	}
	if !strings.Contains(view, fieldRunning) {
		t.Fatalf("扩展算法应显示已运行时长:\n%s", view)
	}
	if !strings.Contains(view, fieldAlgorithm+"MD5") {
		t.Fatalf("进度屏应显示算法名:\n%s", view)
	}
	assertScreen(t, model, 40, 20)
	// Ctrl+C 中断 → 结果页「已中断」。
	update(model, keyCtrlC)
	drive(t, model, cmd)
	if model.result.status != resultInterrupted {
		t.Fatalf("中断后结果状态 = %v, want interrupted", model.result.status)
	}
	if !strings.Contains(stripANSI(model.View()), fieldConclusion+statusInterrupted) {
		t.Fatalf("结果页应显示已中断")
	}
}

// TestSHA512Result40Columns 验证 SHA-512（128 字符）在 40 列下完整显示。
func TestSHA512Result40Columns(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	sum := sha512.Sum512([]byte("abc"))
	expected := hex.EncodeToString(sum[:])
	if len(expected) != 128 {
		t.Fatalf("SHA-512 长度 = %d, want 128", len(expected))
	}
	stubRunProvider(t, func(context.Context, packs.Package, []string, packrun.InvokeContext) (packrun.Result, error) {
		return packrun.Result{OK: true, Data: map[string]string{"algo": "SHA-512", "value": expected}}, nil
	})
	model := newAlgoModel(t, home, []packs.Package{fakeHashPack("pack-hash", "SHA-512")})
	chooseFileWithAlgorithmScreen(t, model, path)
	selectAlgorithm(t, model, "SHA-512")
	drive(t, model, submitExpected(t, model, expected))
	if model.result.status != resultOK || !model.result.match {
		t.Fatalf("结果 = %+v, want 匹配", model.result)
	}
	assertScreen(t, model, 40, 20)
	compact := compactView(model)
	if count := strings.Count(compact, expected); count < 2 {
		t.Fatalf("40 列下期望/实际 SHA-512 未完整显示（命中 %d 次）:\n%s", count, stripANSI(model.View()))
	}
	if !strings.Contains(stripANSI(model.View()), fieldConclusion+statusMatch) {
		t.Fatalf("结论应为匹配")
	}
}

// TestAlgoHelpers 验证算法名归一化/长度/十六进制/比较等基础函数。
func TestAlgoHelpers(t *testing.T) {
	lengths := map[string]int{
		"MD5": 32, "md5": 32, "SHA-1": 40, "sha1": 40,
		"SHA-256": 64, "sha256": 64, "SHA-512": 128, "sha512": 128,
		"BLAKE3": 0,
	}
	for name, want := range lengths {
		if got := knownAlgoLength(name); got != want {
			t.Fatalf("knownAlgoLength(%q) = %d, want %d", name, got, want)
		}
	}
	if got := canonicalAlgoKey(" sha_256 "); got != "SHA256" {
		t.Fatalf("canonicalAlgoKey = %q", got)
	}
	if !hashValuesMatch("  ABCD ", "abcd") {
		t.Fatalf("比较应大小写/空白不敏感")
	}
	if hashValuesMatch("abcd", "abce") {
		t.Fatalf("不同值不应匹配")
	}
	if !isHexString("00aAbB") || isHexString("00g") || isHexString("") {
		t.Fatalf("isHexString 判定错误")
	}
	if got := stripHashWhitespace(" a\tb\nc "); got != "abc" {
		t.Fatalf("stripHashWhitespace = %q", got)
	}
}

// TestProviderFakeScriptIntegration 用真实 packrun + 假附加包脚本验证 argv/context/结果/失败。
func TestProviderFakeScriptIntegration(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	md5Value := md5Hex("abc")

	packDir := t.TempDir()
	capture := filepath.Join(packDir, "request.json")
	successScript := filepath.Join(packDir, "hash.sh")
	successBody := fmt.Sprintf(
		"#!/bin/sh\ncat > '%s'\nprintf '%%s\\n' '%s'\n",
		capture,
		`{"schema":1,"ok":true,"exit":0,"data":{"algo":"MD5","value":"`+md5Value+`"}}`,
	)
	if err := os.WriteFile(successScript, []byte(successBody), 0o755); err != nil {
		t.Fatalf("写入成功脚本失败: %v", err)
	}
	successPack := packs.Package{
		Manifest: packs.Manifest{
			Name:         "pack-md5",
			Entry:        "hash.sh",
			Capabilities: []packs.Capability{{Kind: "hash", Algos: []string{"MD5"}}},
		},
		Dir: packDir,
	}
	model := newAlgoModel(t, home, []packs.Package{successPack})
	chooseFileWithAlgorithmScreen(t, model, path)
	selectAlgorithm(t, model, "MD5")
	drive(t, model, submitExpected(t, model, md5Value))
	if model.result.status != resultOK || !model.result.match {
		t.Fatalf("结果 = %+v, want 匹配（errText=%q）", model.result, model.result.errText)
	}
	if model.result.algorithm != "MD5" {
		t.Fatalf("结果算法 = %q, want MD5", model.result.algorithm)
	}

	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("读取附加包请求失败: %v", err)
	}
	var request struct {
		Argv    []string `json:"argv"`
		Context struct {
			Source   string   `json:"source"`
			Action   string   `json:"action"`
			Selected []string `json:"selected"`
		} `json:"context"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatalf("解析附加包请求失败: %v（原始: %s）", err, raw)
	}
	wantArgv := []string{"--op", "hash", "--algo", "MD5", "--src", path}
	if !reflect.DeepEqual(request.Argv, wantArgv) {
		t.Fatalf("argv = %v, want %v", request.Argv, wantArgv)
	}
	if request.Context.Source != packs.InvokeSourceVF || request.Context.Action != "hash" {
		t.Fatalf("context = %+v, want source=%q action=hash", request.Context, packs.InvokeSourceVF)
	}
	if !reflect.DeepEqual(request.Context.Selected, []string{path}) {
		t.Fatalf("context.selected = %v, want [%q]", request.Context.Selected, path)
	}

	// 失败结果：包返回 ok=false。
	failDir := t.TempDir()
	failScript := filepath.Join(failDir, "hash.sh")
	failBody := "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"schema\":1,\"ok\":false,\"exit\":1,\"error\":\"boom\"}'\n"
	if err := os.WriteFile(failScript, []byte(failBody), 0o755); err != nil {
		t.Fatalf("写入失败脚本失败: %v", err)
	}
	failPack := packs.Package{
		Manifest: packs.Manifest{
			Name:         "pack-fail",
			Entry:        "hash.sh",
			Capabilities: []packs.Capability{{Kind: "hash", Algos: []string{"MD5"}}},
		},
		Dir: failDir,
	}
	failModel := newAlgoModel(t, home, []packs.Package{failPack})
	chooseFileWithAlgorithmScreen(t, failModel, path)
	selectAlgorithm(t, failModel, "MD5")
	drive(t, failModel, submitExpected(t, failModel, md5Value))
	if failModel.result.status != resultFailed || !strings.Contains(failModel.result.errText, "boom") {
		t.Fatalf("失败结果 = %+v, want 校验失败：boom", failModel.result)
	}
}

// md5Hex 返回字符串的 MD5 十六进制串。
func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}
