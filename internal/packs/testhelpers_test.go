// testhelpers_test.go 提供附加包测试用的临时目录、manifest 与脚本夹具。
package packs

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// validManifestFields 返回一份除 entry 所在文件外全部合法的 manifest 字段。
func validManifestFields(name string) map[string]any {
	return map[string]any{
		"schema":  1,
		"name":    name,
		"display": "示例附加包",
		"version": "0.1.0",
		"entry":   "bin/hello",
	}
}

// writeManifest 把 fields 编码为 root/dirName/manifest.json，返回包目录绝对路径。
func writeManifest(t *testing.T, root, dirName string, fields map[string]any) string {
	t.Helper()

	pkgDir := filepath.Join(root, dirName)
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("创建包目录失败：%v", err)
	}
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("编码 manifest 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, manifestFilename), data, 0o644); err != nil {
		t.Fatalf("写入 manifest 失败：%v", err)
	}
	return pkgDir
}

// writeExecFile 写入带可执行位的文件（内容不要求能被解释执行）。
func writeExecFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建文件父目录失败：%v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("写入可执行文件失败：%v", err)
	}
	// 显式 chmod，避免 umask 影响可执行位相关的断言。
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("设置可执行位失败：%v", err)
	}
}

// writeShellScript 写入一个 #!<sh> 脚本；测试机没有 sh 时跳过当前测试。
func writeShellScript(t *testing.T, path, body string) {
	t.Helper()

	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("本测试需要 sh 可执行文件：%v", err)
	}
	writeExecFile(t, path, "#!"+shell+"\n"+body)
}

// writeValidPack 写入一个能通过扫描的包（manifest + 可执行 bin/hello），返回包目录。
// order 为 0 表示不写 order 字段（取默认值）。
func writeValidPack(t *testing.T, root, dirName, name string, order int) string {
	t.Helper()

	fields := validManifestFields(name)
	if order != 0 {
		fields["order"] = order
	}
	pkgDir := writeManifest(t, root, dirName, fields)
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")
	return pkgDir
}

// writeTestPack 写入 manifest 与 bin/hello 脚本，再用 Scan 取回 Package。
func writeTestPack(t *testing.T, root, dirName, scriptBody string, timeoutSec int) Package {
	t.Helper()

	fields := validManifestFields(dirName)
	if timeoutSec > 0 {
		fields["timeout_sec"] = timeoutSec
	}
	pkgDir := writeManifest(t, root, dirName, fields)
	writeShellScript(t, filepath.Join(pkgDir, "bin", "hello"), scriptBody)

	packages, scanErrs := Scan(root)
	if len(scanErrs) != 0 {
		t.Fatalf("测试包不应有扫描错误：%v", scanErrs)
	}
	if len(packages) != 1 {
		t.Fatalf("期望扫描到 1 个包，得到 %d", len(packages))
	}
	return packages[0]
}
