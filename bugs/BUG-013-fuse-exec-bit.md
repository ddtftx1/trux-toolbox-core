# BUG-013：Android 共享存储下所有文件都被判为「可执行文件」

| 字段 | 值 |
|---|---|
| 级别 | **P1（文件类型识别在 /sdcard 上全线失效）** |
| 状态 | ✅ 已修（复核 2026-12-06：`.csv`/`.img` 分类与 FUSE 0o770 不参与判定，`entry_class_test.go`）|
| 类型 | 环境适配 |
| 责任人 | 实现方（但 `docs/SPEC.md` FM-04 没写这条约束） |
| 发现方式 | 用户真机观察到「CSV 被当成可执行文件」 |

## 现象

用户原话：

> 还有个问题啊，为什么 CSV 被当做一个可执行文件

文件管理器里 `.csv` 的图标显示为 `*`（可执行标志），按 Enter 会交给系统程序执行而不是文本编辑器。

## 根因（两层，第二层更严重）

### 第一层：`.csv` 不在文本后缀白名单里

`internal/files/entry.go:67-71`：

```go
var textSuffixes = []string{
	".txt", ".md", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
	".log", ".sh", ".bash", ".py", ".go", ".js", ".ts", ".css", ".xml",
	".c", ".h", ".cpp",
}
```

**没有 `.csv`**（也没有 `.tsv` `.html` `.sql` `.rst` `.tex` `.svg` `.csv` 等等）。

### 第二层（真正的原因）：Android 共享存储给每个文件都带可执行位

`classify()` 在白名单都不匹配后，用这一条判可执行（`entry.go:134`）：

```go
if entry.Mode&0o111 != 0 {
    return KindExecutable
}
```

我在真机上实测 `/sdcard` 的文件权限：

```
$ ls -la /sdcard/Download/ | head
-rwxrwx--- 1 u0_a141 media_rw   7425866 ... 3dbf0425d90144252fc205e768b74ad8.apk
-rwxrwx--- 1 u0_a141 media_rw 102960868 ... 95212b.csv
-rwxrwx--- 1 u0_a141 media_rw        32 ... .exmu-cfg1.data
```

**每一个文件都是 `-rwxrwx---`。**

这是 Android FUSE（`/storage/emulated/0` 挂载方式）的固有行为：它不支持 POSIX 权限位，一律报告 `0o770`。所以 `entry.Mode&0o111 != 0` 在共享存储上**恒为真**。

### 合并后果

只要文件在 `/sdcard`、`/storage/emulated/0` 下，**且后缀不在 archive/web/text 三个白名单里**，就全部被判为 `KindExecutable`：

| 后缀 | 实际类型 | 被识别为 |
|---|---|---|
| `.csv` | 表格文本 | **可执行 `*`** |
| `.jpg` `.png` `.gif` `.webp` | 图片 | **可执行 `*`** |
| `.mp4` `.mkv` `.mp3` `.flac` | 音视频 | **可执行 `*`** |
| `.pdf` `.epub` `.docx` `.xlsx` | 文档 | **可执行 `*`** |
| `.apk` `.ttf` `.onnx` `.db` | 二进制数据 | **可执行 `*`** |
| `.txt` `.md` `.json` ... | 文本 | ✓ 文本（白名单命中）|
| `.zip` `.7z` `.rar` `.tar.gz` | 归档 | ✓ 归档（白名单命中）|

用户在共享存储里看到的「满屏 `*`」就是这个原因。CSV 只是他碰巧注意到的那一个。

## 影响

1. 图标全部显示 `*`，用户无法区分文件类型。
2. **Enter 分流走错**：`openCurrent()` 对 `KindExecutable` 走 `termux-open`（交给系统程序），本该用文本编辑器的 CSV / 本该用图片查看器的 JPG 全都交给系统。
3. M2 的「解压」判别不受影响（归档走后缀白名单），但 M1 的详情页、M4 的文件选择都会受影响。

## 补充：`.img` 被识别为「普通文件」的同类问题

用户追加反馈：

> 哦，还有 IMG 文件后缀，被识别为普通文件

这是同一族问题的**第三个层面**，但性质不同（不是 bug，是设计缺口）。

`.img` 在 Termux 私有目录下没有 +x 位，所以不会走 `KindExecutable`，落到 `KindFile`（图标 `-`，与 `.jpg`、`.mp4`、`.pdf`、`.apk` 完全无法区分）。

### 现有的分类体系只有 4 类

`internal/files/entry.go:59-71`：

```go
var archiveSuffixes = []string{".7z", ".zip", ".rar", ".tar.gz", ".tgz"}          // 5 个
var webSuffixes     = []string{".html", ".htm", ".xhtml", ".mht"}                  // 4 个
var textSuffixes    = []string{                                                  // 22 个
    ".txt", ".md", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
    ".log", ".sh", ".bash", ".py", ".go", ".js", ".ts", ".css", ".xml",
    ".c", ".h", ".cpp",
}
```

