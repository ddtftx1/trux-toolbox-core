# 打包规范（PACKAGING）— deb 结构与构建流程

> 依据 ENV E-06 的实测限制。任何违反本文的打包脚本，**dpkg 会直接拒绝安装或装完不能运行**。

---

## 1. 包信息

| 项 | 值 |
|---|---|
| 包名 | `trux-toolbox-core` |
| 版本 | `0.1.0`，deb 版本串 `0.1.0-1` |
| 架构 | `aarch64`（**不是** arm64） |
| 分区 | `utils` |
| 维护者 | `AdroitHare8579 <ddtftx1@outlook.com>` |
| 主页 | `https://github.com/ddtftx1` |
| 许可 | `Apache-2.0` |

### Depends / Recommends

```
Depends: bash, coreutils, tar, gzip
Recommends: 7zip, unrar, nano, termux-api
```

- `tar`/`gzip` 必需：tar.gz 解压走外部命令（SPEC AR-04）。
- `7zip`/`unrar` 放 `Recommends`：缺失时降级提示（SPEC AR-05），不阻断安装。
- `nano` 放 `Recommends`：编辑功能用（SPEC ED-01/02），用户可能已装 `vim`。
- **`termux-api` 放 `Recommends` 而不是 `Depends`**：它是 Termux 的 APK 配套包，部分用户环境装不上，阻断安装会劝退。缺失时按 SPEC AB-03 降级。

---

## 2. 目录布局

```
pkgroot/
└── data/data/com.termux/files/usr/
    ├── bin/
    │   ├── TruxToolbox          # 主二进制（0755）
    │   └── trux -> TruxToolbox  # 小写别名软链
    └── share/
        └── trux-toolbox/
            ├── packs/           # 附加包发现目录（SPEC PK-01）
            │   └── .keep
            └── licenses/        # 第三方许可全文
                ├── UnRAR.txt
                └── Apache-2.0.txt
```

**DEBIAN 目录（不进 pkgroot 的内容区）：**

```
DEBIAN/
├── control
├── postinst
├── prerm
└── conffiles      # 无，本项目不装配置文件到 $PREFIX
```

### 关键约束

- **PK-07** deb 内所有路径必须以 `./data/data/com.termux/files/usr/` 开头（ENV E-06）。写到 `./usr/bin` 会装到 `/usr/bin`，Termux 无权写。
- **PK-08** 二进制必须 `0755`，且 `package-data` 目录 `0755`。
- **PK-09** 用户配置一律落 `~/.config/trux-toolbox/`、状态落 `~/.local/state/trux-toolbox/`，**绝不写 `$PREFIX`**（保证卸载不丢配置、升级不覆盖）。
- **PK-10** 命令名 `TruxToolbox`（大小写不敏感是用户诉求，但 Linux 文件系统敏感，故用软链 `trux` 兜底，见 SPEC DEB-06）。

---

## 3. 维护脚本

### postinst

```sh
#!/data/data/com.termux/files/usr/bin/sh
set -e
PREFIX=/data/data/com.termux/files/usr
chmod 0755 "$PREFIX/bin/TruxToolbox"
# 别名软链（幂等）
ln -sf TruxToolbox "$PREFIX/bin/trux"
mkdir -p "$PREFIX/share/trux-toolbox/packs"
exit 0
```

### prerm

```sh
#!/data/data/com.termux/files/usr/bin/sh
set -e
PREFIX=/data/data/com.termux/files/usr
[ -L "$PREFIX/bin/trux" ] && rm -f "$PREFIX/bin/trux"
exit 0
```

**PK-11** 禁止在 postinst 里做联网、装包、改 `sources.list`。用户环境可能离线。

---

## 4. 附加包 manifest 规范

路径：`$PREFIX/share/trux-toolbox/packs/<name>/manifest.json`

