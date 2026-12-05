// scan_test.go 覆盖附加包发现、manifest 校验、缺依赖标记与排序（PK-01/PK-04/PK-05）。
package packs

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScanValid(t *testing.T) {
	root := t.TempDir()
	pkgDir := writeManifest(t, root, "hello", validManifestFields("hello"))
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

	packages, scanErrs := Scan(root)
	if len(scanErrs) != 0 {
		t.Fatalf("合法包不应产生扫描错误：%v", scanErrs)
	}
	if len(packages) != 1 {
		t.Fatalf("期望 1 个包，得到 %d", len(packages))
	}

	pkg := packages[0]
	if pkg.Name != "hello" {
		t.Errorf("Name = %q，期望 hello", pkg.Name)
	}
	if pkg.Display != "示例附加包" {
		t.Errorf("Display = %q", pkg.Display)
	}
	if pkg.Version != "0.1.0" {
		t.Errorf("Version = %q", pkg.Version)
	}
	if pkg.Entry != "bin/hello" {
		t.Errorf("Entry = %q", pkg.Entry)
	}
	if pkg.Order != defaultOrder {
		t.Errorf("Order = %d，期望默认 %d", pkg.Order, defaultOrder)
	}
	if pkg.Timeout() != defaultTimeoutSec*time.Second {
		t.Errorf("Timeout = %v，期望默认 %v", pkg.Timeout(), defaultTimeoutSec*time.Second)
	}
	if pkg.Unavailable {
		t.Error("Unavailable = true，期望 false")
	}
	if len(pkg.Missing) != 0 {
		t.Errorf("Missing = %v，期望为空", pkg.Missing)
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatalf("获取临时目录绝对路径失败：%v", err)
	}
	if !filepath.IsAbs(pkg.Dir) {
		t.Errorf("Dir = %q，期望绝对路径", pkg.Dir)
	}
	if want := filepath.Join(absRoot, "hello"); pkg.Dir != want {
		t.Errorf("Dir = %q，期望 %q", pkg.Dir, want)
	}
	if want := filepath.Join(absRoot, "hello", "bin", "hello"); pkg.EntryPath() != want {
		t.Errorf("EntryPath() = %q，期望 %q", pkg.EntryPath(), want)
	}
}

func TestScanBadSchema(t *testing.T) {
	root := t.TempDir()
	fields := validManifestFields("hello")
	fields["schema"] = 2
	pkgDir := writeManifest(t, root, "bad-schema", fields)
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

	packages, scanErrs := Scan(root)
	if len(packages) != 0 {
		t.Fatalf("schema 不匹配的包必须被跳过，得到 %d 个", len(packages))
	}
	if len(scanErrs) != 1 {
		t.Fatalf("期望 1 个扫描错误，得到 %d：%v", len(scanErrs), scanErrs)
	}

	scanErr := scanErrs[0]
	if scanErr.Name != "bad-schema" {
		t.Errorf("ScanError.Name = %q，期望 bad-schema", scanErr.Name)
	}
	if !strings.Contains(scanErr.Reason, "schema") {
		t.Errorf("Reason = %q，应说明 schema 问题", scanErr.Reason)
	}
	if !strings.Contains(scanErr.Path, manifestFilename) {
		t.Errorf("Path = %q，应指向 manifest.json", scanErr.Path)
	}
}

