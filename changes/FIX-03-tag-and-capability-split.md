# FIX-03：tag 被移动 + capabilities 单条混用 unpack/pack

| 字段 | 值 |
|---|---|
| 编号 | FIX-03 |
| 日期 | 2026-12-05 21:00 |
| 类型 | 流程事故 + 协议缺口 |
| 发现人 | 规格方（复核 M8 交付时发现） |

## 一、事故：`v2026.12.05` 被移动，Release 被删重建

| 证据 | 值 |
|---|---|
| 远端 `refs/tags/v2026.12.05` | `6ed92cc`（**轻量 tag**，原指向 `5c91dd7`）|
| 原 tag 指向 | `5c91dd7`（12:11 的 CI run `47518357816` 构建的就是它）|
| Release `created_at` | `2026-12-05T13:19:05Z`（原为 12:1x → **旧 Release 已被删**）|
| Release 资产 | 2396760 字节（12:5x 新构建）|

**后果**：

```
v2026.12.07 -> 6c4a532   （M8 之前，无融合能力）
v2026.12.05 -> 6ed92cc   （M8 之后，有融合能力）
```

日期大的反而代码旧。用户装 `v2026.12.07` 会拿到**没有融合功能**的版本。

**处理**：

1. 新发 `v2026.12.08` → 当前 main，让最大日期对应最新代码
2. `PACKAGING.md` 第 7 节新增铁律：**已发布 tag 绝不移动 / 删重建**
3. 新增检查项：Release 资产必须能 `dpkg-deb -c` 完整解包

**为什么不回滚旧 tag**：`v2026.12.05` 的旧 Release 已被删除，资产也不可能恢复为同一二进制；强行指回只会造成「tag 与资产不匹配」。新 tag 前进是唯一干净解。

## 二、协议缺口：`formats` 被 unpack/pack 共用

**现象**：主包「压缩文件」格式屏列出了 `.cab` `.iso` 这种只能解压的项，选中后才由插件返回「不支持压缩」。

**实现方判断**：「manifest schema 限制，需要拆分 op 或扩展 schema」。

**实际情况**：**主包代码已经是对的**，不需要改 schema。

`internal/packs/capability.go:135`：

```go
if cap.Kind != capabilityKindArchive || !containsString(cap.Ops, op) {
    continue
}
```

它遍历 `pkg.Capabilities` 的**每一条**，按该条自己的 `ops` 过滤。所以只要 manifest 声明成两条就自动正确。

**修法（插件侧，0 行主包改动）**：

```json
{ "kind": "archive", "ops": ["unpack"], "formats": [ ...23 项全量... ] },
{ "kind": "archive", "ops": ["pack"],   "formats": [".tar", ".tar.bz2", ".tbz2", ".tbz",
                                            ".tar.xz", ".txz", ".tar.zst", ".tzst",
                                            ".gz", ".bz2", ".xz", ".zst"] }
```

压缩白名单取 **12 项**（tar 系 4 + 单文件编码 4 + 变体 4），`.cab` `.iso` `.arj` `.lzh` `.lha` `.wim` `.rpm` `.deb` `.cpio` `.xar` 只能解压，不进压缩屏。

**已写入**：`docs/PACKAGING.md` 4.4 节「同一 kind 可声明多条 capability」硬规则。

**待办**：插件侧 `P-EXT-03`。
