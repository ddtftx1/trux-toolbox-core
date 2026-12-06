# BUG-012：文件管理器进按钮栏只有「一路滑到底」一条路，大目录下不可用

| 字段 | 值 |
|---|---|
| 级别 | **P1（可用性阻断，用户实际撞到）** |
| 状态 | ✅ 已修（复核 2026-12-06：`ui.ButtonBar` 渲染窗口 + 两侧省略号，`buttonbar_test.go`）|
| 类型 | 交互设计缺陷 |
| 责任人 | docs/KEYMAP 设计 + 实现 |
| 发现方式 | 用户真机操作发现 |

## 现象

用户原话：

> 文件管理器是怎么切换到下面那一行的选项的？我目前试过，是只能滑到文件最下方才可以切换，有没有其他切换方法，或者说根本就没做。

**答：确实没做其他入口，只有一条路。**

## 实测验证（我逐个键按过）

| 在列表上按 | 实际行为 |
|---|---|
| `↓` | 光标下移；到末项后再按才进按钮栏 |
| `↑` | 光标上移；**在首行（`../`）再按无任何反应，不回绕** |
| `→` | **完全无反应** |
| `←` | **完全无反应** |
| `Enter` | 打开当前项 |
| `Esc` | 返回上级 |

代码依据 `internal/files/model.go:338-360`：

```go
case "up":
    if m.focus == focusButtons {
        m.focus = focusList
    } else if m.cursor > 0 {
        m.cursor--          // ← 到 0 就停住，不回绕
    }
case "down":
    if m.focus == focusList {
        if m.cursor < len(m.entries) {
            m.cursor++
        } else {
            m.focus = focusButtons   // ← 唯一入口
            m.button = 0
        }
    }
case "left":
    if m.focus == focusButtons {  // ← 列表态下直接跳过
        m.button = wrapIndex(m.button-1, len(m.buttons))
    }
case "right":
    if m.focus == focusButtons {  // ← 同上
        m.button = wrapIndex(m.button+1, len(m.buttons))
    }
```

`docs/KEYMAP.md:56` 明确写了这是有意为之：

> - **K-FM-01** `←` `→` 在文件管理列表上**不做事**（不进入、不返回）。

## 为什么这是个 P1

从 `../`（`cursor=0`）到按钮栏，需要按 **`len(entries) + 1` 次 `↓`**。

实测本机器上的真实目录：

| 目录 | 条目数 | 按 ↓ 次数 |
|---|---|---|
| `~`（home） | 71 | **72 次** |
| `$PREFIX/bin` | **1070** | **1071 次** |

手机上按住方向键虽然会重复，但：

1. 滚动中看不到自己想选的那一项（列表跟着滚）；
2. 滚到底再回到目标文件，还要再按回去；
3. `$PREFIX/bin` 这种千项目录基本等于无法操作。

**而按钮栏里装着「删除、新建、多选、位置、排序、关于」——这些没有任何键盘加速键。**

现有加速键只有三个（`model.go:370-374`）：

```
Ctrl+C 复制    Ctrl+X 剪切    Ctrl+V 粘贴
```

所以「删除一个文件」这个最常见的操作，在 1000 项目录里就是要点 1000+ 次 `↓`。

## 根因：设计时只想了「怎么保证能用」，没想「怎么在手机上能忍」

键位铁律 `docs/KEYMAP.md` K-R1～R3 要求「不按字母键也能完成全部功能」，必达路径只有 `↑ ↓ ← → Enter Esc`。这个约束本身是对的（中文输入法会吞字母键）。

但设计结论是「只保留 `↓` 到底这一条路」，等于把「可达」做到了，把「可用」丢了。

## 修复方案

### 方案 A（推荐）：`→` 从列表进按钮栏

```go
case "right":
    if m.focus == focusButtons {
        m.button = wrapIndex(m.button+1, len(m.buttons))
    } else {
        m.focus = focusButtons   // ← 新增：任意位置按 → 直接进按钮栏
        m.button = 0
    }
```