func TestScanBadName(t *testing.T) {
	cases := []struct {
		dirName  string
		name     string
		fragment string
	}{
		{dirName: "upper", name: "Hello", fragment: "name"},
		{dirName: "space", name: "has space", fragment: "name"},
		{dirName: "toolong", name: strings.Repeat("a", 33), fragment: "name"},
	}

	root := t.TempDir()
	for _, tc := range cases {
		fields := validManifestFields(tc.name)
		pkgDir := writeManifest(t, root, tc.dirName, fields)
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")
	}

	packages, scanErrs := Scan(root)
	if len(packages) != 0 {
		t.Fatalf("非法 name 的包必须被跳过，得到 %d 个", len(packages))
	}
	if len(scanErrs) != len(cases) {
		t.Fatalf("期望 %d 个扫描错误，得到 %d：%v", len(cases), len(scanErrs), scanErrs)
	}
	reasonByDir := make(map[string]string, len(scanErrs))
	for _, scanErr := range scanErrs {
		reasonByDir[scanErr.Name] = scanErr.Reason
	}
	for _, tc := range cases {
		reason, ok := reasonByDir[tc.dirName]
		if !ok {
			t.Errorf("缺少目录 %q 的扫描错误", tc.dirName)
			continue
		}
		if !strings.Contains(reason, tc.fragment) {
			t.Errorf("name=%q 的 Reason = %q，应包含 %q", tc.name, reason, tc.fragment)
		}
	}
}

func TestScanEntryEscape(t *testing.T) {
	root := t.TempDir()

	escapeFields := validManifestFields("escape")
	escapeFields["entry"] = "../../evil"
	writeManifest(t, root, "escape", escapeFields)

	absoluteFields := validManifestFields("absolute")
	absoluteFields["entry"] = "/etc/passwd"
	writeManifest(t, root, "absolute", absoluteFields)

	packages, scanErrs := Scan(root)
	if len(packages) != 0 {
		t.Fatalf("路径穿越的包必须被跳过，得到 %d 个", len(packages))
	}
	if len(scanErrs) != 2 {
		t.Fatalf("期望 2 个扫描错误，得到 %d：%v", len(scanErrs), scanErrs)
	}
	reasonByDir := make(map[string]string, len(scanErrs))
	for _, scanErr := range scanErrs {
		reasonByDir[scanErr.Name] = scanErr.Reason
	}
	if reason := reasonByDir["escape"]; !strings.Contains(reason, "..") {
		t.Errorf("escape 的 Reason = %q，应说明 .. 穿越", reason)
	}
	if reason := reasonByDir["absolute"]; !strings.Contains(reason, "相对") {
		t.Errorf("absolute 的 Reason = %q，应说明必须是相对路径", reason)
	}
}

func TestScanMissingRequires(t *testing.T) {
	const missingCommand = "trux-test-command-definitely-missing"

	root := t.TempDir()
	fields := validManifestFields("needs")
	fields["requires"] = []string{missingCommand}
	pkgDir := writeManifest(t, root, "needs", fields)
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

	packages, scanErrs := Scan(root)
	if len(scanErrs) != 0 {
		t.Fatalf("缺 requires 不是扫描错误：%v", scanErrs)
	}
	if len(packages) != 1 {
		t.Fatalf("缺 requires 的包应保留，期望 1 个，得到 %d", len(packages))
	}

	pkg := packages[0]
	if !pkg.Unavailable {
		t.Error("Unavailable = false，期望 true")
	}
	if want := []string{missingCommand}; !reflect.DeepEqual(pkg.Missing, want) {
		t.Errorf("Missing = %v，期望 %v", pkg.Missing, want)
	}
}

func TestScanNoDir(t *testing.T) {
	root := t.TempDir()

	packages, scanErrs := Scan(filepath.Join(root, "not-installed"))
	if len(packages) != 0 {
		t.Errorf("目录不存在应返回空，得到 %d 个包", len(packages))
	}
	if len(scanErrs) != 0 {
		t.Errorf("目录不存在不应报错，得到 %v", scanErrs)
	}

	packages, scanErrs = Scan("")
	if len(packages) != 0 || len(scanErrs) != 0 {
		t.Errorf("空路径应返回空且无错误，得到 %v / %v", packages, scanErrs)
	}
}