```json
{
  "schema": 1,
  "name": "hello",
  "display": "示例附加包",
  "version": "0.1.0",
  "entry": "bin/hello",
  "args": [],
  "timeout_sec": 30,
  "order": 100,
  "requires": []
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `schema` | 是 | 固定 `1`，不匹配则主包跳过并记日志 |
| `name` | 是 | 唯一标识，正则 `^[a-z][a-z0-9-]{1,31}$` |
| `display` | 是 | 主菜单显示名（可中文） |
| `version` | 是 | 语义化版本 |
| `entry` | 是 | **相对包目录**的可执行文件路径，不得含 `..` |
| `args` | 否 | 启动参数数组 |
| `timeout_sec` | 否 | 默认 30 |
| `order` | 否 | 主菜单排序，默认 100，升序 |
| `requires` | 否 | 依赖的外部命令名数组，缺失时该项灰显 `* 缺少 <cmd>` |

### 调用协议（JSON over stdio）

请求（主包 → 附加包，写一行）：

```json
{"schema":1,"op":"invoke","argv":["--flag"],"env":{"TERM":"xterm-256color"},"cwd":"/data/data/com.termux/files/home"}
```

响应（附加包 → 主包，写一行）：

```json
{"schema":1,"ok":true,"exit":0}
```

或

```json
{"schema":1,"ok":false,"exit":1,"error":"invalid uuid"}
```

- **PK-12** 附加包可以通过 stdout 自由输出 ANSI 内容（它会拿到真实 TTY），但**必须**在退出前输出最后一行 JSON 作为结果行。
- **PK-13** 主包必须在超时后 `SIGTERM`，5 秒后再 `SIGKILL`。
- **PK-14** 附加包崩溃（非 0 退出且无结果行）→ 主包显示错误屏，含 stderr 尾部 20 行。

---

## 5. 构建流程

### 本地（不推荐）

```sh
cd trux-toolbox-core
./scripts/build-deb.sh 0.1.0
```

脚本必须做到：
1. `rm -rf build && mkdir -p build/pkgroot/DEBIAN`
2. 复制 `pkgroot` 内容（见第 2 节）
3. 生成 `control`（`Installed-Size: $(du -sk build/pkgroot | cut -f1)`）
4. `chmod 0755 build/pkgroot/DEBIAN/{postinst,prerm}`
5. 打包：

```sh
dpkg-deb --root-owner-group -Zxz --build build/pkgroot \
  build/trux-toolbox-core_0.1.0-1_aarch64.deb
```

### GitHub Actions（默认路径）

触发：推送 `v*` tag 或手动 `workflow_dispatch`。

```yaml
name: build-deb
on:
  push:
    tags: ['v*']
  workflow_dispatch:
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.22' }
      - name: Build
        run: |
          CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
            go build -trimpath -ldflags="-s -w -X main.version=${GITHUB_REF_NAME#v}" \
            -o build/bin/TruxToolbox ./cmd/trux
      - name: Test
        run: go test ./...
      - name: Package
        run: ./scripts/build-deb.sh "${GITHUB_REF_NAME#v}"
      - uses: actions/upload-artifact@v4
        with: { name: deb, path: build/*.deb }
      - uses: softprops/action-gh-release@v2
        if: startsWith(github.ref, 'refs/tags/')
        with: { files: build/*.deb }
```

- **PK-15** `-Zxz` 与 `--root-owner-group` 缺一不可（ENV E-06）。
- **PK-16** `-X main.version=...` 是版本注入的唯一渠道；代码里必须 `var version = "dev"`。
- **PK-17** CI 必须跑 `go test ./...`，测试失败不产物。

---

## 6. 安装与验收

```sh
apt install ./trux-toolbox-core_0.1.0-1_aarch64.deb
TruxToolbox            # 或 trux
```

**安装验收清单（每次发版必须全过）：**

| # | 检查 | 命令 / 动作 |
|---|---|---|
| 1 | 二进制存在且可执行 | `ls -l $PREFIX/bin/TruxToolbox` |
| 2 | 软链生效 | `trux --version` |
| 3 | TUI 起得来、顶底栏各 1 行 | 启动后目视 |
| 4 | **DNS 能解析**（E-04 的验证） | 换源测速不报「无法解析」 |
| 5 | 未授权存储分支正确 | 位置屏显示 `* 未授权存储` |
| 6 | 卸载干净 | `apt remove trux-toolbox-core` 后 `$PREFIX/bin/TruxToolbox` 消失，`~/.config/trux-toolbox` 保留 |
| 7 | 升级不覆盖用户配置 | 装 0.1.0 → 改设置 → 装 0.1.1 → 设置仍在 |

---

## 7. 发布检查表

- [ ] `docs/STATUS.md` 与代码一致
- [ ] `go test ./...` 全绿
- [ ] `go vet ./...` 无警告
- [ ] `gofmt -l .` 输出为空
- [ ] `docs/SPEC.md` 的 NG 清单无违反
- [ ] 版本号在三处一致：`git tag`、`control`、`-X main.version`
- [ ] `licenses/` 下 UnRAR.txt 存在（发行 rar 支持就必须有）
- [ ] deb 安装到干净环境（或 Termux 新用户）能跑