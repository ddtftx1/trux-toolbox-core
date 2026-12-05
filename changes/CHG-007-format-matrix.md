# CHG-007：归档格式能力矩阵 + 校验哈希算法扩充

| 字段 | 值 |
|---|---|
| 编号 | CHG-007 |
| 日期 | 2026-12-05 |
| 状态 | **已拍板** |
| 来源 | 用户口头：主包支持市面上主流全格式；VF 加哈希算法 |
| 影响 | `internal/archive`、`internal/xd`、`internal/vf`、`internal/files` |

## 一、已写入 docs

| 文档 | 改动 |
|---|---|
| `docs/SPEC.md` 第 5 章 | AR-01 改为**能力矩阵**（解压 12 类 / 压缩 9 类）；AR-04 外部工具清单重写；**新增 AR-07**（RAR 压缩不支持 + 四条依据）；**新增 AR-08** |
| `docs/SPEC.md` 第 15 章 | VF-03 算法扩到 4 种 + 长度自动识别；VF-04 结果页加 `换算法` 按钮 |
| `docs/CHANGELOG-SPEC.md` | +2 行 |

## 二、格式矩阵（摘要）

**解压**：zip 系（含 apk/jar/war/aab/docx/xlsx/epub/odt/whl）、7z、rar/rar5、tar、tar.{gz,bz2,xz,zst}、单文件 {gz,bz2,xz,zst,lz4}、7zz 兜底的其它（cab/iso/arj/lzh/lha/cpio/xar/wim/rpm/deb）

**压缩**：zip、7z、tar、tar.{gz,bz2,xz,zst}、单文件 {gz,bz2,xz,zst}、**rar 不支持**

## 三、RAR 压缩为什么不做的实证

| 检查 | 结果 |
|---|---|
| `rarlinux-arm-6.24.tar.gz` | **HTTP 404** |
| RARLAB 下载页现有 Linux 包 | 只有 `rarlinux-x64-723.tar.gz` |
| RARLAB 现有 ARM 包 | 只有 `rarmacos-arm64-*.tar.gz`（macOS，非 Linux） |
| `pkg` 源 | 无 `rar` 包，只有 `unrar` |
| `7zz` 写 RAR | 不支持 |

因此 AR-07 要求：UI 中**不列出** rar 压缩选项（不是灰显）。

## 四、实现要点

1. `archive.Format` 从 4 个枚举扩成带能力位的表：`{ext, format, canExtract, canCompress, deps}`。
2. `DetectFormat` 需要按**最长后缀优先**匹配（`.tar.gz` 先于 `.gz`，`.tar.zst` 先于 `.zst`）。
3. zip 变体（apk/jar/docx…）不新增 Format，仍走 `Zip`。
4. 单文件压缩（`.gz` 等）产出的是**单文件流**，解压后是无名数据 → 输出名取去掉扩展名的部分；**不得**把它当 tar 处理。
5. VF：哈希由 `sha256.New()` 改为按算法工厂生成；长度识别表 `{32:MD5, 40:SHA1, 64:SHA256, 128:SHA512}`。
6. VF 结果页 `换算法` 直接重算，不必重新选文件。

## 五、验收

| # | 用例 | 期望 |
|---|---|---|
| 1 | 压 `.tar.zst` 再解 | 内容一致，后缀不被误判为 `.zst` |
| 2 | 解 `.apk` | 识别为 zip，正常列出 |
| 3 | 解 `.rar` | 用 unrar，正常 |
| 4 | 压缩格式屏 | **没有** rar 项 |
| 5 | 缺 `7zz` 时选 7z | 灰显 + 显示 `pkg install 7zip` |
| 6 | 缺 `lz4` 时解 `.lz4` | 灰显 + 显示 `pkg install lz4` |
| 7 | VF 粘贴 32 位 hex | 自动切 MD5 并提示 |
| 8 | VF 粘贴 128 位 hex | 自动切 SHA-512，结果页折行不截断 |
| 9 | VF 粘贴 63 位 | 红字「不是有效的哈希」，不切算法 |