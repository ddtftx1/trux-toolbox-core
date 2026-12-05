// installed_test.go 覆盖 ScanInstalled：有效/无效/重复包列表与 Scan 兼容（PN-01/PN-02/PK-05）。
package packs

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestScanInstalledMix 覆盖有效、重复、清单损坏、缺 entry、缺 manifest 与散落文件。
func TestScanInstalledMix(t *testing.T) {
	root := t.TempDir()

	// 生效包：good（order 100）、good2（order 50）。
	writeValidPack(t, root, "good", "good", 100)
	writeValidPack(t, root, "good2", "good2", 50)
	// 同名重复：good-dup 的 order=10 更小，按 PACKAGING 4.3 它才是生效项。
	writeValidPack(t, root, "good-dup", "good", 10)
	// 清单损坏（schema=2）。
	brokenFields := validManifestFields("broken")
	brokenFields["schema"] = 2
	writeManifest(t, root, "broken", brokenFields)
	// 缺 manifest.json。
	if err := os.MkdirAll(filepath.Join(root, "nomanifest"), 0o755); err != nil {
		t.Fatalf("创建空包目录失败：%v", err)
	}
	// 清单有效但 entry 文件不存在。
	writeManifest(t, root, "noentry", validManifestFields("noentry"))
	// packs 目录下散落的普通文件不是包，必须忽略。
	if err := os.WriteFile(filepath.Join(root, "stray.txt"), []byte("not a pack"), 0o644); err != nil {
		t.Fatalf("写入散落文件失败：%v", err)
	}

	installed, scanErrs := ScanInstalled(root)

	wantOrder := []string{"good-dup", "good2", "broken", "good", "noentry", "nomanifest"}
	if len(installed) != len(wantOrder) {
		t.Fatalf("Installed 数量 = %d，期望 %d：%+v", len(installed), len(wantOrder), installed)
	}
	var gotOrder []string
	for _, item := range installed {
		gotOrder = append(gotOrder, item.DirName)
	}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Errorf("Installed 顺序 = %v，期望 %v", gotOrder, wantOrder)
	}

	// 生效包按 order/name 排在最前。
	first := installed[0]
	if first.Package == nil || first.Duplicate || first.Err != nil {
		t.Fatalf("生效项 good-dup 状态异常：%+v", first)
	}
	if first.Package.Name != "good" || first.Package.Order != 10 {
		t.Errorf("生效项 = name %q / order %d，期望 good / 10", first.Package.Name, first.Package.Order)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatalf("获取绝对路径失败：%v", err)
	}
	if want := filepath.Join(absRoot, "good-dup"); first.Dir != want {
		t.Errorf("Installed.Dir = %q，期望 %q", first.Dir, want)
	}
	if second := installed[1]; second.Package == nil || second.Package.Name != "good2" {
		t.Errorf("第二个生效项异常：%+v", second)
	}

	// 清单损坏：Package 为 nil，Err 指向 schema 原因。
	broken := installed[2]
	if broken.Package != nil || broken.Err == nil {
		t.Fatalf("清单损坏项应 Package=nil 且 Err!=nil：%+v", broken)
	}
	if !strings.Contains(broken.Err.Reason, "schema") {
		t.Errorf("broken.Err.Reason = %q，应说明 schema 问题", broken.Err.Reason)
	}

	// 同名重复：Package 为 nil、Duplicate=true、Err 指向生效目录。
	duplicate := installed[3]
	if duplicate.Package != nil || duplicate.Err == nil || !duplicate.Duplicate {
		t.Fatalf("重复项状态异常：%+v", duplicate)
	}
	if !strings.Contains(duplicate.Err.Reason, "重复") || !strings.Contains(duplicate.Err.Reason, "good-dup") {
		t.Errorf("重复原因 = %q，应包含「重复」与生效目录 good-dup", duplicate.Err.Reason)
	}

	// 缺 entry 与缺 manifest 都进 Installed。
	if noEntry := installed[4]; noEntry.Package != nil || noEntry.Err == nil ||
		!strings.Contains(noEntry.Err.Reason, "不存在") {
		t.Errorf("缺 entry 项异常：%+v", noEntry)
	}
	if noManifest := installed[5]; noManifest.Package != nil || noManifest.Err == nil ||
		!strings.Contains(noManifest.Err.Reason, "manifest") {
		t.Errorf("缺 manifest 项异常：%+v", noManifest)
	}

	// ScanError 全量返回：损坏 + 缺 manifest + 重复 + 缺 entry。
	if len(scanErrs) != 4 {
		t.Errorf("ScanError 数量 = %d，期望 4：%v", len(scanErrs), scanErrs)
	}

	// Scan 兼容：只返回生效且有效的包，错误集合与 ScanInstalled 一致。
	packages, scanErrsFromScan := Scan(root)
	var names []string
	for _, pkg := range packages {
		names = append(names, pkg.Name)
	}
	if want := []string{"good", "good2"}; !reflect.DeepEqual(names, want) {
		t.Errorf("Scan 生效包 = %v，期望 %v", names, want)
	}
	if len(scanErrsFromScan) != len(scanErrs) {
		t.Errorf("Scan 错误数 = %d，期望与 ScanInstalled 一致 %d", len(scanErrsFromScan), len(scanErrs))
	}
}