func TestSortPacks(t *testing.T) {
	root := t.TempDir()
	specs := []struct {
		dir   string
		name  string
		order int
	}{
		{dir: "p1", name: "zeta", order: 50},
		{dir: "p2", name: "alpha", order: 100},
		{dir: "p3", name: "beta", order: 100},
		{dir: "p4", name: "gamma", order: 10},
		{dir: "p5", name: "delta", order: 0}, // 缺省 order=100
	}
	for _, spec := range specs {
		fields := validManifestFields(spec.name)
		if spec.order != 0 {
			fields["order"] = spec.order
		}
		pkgDir := writeManifest(t, root, spec.dir, fields)
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")
	}

	packages, scanErrs := Scan(root)
	if len(scanErrs) != 0 {
		t.Fatalf("不应产生扫描错误：%v", scanErrs)
	}

	var got []string
	for _, pkg := range packages {
		got = append(got, pkg.Name)
	}
	want := []string{"gamma", "zeta", "alpha", "beta", "delta"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("排序结果 = %v，期望 %v", got, want)
	}
}

func TestScanReportsMissingManifest(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatalf("创建空包目录失败：%v", err)
	}
	// packs 目录下散落的普通文件不是包，应被忽略。
	if err := os.WriteFile(filepath.Join(root, "stray.txt"), []byte("not a pack"), 0o644); err != nil {
		t.Fatalf("写入散落文件失败：%v", err)
	}

	packages, scanErrs := Scan(root)
	if len(packages) != 0 {
		t.Errorf("不应扫描到包，得到 %d 个", len(packages))
	}
	if len(scanErrs) != 1 {
		t.Fatalf("期望 1 个扫描错误（空目录缺 manifest），得到 %d：%v", len(scanErrs), scanErrs)
	}
	if scanErrs[0].Name != "empty" {
		t.Errorf("ScanError.Name = %q，期望 empty", scanErrs[0].Name)
	}
	if !strings.Contains(scanErrs[0].Reason, "manifest") {
		t.Errorf("Reason = %q，应说明缺少 manifest.json", scanErrs[0].Reason)
	}
}

func TestDefaultDir(t *testing.T) {
	t.Setenv("PREFIX", "/tmp/trux-test-prefix")
	want := "/tmp/trux-test-prefix/share/trux-toolbox/packs"
	if got := DefaultDir(); got != want {
		t.Errorf("DefaultDir() = %q，期望 %q", got, want)
	}
}

// TestExamplePackScannable 保证仓库自带的示例包始终能通过真实扫描规则（PK-06）。
func TestExamplePackScannable(t *testing.T) {
	examplesDir := filepath.Join("..", "..", "examples")

	packages, scanErrs := Scan(examplesDir)
	if len(scanErrs) != 0 {
		t.Fatalf("examples 下不应有扫描错误：%v", scanErrs)
	}
	for _, pkg := range packages {
		if pkg.Name != "hello" {
			continue
		}
		if pkg.Unavailable {
			t.Errorf("示例包不应缺少依赖：%v", pkg.Missing)
		}
		if pkg.Display != "示例附加包" {
			t.Errorf("Display = %q，期望 示例附加包", pkg.Display)
		}
		// 示例包只从主菜单进入（PK-03/PK-08），不参与「扩展…」菜单。
		if !pkg.ExtraMenu {
			t.Error("示例包应声明 extra_menu=true")
		}
		if pkg.Summary != "演示附加包的骨架示例" {
			t.Errorf("Summary = %q，期望 演示附加包的骨架示例", pkg.Summary)
		}
		if len(pkg.Accepts) != 0 {
			t.Errorf("示例包不应声明 accepts：%v", pkg.Accepts)
		}
		if pkg.AcceptsKind != acceptsKindFile {
			t.Errorf("AcceptsKind = %q，期望缺省 %q", pkg.AcceptsKind, acceptsKindFile)
		}
		if _, err := os.Stat(pkg.EntryPath()); err != nil {
			t.Errorf("示例包 entry 不可用：%v", err)
		}
		return
	}
	t.Fatalf("examples 下未扫描到 hello 示例包：%v", packages)
}