`docs/SPEC.md` FM-04 也只定义了 4 类 + 「其他」。**图片、音频、视频、文档（PDF/Office）、磁盘镜像、字体、模型权重，全都没有类别**，一律归「其他 → `termux-open`」。

所以 `.img` 的行为**符合 SPEC**，是实现方做对了。问题是 SPEC 本身没设计这些类别。

### 需要扩充的类别（建议）

| 新类别 | 图标 | Enter 行为 | 后缀 |
|---|---|---|---|
| `KindImage` 图片 | `p` | `termux-open`（系统图片查看器） | `.jpg .jpeg .png .gif .webp .bmp .ico .heic .avif .tiff .svg` |
| `KindAudio` 音频 | `♫` 或 `m` | `termux-open` | `.mp3 .flac .wav .ogg .m4a .aac .opus .wma` |
| `KindVideo` 视频 | `▶` 或 `v` | `termux-open` | `.mp4 .mkv .avi .mov .webm .flv .3gp .ts` |
| `KindDoc` 文档 | `#` 或 `b` | `termux-open` | `.pdf .epub .mobi .docx .xlsx .pptx .odt .ods` |
| `KindImage` 磁盘镜像 | `i` | **弹窗提示**：「磁盘镜像，需手动挂载」，给出 `mount` / `losetup` 提示 | `.img .iso .qcow2 .vdi .vhdx` |
| `KindFont` 字体 | `f` | `termux-open` | `.ttf .otf .woff .woff2` |
| `KindModel` 模型 | `&` | `termux-open`？或直接显示大小 | `.onnx .gguf .safetensors .pt .pth .bin` |

**注意**：图标字符要控制在**单列宽**（SPEC U-10），`♫` `▶` 在部分终端是双宽，建议全部用 ASCII 单字符（`p m v b i f`）。

### 是否真的需要这么多类？

这是个**需要你拍板的问题**，因为每加一类就要改 FM-01（图标表）、FM-04（分流表）、U-04（详情页显示）。

我的建议：

- **必加**：图片、音视频、文档 —— 这三类占用户真实文件的大头，不加的话列表里全是 `-`，没法用。
- **建议加**：磁盘镜像 `.img`/`.iso` —— 你正好用到了，而且「双击打开」对镜像文件是错的（`termux-open` 会失败），应该给一句提示。
- **可选**：字体、模型权重 —— 除非你经常在手机上管理这些。

如果你觉得类别太多，还有一个折中方案：**不加新 Kind，只加「类型列」的文本**（FM-01 第 5 列现在显示什么？如果显示 `-` 就改成显示后缀大写，比如 `IMG` / `JPG` / `PDF`）。这样图标仍是 `-`，但类型列一眼能看出来。改动量最小。

## 三个层面总结

| 层面 | 性质 | 修法 | 优先级 |
|---|---|---|---|
| FUSE 假 +x 位 | **真 bug** | 内容判据（ELF/shebang）| P1 |
| `.csv` 不在文本白名单 | **数据遗漏** | 补后缀 | P1 |
| 图片/音视频/文档/镜像无类别 | **设计缺口** | 扩 SPEC FM-01/FM-04 | P2（需你定范围）|

## 修复建议

### 第 1 步：先补 `docs/SPEC.md`（走 A-13）


FM-04 补一条环境约束：

```markdown
- **FM-04a（Android 共享存储）** `/sdcard`、`/storage/emulated/0` 由 FUSE 挂载，
  所有文件一律报告 `0o770`，`mode&0111 != 0` **恒为真**，不能作为可执行判据。
  可执行判定必须改用内容判据（见 FM-04b）。
- **FM-04b（可执行判定）** 仅当以下任一成立才算 `KindExecutable`：
  1. 文件头 4 字节为 `\x7fELF`（原生二进制）；
  2. 文件头 2 字节为 `#!`（脚本）。
  权限位仅作辅助参考，不作为必要条件，也不单独作为充分条件。
