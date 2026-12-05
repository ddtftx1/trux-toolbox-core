# BUG-005：dismissIMEHint 指针接收者被值接收者方法调用

| 字段 | 值 |
|---|---|
| 级别 | P3 |
| 状态 | 待修 |
| 类型 | 代码健壮性 / 隐蔽依赖 |
| 责任人 | 实现方 |

## 现象

`internal/app/app.go`：

```go
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {   // ← 值接收者
	...
	if m.imeHint {
		if key == "enter" || key == "esc" {
			m.dismissIMEHint()                                  // ← 调指针方法
		}
		return m, nil
	}
	...
}

func (m *Model) dismissIMEHint() { ... }                            // ← 指针接收者
```

## 为何现在能工作

Go 的自动取地址规则：`m` 是 `handleKey` 的局部副本，它是**可寻址的**，所以 `m.dismissIMEHint()` 被编译器自动转成 `(&m).dismissIMEHint()`，修改的是这个局部副本，然后 `return m, nil` 把副本返回。链路恰好闭合。

## 为什么仍要改

这个正确性完全依赖两个不明显的细节：

1. `m` 必须是可寻址的局部变量（不能是 `tea.Model` 接口值、不能是函数返回值临时值）。
2. `handleKey` 必须在修改后 `return m`。

任意一条被后续改动破坏，`dismissIMEHint` 就变成静默无效——**编译通过，测试可能也通过，但配置不写盘**。

具体危险场景（M1 很可能出现）：

```go
// 假设 M1 把 handleKey 拆成闭包
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	apply := func() { m.dismissIMEHint() }   // 闭包捕获副本
	apply()
	return m, nil                            // 仍然闭合，但已经很脆
}

// 或传给 tea.Cmd 异步执行
func (m Model) handleKey(...) {
	return m, func() tea.Msg {
		m.dismissIMEHint()   // ← 在另一个 goroutine 里改副本，完全无效且 race
		return nil
	}
}
```

## 修复建议

二选一，推荐方案 A。

### 方案 A：`handleKey` 改成指针接收者（推荐）

```go
func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
```

同步把 `Update` 改为：

```go
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)   // m 可寻址，自动取址
	default:
		return m, nil
	}
}
```

bubbletea 的 `Model` 接口要求 `Update` 是值接收者，这没问题——关键是 `handleKey` 内部所有修改都走同一份实例。

### 方案 B：`dismissIMEHint` 返回修改后的 Model

```go
func (m Model) dismissIMEHint() Model {
	m.imeHint = false
	...
	return m
}

// 调用处
if key == "enter" || key == "esc" {
	m = m.dismissIMEHint()
}
```

更显式，但改动量更大（`handleMainKey` / `handleModalKey` 也要统一）。

## 验收判据

- `go vet ./...` 无输出（vet 的 `copylocks` 检查不到这类，但仍要过）
- `TestFirstRunIMEHint` 绿
- 新增一条测试：直接调 `dismissIMEHint` 后检查 `m.imeHint == false` **且**配置文件已写入（现在就能写，但改完接收者后必须仍然能写）