// TestScanEntrySymlinkEscape 覆盖 entry 符号链接逃逸（M5 §1.1「解析后仍在包目录内」）。
func TestScanEntrySymlinkEscape(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("本测试需要 sh 可执行文件：%v", err)
	}

	t.Run("entry 本身指向包外可执行文件", func(t *testing.T) {
		root := t.TempDir()
		pkgDir := writeManifest(t, root, "escape", validManifestFields("escape"))
		if err := os.MkdirAll(filepath.Join(pkgDir, "bin"), 0o755); err != nil {
			t.Fatalf("创建 bin 目录失败：%v", err)
		}
		if err := os.Symlink(shell, filepath.Join(pkgDir, "bin", "hello")); err != nil {
			t.Fatalf("创建符号链接失败：%v", err)
		}

		packages, scanErrs := Scan(root)
		if len(packages) != 0 {
			t.Fatalf("符号链接逃逸的包必须被跳过，得到 %d 个", len(packages))
		}
		if len(scanErrs) != 1 {
			t.Fatalf("期望 1 个扫描错误，得到 %d：%v", len(scanErrs), scanErrs)
		}
		if !strings.Contains(scanErrs[0].Reason, "越出包目录") {
			t.Errorf("Reason = %q，应说明 entry 越出包目录", scanErrs[0].Reason)
		}
	})

	t.Run("entry 父目录是指向包外的符号链接", func(t *testing.T) {
		root := t.TempDir()
		pkgDir := writeManifest(t, root, "escape-dir", validManifestFields("escape-dir"))
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(outside, "hello"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("写入包外可执行文件失败：%v", err)
		}
		if err := os.Symlink(outside, filepath.Join(pkgDir, "bin")); err != nil {
			t.Fatalf("创建目录符号链接失败：%v", err)
		}

		packages, scanErrs := Scan(root)
		if len(packages) != 0 || len(scanErrs) != 1 {
			t.Fatalf("父目录符号链接逃逸必须被跳过，得到 %d 包 / %d 错误：%v", len(packages), len(scanErrs), scanErrs)
		}
	})

	t.Run("包内相对符号链接仍然允许", func(t *testing.T) {
		root := t.TempDir()
		pkgDir := writeManifest(t, root, "inside", validManifestFields("inside"))
		binDir := filepath.Join(pkgDir, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("创建 bin 目录失败：%v", err)
		}
		writeExecFile(t, filepath.Join(binDir, "real"), "#!/bin/sh\nexit 0\n")
		if err := os.Symlink("real", filepath.Join(binDir, "hello")); err != nil {
			t.Fatalf("创建包内符号链接失败：%v", err)
		}

		packages, scanErrs := Scan(root)
		if len(scanErrs) != 0 || len(packages) != 1 {
			t.Fatalf("包内符号链接应放行，得到 %d 包 / %d 错误：%v", len(packages), len(scanErrs), scanErrs)
		}
	})
}

// TestScanDuplicateNames 覆盖 manifest.name 唯一性校验。
func TestScanDuplicateNames(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"a", "b"} {
		fields := validManifestFields("dup")
		pkgDir := writeManifest(t, root, dir, fields)
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")
	}

	packages, scanErrs := Scan(root)
	if len(packages) != 1 {
		t.Fatalf("重复 name 只应保留 1 个包，得到 %d：%v", len(packages), packages)
	}
	if packages[0].Name != "dup" {
		t.Errorf("保留的包 Name = %q，期望 dup", packages[0].Name)
	}
	if len(scanErrs) != 1 {
		t.Fatalf("重复 name 应产生 1 个 ScanError，得到 %d：%v", len(scanErrs), scanErrs)
	}
	if scanErrs[0].Name != "b" {
		t.Errorf("ScanError.Name = %q，期望后出现的目录 b", scanErrs[0].Name)
	}
	if !strings.Contains(scanErrs[0].Reason, "重复") {
		t.Errorf("Reason = %q，应说明包名重复", scanErrs[0].Reason)
	}
}

