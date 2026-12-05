# TruxToolbox

面向 Termux 的终端工具箱：文件管理、换源、网络 Ping/DNS、下载与附加包。
全部操作只用 `↑ ↓ ← → Enter Esc` 完成，中文输入法开着也能用。

## 已实现（v0.1.0）

- 文件管理：列表/多选/复制剪切粘贴/删除/新建/详情（目录扫描、SHA-256）/排序/位置
- 归档：zip 原生解压（GBK 文件名、zip slip、zip bomb 防护）、7z/rar/tar.gz 子进程
- 网页预览：仅监听 127.0.0.1 的本地服务器 + 关闭即释放端口；文本调用 `$EDITOR`/nano
- 换源：8 个包管理器目标、TCP 并发测速、备份 5 份、回滚
- 网络：Ping（ICMP 优先、TCP 自动回退）、DNS（8 种记录、UDP/TCP/DoH）
- 下载：HEAD/Range 续传、4 段并发、ETag 校验、失败退避、`.truxpart` 原子落盘
- 附加包：manifest 发现/校验、JSON over stdio 调用；关于页与 IME 提示设置

## 安装

```sh
apt install ./trux-toolbox-core_0.1.0-1_aarch64.deb
TruxToolbox      # 或小写别名 trux
```

查看版本：

```sh
trux --version   # TruxToolbox v0.1.0
```

## 从源码构建

编译在 GitHub Actions 完成（本机无需 Go），推 `v*` tag 或手动触发 `.github/workflows/build-deb.yml`。
本地（不推荐）流程见 `docs/PACKAGING.md` 第 5 节：

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags="-s -w -X main.version=0.1.0" \
  -o build/bin/TruxToolbox ./cmd/trux
./scripts/build-deb.sh 0.1.0
```

## 测试

```sh
go test ./...
```

## 文档

- [规格书 SPEC](docs/SPEC.md)（需求唯一事实源）
- [键位 KEYMAP](docs/KEYMAP.md)（键位唯一事实源）
- [环境事实 ENV](docs/ENV.md)
- [打包 PACKAGING](docs/PACKAGING.md)
- [实现状态 STATUS](docs/STATUS.md)

## 许可

[Apache-2.0](LICENSE)。第三方组件许可见安装后的
`$PREFIX/share/trux-toolbox/licenses/`。
