# BUG-003：dismissIMEHint 用全新 config 覆盖整个配置文件

| 字段 | 值 |
|---|---|
| 级别 | P2 |
| 状态 | 待修 |
| 类型 | 数据丢失隐患 |
| 责任人 | 实现方 |

## 现象

`internal/app/app.go` 第 151-162 行：

```go
func (m *Model) dismissIMEHint() {
	m.imeHint = false
	disabled := false
	cfg := config{UI: UISettings{IMEHintEnabled: &disabled}}   // ← 全新对象
	if m.configDir == "" {
		m.notice = noticeNoConfigDir
		return
	}
	if err := saveConfig(m.configDir, cfg); err != nil {        // ← 全量覆盖写
		m.notice = noticeConfigSaveFailedPrefix + err.Error()
	}
}
```

注意：它构造了一个**只带 `UI.IMEHintEnabled` 一个字段的全新 `config`**，然后整份写回。

## M0 阶段为何没暴露

`internal/app/config.go` 目前只有一个字段：

```go
type config struct {
	UI UISettings `json:"ui"`
}
type UISettings struct {
	IMEHintEnabled *bool `json:"ime_hint_enabled"`
}
```

所以“覆盖整个文件”与“只改一个字段”效果相同，测试 `TestFirstRunIMEHint` 也是全绿的。

## 为什么这是 P2

M5 要在 `config.json` 里加设置项（`docs/SPEC.md` 的 NG/DEB 章节、`prompts/M5-packs-about.md` 都提到了设置屏）。一旦 `config` 结构体变成：

```go
type config struct {
	UI     UISettings     `json:"ui"`
	Mirror MirrorSettings `json:"mirror"`   // ← M3 要加
	DL     DownloadConfig `json:"download"` // ← M4 要加
}
```

用户第一次关闭 IME 提示时，`saveConfig(dir, config{UI:{...}})` 会把 `mirror` 和 `download` 整段**写成零值**。用户的换源镜像和下载目录设置会静默丢失，且没有任何报错。

这类 bug 的特征是：**当前测试全绿，加完下一个字段当天就炸，而且丢的数据不可恢复。**

## 修复建议

改成「读-改-写」，只发改动的那一个字段：

```go
func (m *Model) dismissIMEHint() {
	m.imeHint = false
	if m.configDir == "" {
		m.notice = noticeNoConfigDir
		return
	}
	cfg := loadConfig(m.configDir)   // ← 先读，保留其他字段
	disabled := false
	cfg.UI.IMEHintEnabled = &disabled
	if err := saveConfig(m.configDir, cfg); err != nil {
		m.notice = noticeConfigSaveFailedPrefix + err.Error()
	}
}
```

## 建议追加的回归测试

在 `internal/app/config_test.go` 里加一条，保证以后加字段不会回退：

```go
func TestSaveConfigPreservesUnknownFields(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// 模拟 M3/M4 写入的其他字段
	seed := `{"ui":{"ime_hint_enabled":true},"mirror":{"current":"tuna"}}`
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := loadConfig(dir)
	disabled := false
	cfg.UI.IMEHintEnabled = &disabled
	if err := saveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, configFileName))
	if !strings.Contains(string(data), "tuna") {
		t.Fatalf("保存 IME 开关时丢了其他字段: %s", data)
	}
}
```

注意：这个测试在 M0 的 `config` 结构体下**会失败**（因为 `mirror` 字段会被 `json.Unmarshal` 丢弃），所以要么现在就加 `mirror` 字段占位，要么把这条测试推迟到 M3 再加。两者都行，但**不能不加**。

## 验收判据

- 读取一个含未知字段的 `config.json`，只改 `ui.ime_hint_enabled` 后写回，未知字段仍在。
- `TestFirstRunIMEHint` 仍然绿。
