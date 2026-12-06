# BUG-018：无参附加包的请求把 `argv` 序列化成 `null`，违反 PACKAGING 必含字段

| 字段 | 值 |
|---|---|
| 编号 | BUG-018 |
| 级别 | P2（协议合规；严格解析的附加包会报错）|
| 发现 | 2026-12-05，FIX-02 复核 |
| 影响 | 所有 manifest 未写 `args` 的附加包请求行 |
| 状态 | ✅ 已修 / 2026-12-05 |

## 现象

无参请求的 JSON 行里出现 `"argv":null`：

```json
{"schema":1,"op":"invoke","argv":null,"env":{},"cwd":"/tmp"}
```

PACKAGING 第 4 节把 `argv` 列为**必含字段**（可为空数组）；旧附加包按数组解析时会直接报错。

## 根因

`encoding/json` 对 **nil slice** 编码为 `null`。调用方可能用零值构造 `Request`（`Argv == nil`），
或包 manifest 未写 `args`（`pkg.Args == nil`），两条路径都会得到 `null`。
旧实现直接 `json.Marshal(req)`，没有在编码入口做归一化。

## 证据

`internal/packs/protocol.go:47`：

```go
Argv []string `json:"argv"`
```

`internal/packs/protocol_test.go` 的注释也明确记录了旧行为：
“旧实现零值 Request 会让 encoding/json 输出 null，旧附加包按数组解析时可能直接报错。”

## 修复

在 `Request.normalized()` 里统一补空切片，并在 `encodeRequestLine` 编码前调用：

```go
if r.Argv == nil {
	r.Argv = []string{}
}
```

要点：

1. 只影响**编码结果**，不改变 schema；
2. 已有参数原样保留，不清空；
3. 新增可选字段（`context`）同样不改变 schema，新旧主包/附加包双向兼容。

## 验证

| 用例 | 覆盖 |
|---|---|
| `TestRequestArgvEmptyArray` / 零值 Request | 编码含 `"argv":[]`、不含 `"argv":null`；解码后非 nil |
| 同上 / 没有参数的 Scan 包 | 真实调用路径（`pkg.Args == nil`）同样输出 `[]` |
| 同上 / 已有参数保持不变 | `["--flag","值"]` 原样保留 |

## 预防

- 协议**必含字段**一律在编码入口归一化，不依赖调用方；
- 测试名写进注释，后续加字段时按同一口径处理；
- PACKAGING 第 4 节是事实源，实现变更须对照。

## 备注

本条与 BUG-016 / BUG-017 同一批修复（FIX-02），当时只建了 016/017 两条文件，本条在 2026-12-06 补录。