// TestScanInstalledDuplicateTie 覆盖同 order 时按目录名取生效项。
func TestScanInstalledDuplicateTie(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"a", "b"} {
		writeValidPack(t, root, dir, "dup", 100)
	}

	installed, scanErrs := ScanInstalled(root)
	if len(installed) != 2 || len(scanErrs) != 1 {
		t.Fatalf("期望 2 条 Installed / 1 个错误，得到 %d / %d：%v", len(installed), len(scanErrs), scanErrs)
	}
	if installed[0].DirName != "a" || installed[0].Package == nil {
		t.Errorf("同 order 应按目录名取 a 生效：%+v", installed[0])
	}
	if installed[1].DirName != "b" || !installed[1].Duplicate || installed[1].Package != nil {
		t.Errorf("b 应标重复且 Package=nil：%+v", installed[1])
	}
}

// TestScanInstalledNoDir 覆盖 packs 目录不存在/空路径的边界。
func TestScanInstalledNoDir(t *testing.T) {
	installed, scanErrs := ScanInstalled(filepath.Join(t.TempDir(), "not-installed"))
	if len(installed) != 0 || len(scanErrs) != 0 {
		t.Errorf("目录不存在应返回空且无错误，得到 %v / %v", installed, scanErrs)
	}

	installed, scanErrs = ScanInstalled("")
	if len(installed) != 0 || len(scanErrs) != 0 {
		t.Errorf("空路径应返回空且无错误，得到 %v / %v", installed, scanErrs)
	}
}

// TestScanInstalledSymlinkDir 覆盖指向目录的符号链接仍被当作包目录。
func TestScanInstalledSymlinkDir(t *testing.T) {
	parent := t.TempDir()
	writeValidPack(t, parent, "real", "linked", 100)

	root := t.TempDir()
	link := filepath.Join(root, "linked")
	if err := os.Symlink(filepath.Join(parent, "real"), link); err != nil {
		t.Skipf("本测试需要符号链接支持：%v", err)
	}

	installed, scanErrs := ScanInstalled(root)
	if len(scanErrs) != 0 {
		t.Fatalf("符号链接包不应有扫描错误：%v", scanErrs)
	}
	if len(installed) != 1 {
		t.Fatalf("期望 1 条 Installed，得到 %d", len(installed))
	}
	item := installed[0]
	if item.DirName != "linked" || item.Package == nil {
		t.Fatalf("符号链接包应生效：%+v", item)
	}
	if item.Dir != link {
		t.Errorf("Installed.Dir = %q，期望 %q", item.Dir, link)
	}
	if _, err := os.Stat(item.Package.EntryPath()); err != nil {
		t.Errorf("符号链接包的 entry 不可用：%v", err)
	}
}