// TestScanTimeoutBounds 覆盖 timeout_sec 的缺省与合法范围（1..maxTimeoutSec）。
func TestScanTimeoutBounds(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	cases := []struct {
		name    string
		timeout *int
		wantErr bool
		want    time.Duration
	}{
		{name: "缺省", timeout: nil, want: defaultTimeoutSec * time.Second},
		{name: "零值取默认", timeout: intPtr(0), want: defaultTimeoutSec * time.Second},
		{name: "下界", timeout: intPtr(minTimeoutSec), want: minTimeoutSec * time.Second},
		{name: "上界", timeout: intPtr(maxTimeoutSec), want: maxTimeoutSec * time.Second},
		{name: "负值", timeout: intPtr(-1), wantErr: true},
		{name: "超上限", timeout: intPtr(maxTimeoutSec + 1), wantErr: true},
		{name: "MaxInt 防溢出", timeout: intPtr(math.MaxInt), wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			fields := validManifestFields("tok")
			if tc.timeout != nil {
				fields["timeout_sec"] = *tc.timeout
			}
			pkgDir := writeManifest(t, root, "tok", fields)
			writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

			packages, scanErrs := Scan(root)
			if tc.wantErr {
				if len(packages) != 0 || len(scanErrs) != 1 {
					t.Fatalf("超范围 timeout_sec 应跳过，得到 %d 包 / %d 错误", len(packages), len(scanErrs))
				}
				if !strings.Contains(scanErrs[0].Reason, "timeout_sec") {
					t.Errorf("Reason = %q，应说明 timeout_sec 问题", scanErrs[0].Reason)
				}
				return
			}
			if len(scanErrs) != 0 || len(packages) != 1 {
				t.Fatalf("合法 timeout_sec 不应跳过，得到 %d 包 / %d 错误：%v", len(packages), len(scanErrs), scanErrs)
			}
			if got := packages[0].Timeout(); got != tc.want {
				t.Errorf("Timeout() = %v，期望 %v", got, tc.want)
			}
		})
	}
}

// TestPackageTimeoutClamped 直接覆盖 Package.Timeout 的防御性夹取（防止手工构造导致溢出）。
func TestPackageTimeoutClamped(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{sec: 0, want: defaultTimeoutSec * time.Second},
		{sec: -1, want: defaultTimeoutSec * time.Second},
		{sec: 5, want: 5 * time.Second},
		{sec: maxTimeoutSec + 100, want: maxTimeoutSec * time.Second},
		{sec: 1 << 40, want: maxTimeoutSec * time.Second}, // 不夹取时 time.Duration 会溢出为负
	}
	for _, tc := range cases {
		pkg := Package{Manifest: Manifest{TimeoutSec: tc.sec}}
		if got := pkg.Timeout(); got != tc.want {
			t.Errorf("TimeoutSec=%d 时 Timeout() = %v，期望 %v", tc.sec, got, tc.want)
		}
	}
}

// TestScanManifestTooLarge 覆盖 manifest.json 大小上限（1 MiB）。
func TestScanManifestTooLarge(t *testing.T) {
	root := t.TempDir()
	fields := validManifestFields("big")
	fields["pad"] = strings.Repeat("x", maxManifestBytes+64)
	pkgDir := writeManifest(t, root, "big", fields)
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

	packages, scanErrs := Scan(root)
	if len(packages) != 0 {
		t.Fatalf("超大 manifest 必须被跳过，得到 %d 个", len(packages))
	}
	if len(scanErrs) != 1 {
		t.Fatalf("期望 1 个扫描错误，得到 %d：%v", len(scanErrs), scanErrs)
	}
	if !strings.Contains(scanErrs[0].Reason, "上限") {
		t.Errorf("Reason = %q，应说明 manifest 超过大小上限", scanErrs[0].Reason)
	}
}