```

### 第 2 步：改 `classify()`

`classify()` 目前拿不到文件内容（只有 `DirEntry`）。两个改法：

**改法 A（推荐）：`ReadDir` 时按需嗅探。**

只在「白名单都没命中 + 有可执行位」时才读文件头 4 字节。共享存储里绝大多数文件都在白名单命中阶段就返回了，嗅探次数很少。

```go
// hasExecMagic 判断文件头是否像可执行文件（ELF 或 shebang）。
func hasExecMagic(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [4]byte
	n, _ := io.ReadFull(f, buf[:])
	if n >= 4 && string(buf[:4]) == "\x7fELF" {
		return true
	}
	return n >= 2 && buf[0] == '#' && buf[1] == '!'
}
```

然后 `classify` 改成：

```go
if entry.Mode&0o111 != 0 && hasExecMagic(entry.Path) {
    return KindExecutable
}
return KindFile
```

**改法 B（更省 I/O，但会漏判）：** 只要路径在 `/storage` 或 `/sdcard` 前缀下就忽略可执行位。

```go
func inSharedStorage(path string) bool {
	return strings.HasPrefix(path, "/storage/") || strings.HasPrefix(path, "/sdcard/")
}
if entry.Mode&0o111 != 0 && !inSharedStorage(entry.Path) {
    return KindExecutable
}
```

**建议 A + B 都做**：先用 B 挡掉共享存储（省 I/O），再用 A 兜住其他情况（比如 `/data/local/tmp` 上的 FUSE 挂载点）。

### 第 3 步：补齐后缀白名单

不管改法如何，`.csv` 这类文本格式都应该进 `textSuffixes`：

```go
var textSuffixes = []string{
	".txt", ".md", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
	".log", ".sh", ".bash", ".py", ".go", ".js", ".ts", ".css", ".xml",
	".c", ".h", ".cpp",
	// 新增：表格 / 文档 / 标记语言
	".csv", ".tsv", ".html", ".htm", ".sql", ".rst", ".tex", ".svg",
	".diff", ".patch", ".env", ".properties", ".gradle", ".rs", ".java",
	".kt", ".swift", ".rb", ".php", ".lua", ".pl", ".r", ".m", ".scala",
}
```

同时建议加一个「常见二进制/媒体后缀」白名单，直接归 `KindFile`，避免落到可执行判定：

```go
var binarySuffixes = []string{
	".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".ico",
	".mp3", ".flac", ".wav", ".ogg", ".m4a", ".aac",
	".mp4", ".mkv", ".avi", ".mov", ".webm", ".flv",
	".pdf", ".epub", ".mobi", ".docx", ".xlsx", ".pptx", ".odt",
	".apk", ".apks", ".xapk", ".ipa", ".deb", ".rpm", ".msi",
	".ttf", ".otf", ".woff", ".woff2", ".onnx", ".gguf", ".bin", ".db", 
}
```

放在 `textSuffixes` 检查之后、可执行判定之前。

### 第 4 步：`openCurrent()` 的分流也要跟着改

现在：

```go
func (m *Model) openCurrent() tea.Cmd {
    entry := ...
    if entry.Kind == KindArchive { ... }
    if IsTextPath(entry) { return m.openEditor(entry.Path) }
    return m.openExternal(entry.Path)
}
```

`IsTextPath` 现在依赖 `KindText` 与「无后缀 + LooksLikeText」。补了白名单后 CSV 会自动走编辑器，这一条不用再改。但建议加一条兜底：**`KindFile` 且 `LooksLikeText` 为真时也用编辑器**，避免 `.csv` 之外的未知文本格式又被打到 `termux-open`。

## 验收判据

1. `/sdcard/Download/95212b.csv` 在文件管理器里图标是 `-`，Enter 打开的是文本编辑器。
2. 同一目录下的 `.jpg` `.mp4` `.pdf` 图标都是 `-`，不再出现 `*`。
3. `$PREFIX/bin` 里的真实 ELF 二进制仍然是 `*`。
4. `$PREFIX/bin` 里的 shell 脚本（以 `#!` 开头）仍然是 `*`。
5. `/sdcard` 下真实带 +x 位的脚本（如果有）判为 `*`（内容判据兜住）。

## 建议加的测试

```go
func TestClassifySharedStorageFuseModes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	csv := filepath.Join(dir, "data.csv")
	if err := os.WriteFile(csv, []byte("a,b\n1,2\n"), 0o777); err != nil {
		t.Fatal(err)
	}
	// 模拟 FUSE：所有文件都有 +x 位，但内容是文本
	e, err := NewEntry(csv, mustLstat(t, csv))
	if err != nil {
		t.Fatal(err)
	}
	if e.Kind != KindText {
		t.Fatalf(".csv 应判为文本，实际 %v", e.Kind)
	}

	jpg := filepath.Join(dir, "a.jpg")
	os.WriteFile(jpg, []byte{0xFF, 0xD8, 0xFF, 0xE0}, 0o777)
	e, _ = NewEntry(jpg, mustLstat(t, jpg))
	if e.Kind == KindExecutable {
		t.Fatalf(".jpg 不应判为可执行（FUSE 假 +x）")
	}

	script := filepath.Join(dir, "run.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho hi\n"), 0o777)
	e, _ = NewEntry(script, mustLstat(t, script))
	if e.Kind != KindText {
		t.Fatalf(".sh 应为文本/归档脚本，实际 %v", e.Kind)
	}
}
```

注意 `.sh` 在白名单里，会先判成 `KindText`——这是对的（用编辑器打开）。
