# BUG-009：t.Setenv 与并行测试共存，存在 flake 隐患

| 字段 | 值 |
|---|---|
| 级别 | P3 |
| 状态 | 待修 |
| 类型 | 测试健壮性 |
| 责任人 | 实现方 |

## 现象

`internal/app/app_test.go` 的 `TestFirstRunIMEHint`：

```go
func TestFirstRunIMEHint(t *testing.T) {
	// 本用例需要真实走 New/loadConfig，故不能并行使用 Setenv。
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())   // ← 改进程级环境变量
	m := New("0.1.0")
	...
}
```

注释已经意识到「不能并行」，但**同包的其他测试全都 `t.Parallel()`**：

```go
func TestViewLayoutNeverOverflows(t *testing.T) {
	t.Parallel()
	...
}
```

## 为什么现在是绿的

Go 的并行测试调度：`t.Parallel()` 的测试会暂停，等所有**非并行**测试跑完才恢复。所以 `TestFirstRunIMEHint` 先跑完，并行测试才启动，串行上没冲突。

## 隐患在哪

1. `t.Setenv` 在测试结束后才恢复原值。如果将来有人把某条测试从并行改成串行并放在 `TestFirstRunIMEHint` 之前，或者用 `-shuffle` 跑，顺序就变了。
2. 更实际的风险：M5 的 `TestXxxSettings` 很可能也要 `New()`，但 `New()` 内部读 `os.UserConfigDir()`，依赖 `HOME` / `XDG_CONFIG_HOME`。**每多一条依赖环境变量的测试，冲突面就翻一倍。**
3. `go test -race` 对 `t.Setenv` 本身是安全的，但如果测试内启动 goroutine 读 `os.Getenv`，就会触发真实的 data race。

## 实测现状

目前 `go test ./...` 与 `go test -count=1 ./...` 均绿（我跑过两遍）。**这不是「现在有 bug」，而是「现在没炸但埋了雷」。**

## 修复建议

把「依赖环境变量」变成「依赖可注入路径」。两步：

### 第 1 步：`configDir` 拆出可测版本

`internal/app/config.go` 现在：

```go
func configDir() (string, error) {
	base, err := os.UserConfigDir()
	...
}
```

改成：

```go
func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return "", homeErr
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, configDirName), nil
}

// cconfigDirWith 是 configDir 的可测试版本：base 由调用方给定。
func configDirWith(base string) string {
	return filepath.Join(base, configDirName)
}
```

### 第 2 步：`New` 拆出一个接受 dir 的构造函数

```go
func New(version string) Model {
	dir, err := configDir()
	if err != nil {
		return newWithConfigDir(version, "", err)
	}
	return newWithConfigDir(version, dir, nil)
}

// newWithConfigDir 是 New 的可测试版本，dir 由调用方给出（测试用 t.TempDir()）。
func newWithConfigDir(version, dir string, dirErr error) Model {
	m := Model{version: version, width: 80, height: 24, imeHint: true}
	if dirErr != nil || dir == "" {
		m.notice = noticeNoConfigDir
		return m
	}
	m.configDir = dir
	m.imeHint = *loadConfig(dir).UI.IMEHintEnabled
	return m
}
```

测试改成：

```go
func TestFirstRunIMEHint(t *testing.T) {
	t.Parallel()                          // ← 现在可以并行了
	m := newWithConfigDir("0.1.0", t.TempDir(), nil)
	...
}
```

这样整个包再无 `t.Setenv`，`-shuffle` / `-race` 都可以放心用。

## 为什么不现在就当 P1

因为它**现在完全正确**。P3 的定义就是「不阻塞、但会让后续里程碑踩坑」。M5 加设置屏时如果不解决，就会遇到「两条测试互相污染 XDG_CONFIG_HOME」的间歇性失败，那时排查成本远高于现在改。

## 验收判据

- `internal/app` 包内 `grep -rn 't.Setenv'` 无命中。
- `go test -count=1 -race -shuffle=on ./...` 绿。
- `TestFirstRunIMEHint` 改成 `t.Parallel()` 后仍绿。