// TestScanEntryFileValidation 覆盖 entry 缺失/非普通文件/不可执行的校验。
func TestScanEntryFileValidation(t *testing.T) {
	cases := []struct {
		name         string
		setup        func(t *testing.T, pkgDir string)
		wantFragment string
	}{
		{
			name:         "缺失",
			setup:        func(t *testing.T, pkgDir string) {},
			wantFragment: "不存在",
		},
		{
			name: "不可执行",
			setup: func(t *testing.T, pkgDir string) {
				entry := filepath.Join(pkgDir, "bin", "hello")
				writeExecFile(t, entry, "#!/bin/sh\nexit 0\n")
				if err := os.Chmod(entry, 0o644); err != nil {
					t.Fatalf("修改权限失败：%v", err)
				}
			},
			wantFragment: "不可执行",
		},
		{
			name: "不是普通文件",
			setup: func(t *testing.T, pkgDir string) {
				if err := os.MkdirAll(filepath.Join(pkgDir, "bin", "hello"), 0o755); err != nil {
					t.Fatalf("创建目录失败：%v", err)
				}
			},
			wantFragment: "不是普通文件",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			pkgDir := writeManifest(t, root, "entrycheck", validManifestFields("entrycheck"))
			tc.setup(t, pkgDir)

			packages, scanErrs := Scan(root)
			if len(packages) != 0 || len(scanErrs) != 1 {
				t.Fatalf("非法 entry 应跳过，得到 %d 包 / %d 错误", len(packages), len(scanErrs))
			}
			if !strings.Contains(scanErrs[0].Reason, tc.wantFragment) {
				t.Errorf("Reason = %q，应包含 %q", scanErrs[0].Reason, tc.wantFragment)
			}
		})
	}
}

// TestManifestExtensionFields 覆盖 accepts/accepts_kind/extra_menu/summary 的解析与缺省值。
func TestManifestExtensionFields(t *testing.T) {
	t.Run("显式字段", func(t *testing.T) {
		root := t.TempDir()
		fields := validManifestFields("apk-tool")
		fields["accepts"] = []string{".apk", ".apks"}
		fields["accepts_kind"] = acceptsKindDir
		fields["extra_menu"] = true
		fields["summary"] = "解包 APK、查询 Smali 指令"
		pkgDir := writeManifest(t, root, "apk-tool", fields)
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

		packages, scanErrs := Scan(root)
		if len(scanErrs) != 0 || len(packages) != 1 {
			t.Fatalf("期望 1 包 / 0 错误，得到 %d / %d：%v", len(packages), len(scanErrs), scanErrs)
		}
		pkg := packages[0]
		if want := []string{".apk", ".apks"}; !reflect.DeepEqual(pkg.Accepts, want) {
			t.Errorf("Accepts = %v，期望 %v", pkg.Accepts, want)
		}
		if pkg.AcceptsKind != acceptsKindDir {
			t.Errorf("AcceptsKind = %q，期望 %q", pkg.AcceptsKind, acceptsKindDir)
		}
		if !pkg.ExtraMenu {
			t.Error("ExtraMenu = false，期望 true")
		}
		if pkg.Summary != "解包 APK、查询 Smali 指令" {
			t.Errorf("Summary = %q", pkg.Summary)
		}
		if !pkg.MatchesEntry("xxx.apk", true) || pkg.MatchesEntry("xxx.apk", false) {
			t.Error("显式 accepts_kind=dir 的匹配行为不正确")
		}
	})

	t.Run("缺省值", func(t *testing.T) {
		root := t.TempDir()
		pkgDir := writeManifest(t, root, "plain", validManifestFields("plain"))
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

		packages, scanErrs := Scan(root)
		if len(scanErrs) != 0 || len(packages) != 1 {
			t.Fatalf("期望 1 包 / 0 错误，得到 %d / %d：%v", len(packages), len(scanErrs), scanErrs)
		}
		pkg := packages[0]
		if len(pkg.Accepts) != 0 {
			t.Errorf("Accepts = %v，期望空", pkg.Accepts)
		}
		// accepts_kind 缺省按 file 归一化，调用方无需再判空串。
		if pkg.AcceptsKind != acceptsKindFile {
			t.Errorf("AcceptsKind = %q，期望缺省 %q", pkg.AcceptsKind, acceptsKindFile)
		}
		if pkg.ExtraMenu {
			t.Error("ExtraMenu = true，期望缺省 false")
		}
		if pkg.Summary != "" {
			t.Errorf("Summary = %q，期望空", pkg.Summary)
		}
		if pkg.MatchesEntry("a.apk", false) {
			t.Error("Accepts 为空时不应匹配任何条目")
		}
	})

	t.Run("超长 summary 不设硬限（PN-01 负责截断）", func(t *testing.T) {
		root := t.TempDir()
		fields := validManifestFields("chatty")
		fields["summary"] = strings.Repeat("长", 200)
		pkgDir := writeManifest(t, root, "chatty", fields)
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

		packages, scanErrs := Scan(root)
		if len(scanErrs) != 0 || len(packages) != 1 {
			t.Fatalf("超长 summary 不应导致扫描失败：%v", scanErrs)
		}
		if packages[0].Summary != fields["summary"] {
			t.Error("summary 应原样保留")
		}
	})
}

