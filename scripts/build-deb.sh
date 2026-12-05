#!/bin/sh
# build-deb.sh —— 按 docs/PACKAGING.md 第 5 节构建 Termux deb 包。
#
# 用法: ./scripts/build-deb.sh <version>
# 前置: 已交叉编译出 build/bin/TruxToolbox（PACKAGING 第 5 节的 Build 步骤）。
set -eu

# 固定 umask：dpkg-deb 要求 DEBIAN 目录权限在 0755..0775（0700 会直接报错），
# package-data 目录也必须 0755（PACKAGING PK-08）。调用方 umask 077 时若不固定，
# 构建会失败或装出不可遍历的目录。
umask 022

usage() {
	echo "用法: $0 <version>（例如 0.1.0）" >&2
	exit 2
}

[ $# -eq 1 ] || usage
VERSION=$1
case "$VERSION" in
'' | *[!0-9A-Za-z.+~-]*) usage ;;
esac

# Debian Policy 5.6.12：upstream_version 必须以数字开头（BUG-002）
case "$VERSION" in
[0-9]*) : ;;
*)
	echo "错误: 版本号必须以数字开头（当前 '$VERSION'），例如 0.1.0 —— 见 docs/PACKAGING.md" >&2
	exit 2
	;;
esac

# 解析脚本自身真实路径（跟随符号链接），避免经软链调用时 ROOT 指向错误目录，
# 导致后面的 rm -rf "$BUILD" 删到仓库外。
SELF=$0
case "$SELF" in
*/*) ;;
*)
	if [ -f "$SELF" ]; then
		# 以 `sh build-deb.sh` 方式调用（$0 不含路径）：相对当前目录解析。
		SELF=$(pwd)/$SELF
	else
		SELF=$(command -v -- "$SELF" 2>/dev/null || printf '%s' "$SELF")
	fi
	;;
esac
while [ -L "$SELF" ]; do
	LINK=$(readlink -- "$SELF") || {
		echo "错误: 无法解析符号链接 $SELF" >&2
		exit 1
	}
	case "$LINK" in
	/*) SELF=$LINK ;;
	*) SELF=$(dirname -- "$SELF")/$LINK ;;
	esac
done

ROOT=$(CDPATH= cd -- "$(dirname -- "$SELF")/.." && pwd)
case "$ROOT" in
'' | /)
	echo "错误: 无法确定仓库根目录（脚本：$0）" >&2
	exit 1
	;;
esac
if [ ! -d "$ROOT/pkgroot" ]; then
	echo "错误: 找不到 $ROOT/pkgroot，拒绝执行 rm -rf" >&2
	exit 1
fi

BUILD="$ROOT/build"
case "$BUILD" in
"$ROOT"/build) : ;;
*)
	echo "错误: 构建目录异常（$BUILD），拒绝执行 rm -rf" >&2
	exit 1
	;;
esac
BIN="$BUILD/bin/TruxToolbox"
PKGROOT="$BUILD/pkgroot"
PREFIX_DIR="data/data/com.termux/files/usr"
DEB="$BUILD/trux-toolbox-core_${VERSION}-1_aarch64.deb"

if [ ! -x "$BIN" ]; then
	echo "错误: 找不到可执行文件 $BIN" >&2
	echo "      请先执行 PACKAGING 第 5 节的交叉编译命令。" >&2
	exit 1
fi

# 第 1 步要 rm -rf build，而输入的二进制就在 build/ 下，先暂存到临时目录。
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT INT TERM
cp "$BIN" "$STAGE/TruxToolbox"
chmod 0755 "$STAGE/TruxToolbox"

# 1. 重建 build 目录
rm -rf "$BUILD"
mkdir -p "$PKGROOT/DEBIAN" "$PKGROOT/$PREFIX_DIR/bin"

# 2. 复制 pkgroot 内容，并放入主二进制与小写别名软链（SPEC DEB-06 / PK-08）
cp -a "$ROOT/pkgroot/." "$PKGROOT/"
cp "$STAGE/TruxToolbox" "$PKGROOT/$PREFIX_DIR/bin/TruxToolbox"
chmod 0755 "$PKGROOT/$PREFIX_DIR/bin/TruxToolbox"
ln -sfn TruxToolbox "$PKGROOT/$PREFIX_DIR/bin/trux"
mkdir -p "$PKGROOT/$PREFIX_DIR/share/trux-toolbox/packs"

# 捐赠入口的内置资源（AB-04）：配置与图片随包分发，用户可用 ~/.config 覆盖。
if [ -d "$ROOT/donate" ]; then
	mkdir -p "$PKGROOT/$PREFIX_DIR/share/trux-toolbox/donate"
	cp -a "$ROOT/donate/." "$PKGROOT/$PREFIX_DIR/share/trux-toolbox/donate/"
fi

# 3. 生成 control（字段见 PACKAGING 第 1 节）
INSTALLED_SIZE=$(du -sk "$PKGROOT" | cut -f1)
cat > "$PKGROOT/DEBIAN/control" <<EOF
Package: trux-toolbox-core
Version: ${VERSION}-1
Architecture: aarch64
Maintainer: AdroitHare8579 <ddtftx1@outlook.com>
Homepage: https://github.com/ddtftx1
Section: utils
Priority: optional
Depends: bash, coreutils, tar, gzip
Recommends: 7zip, unrar, nano, termux-api
Installed-Size: $INSTALLED_SIZE
License: Apache-2.0
Description: TruxToolbox - Termux 终端工具箱
 面向 Termux 的终端工具箱：文件管理、换源、网络诊断、下载与附加包。
EOF

# 维护脚本：PACKAGING 第 3 节原文（PK-11：不联网、不装包）。
cat > "$PKGROOT/DEBIAN/postinst" <<'EOF'
#!/data/data/com.termux/files/usr/bin/sh
set -e
PREFIX=/data/data/com.termux/files/usr
chmod 0755 "$PREFIX/bin/TruxToolbox"
# 别名软链（幂等）
ln -sf TruxToolbox "$PREFIX/bin/trux"
mkdir -p "$PREFIX/share/trux-toolbox/packs"
exit 0
EOF

cat > "$PKGROOT/DEBIAN/prerm" <<'EOF'
#!/data/data/com.termux/files/usr/bin/sh
set -e
PREFIX=/data/data/com.termux/files/usr
[ -L "$PREFIX/bin/trux" ] && rm -f "$PREFIX/bin/trux"
exit 0
EOF

# 4. 维护脚本必须可执行
chmod 0755 "$PKGROOT/DEBIAN/postinst" "$PKGROOT/DEBIAN/prerm"

# 5. 打包：-Zxz 与 --root-owner-group 缺一不可（PK-15）
dpkg-deb --root-owner-group -Zxz --build "$PKGROOT" "$DEB"

echo "已生成: $DEB"