返回列表已有现成路径（`↑` 在按钮栏时回列表，`model.go:339-341`），不用改。

**优点**

- 任意位置按一次 `→` 就到按钮栏，不用滑。
- 不需要新键，不违反 R1（仍只用方向键）、R2（必达路径不变）。
- 按钮栏内部的 `←→` 切按钮行为完全不变。
- 语义也说得通：`→` = 「移向旁边的控件组」。

**需要同步改文档**（走 A-13）：

```diff
- - **K-FM-01** `←` `→` 在文件管理列表上**不做事**（不进入、不返回）。
+ - **K-FM-01** `←` 在文件管理列表上不做事。`→` 从列表进入按钮栏（等价于在末项再按
+   `↓`），`←` 在按钮栏不返回列表，返回一律用 `↑`。
```

同时 `K-FM-02` 补一句：

```diff
  - **K-FM-02** 列表末项按 `↓` → 进入按钮栏：`复制` `剪切` …
+   在列表任意位置按 `→` 同样进入按钮栏（`button=0`）。两条路径等价。
```

### 方案 B：`↑` 在首行回绕到按钮栏

```go
case "up":
    if m.focus == focusButtons {
        m.focus = focusList
    } else if m.cursor > 0 {
        m.cursor--
    } else {
        m.focus = focusButtons   // ← 首行再按 ↑
        m.button = len(m.buttons) - 1
    }
```

**缺点**：用户还是得先按很多次 `↑` 到首行。只是把「向下滑到底」换成了「向上滑到顶」，治不了根。

### 方案 C：补 Ctrl 加速键（作为 A 的补充，可选）

`Ctrl+D` 删除、`Ctrl+N` 新建。

Ctrl 组合键不会被中文输入法吞掉（它们不是可打印字符），所以不违反 R1 的精神。但：

- `Ctrl+D` 在终端里常是 EOF 语义，某些终端会拦截；
- 删除有二次确认，还需要按键确认；
- 只能覆盖两三个按钮，不解决根本问题。

**建议只做 A，C 最多当锦上添花。**

### 方案 D：靠 Termux 额外键行加 Home/End

不可行。依赖用户自己改 Termux 配置，且默认额外键行不包含 Home/End（需手动添加），不能当默认方案。

## 顺带的两个相关观察

1. **按钮栏没有 `详情` 入口时靠双击空格**：`btnDetail` 在按钮栏里也有，但 `K-R2` 已允许空格×2 打开详情，所以详情不缺入口。
2. **`↑` 从按钮栏回列表会回到原光标位置**（不回 `../`）——这一点是对的，改完不要破。

## 验收判据

1. 在 71 项目录里，光标停在任意一行，按一次 `→`，底栏按钮高亮，按 `←→` 能切按钮，按 `Enter` 能执行。
2. 按钮栏里按 `↑` 能回到列表的**原光标位置**（不是 `../`）。
3. 原有的「末项按 `↓`」仍能进按钮栏（行为不变）。
4. 按钮栏内部 `←→` 不会跳出到列表。
5. `docs/KEYMAP.md` 的 K-FM-01/K-FM-02 已按 A-13 流程更新。

## 建议加的回归测试

```go
func TestRightEntersButtonBar(t *testing.T) {
	t.Parallel()
	m := newTestFilesModel(t)   // 含 3 个条目的临时目录
	m.cursor = 1
	m.focus = focusList
	m, _ = updateFiles(m, key(tea.KeyRight))
	if m.focus != focusButtons {
		t.Fatalf("→ 应进入按钮栏，实际 focus=%v", m.focus)
	}
	if m.button != 0 {
		t.Fatalf("进入按钮栏应停在第一个按钮，实际 %d", m.button)
	}
	// 回列表要回到原光标
	m, _ = updateFiles(m, key(tea.KeyUp))
	if m.focus != focusList || m.cursor != 1 {
		t.Fatalf("↑ 应回到列表原光标，实际 focus=%v cursor=%d", m.focus, m.cursor)
	}
}
```