// TestManifestAcceptsKindValid 覆盖 accepts_kind 的三个合法取值与归一化。
func TestManifestAcceptsKindValid(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "缺省", raw: "", want: acceptsKindFile},
		{name: "file", raw: acceptsKindFile, want: acceptsKindFile},
		{name: "dir", raw: acceptsKindDir, want: acceptsKindDir},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			fields := validManifestFields("kind-check")
			fields["accepts_kind"] = tc.raw
			pkgDir := writeManifest(t, root, "kind-check", fields)
			writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

			packages, scanErrs := Scan(root)
			if len(scanErrs) != 0 || len(packages) != 1 {
				t.Fatalf("合法 accepts_kind 不应被跳过：%v", scanErrs)
			}
			if got := packages[0].AcceptsKind; got != tc.want {
				t.Errorf("AcceptsKind = %q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestManifestExtensionValidation 覆盖非法 accepts/accepts_kind 的拒绝。
func TestManifestExtensionValidation(t *testing.T) {
	cases := []struct {
		name         string
		mutate       func(fields map[string]any)
		wantFragment string
	}{
		{
			name:         "accepts 无点",
			mutate:       func(fields map[string]any) { fields["accepts"] = []string{"apk"} },
			wantFragment: "accepts",
		},
		{
			name:         "accepts 大写",
			mutate:       func(fields map[string]any) { fields["accepts"] = []string{".APK"} },
			wantFragment: "accepts",
		},
		{
			name:         "accepts 空项",
			mutate:       func(fields map[string]any) { fields["accepts"] = []string{".apk", ""} },
			wantFragment: "accepts",
		},
		{
			name:         "accepts 仅一个点",
			mutate:       func(fields map[string]any) { fields["accepts"] = []string{"."} },
			wantFragment: "accepts",
		},
		{
			name:         "accepts_kind 非法值",
			mutate:       func(fields map[string]any) { fields["accepts_kind"] = "both" },
			wantFragment: "accepts_kind",
		},
		{
			name:         "accepts_kind 大写",
			mutate:       func(fields map[string]any) { fields["accepts_kind"] = "FILE" },
			wantFragment: "accepts_kind",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			fields := validManifestFields("bad-option")
			tc.mutate(fields)
			pkgDir := writeManifest(t, root, "bad-option", fields)
			writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

			packages, scanErrs := Scan(root)
			if len(packages) != 0 || len(scanErrs) != 1 {
				t.Fatalf("非法扩展字段应跳过，得到 %d 包 / %d 错误", len(packages), len(scanErrs))
			}
			if !strings.Contains(scanErrs[0].Reason, tc.wantFragment) {
				t.Errorf("Reason = %q，应包含 %q", scanErrs[0].Reason, tc.wantFragment)
			}
		})
	}
}
