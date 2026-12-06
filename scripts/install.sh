#!/usr/bin/env sh
set -eu

REPO="fireinrain/asmroner"
BIN="asmroner"

log() { printf '%s\n' "$*"; }
die() { printf '错误: %s\n' "$*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || die "需要 curl"
command -v tar >/dev/null 2>&1 || die "需要 tar"

case "$(uname -s)" in
	Darwin) goos="darwin" ;;
	Linux) goos="linux" ;;
	*) die "不支持的系统: $(uname -s)，Windows 请使用 install.ps1" ;;
esac

case "$(uname -m)" in
	x86_64 | amd64) goarch="amd64" ;;
	arm64 | aarch64) goarch="arm64" ;;
	*) die "不支持的架构: $(uname -m)" ;;
esac

version="${ASMRONER_VERSION:-}"
if [ -z "$version" ]; then
	version="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" |
		awk -F'"' '/"tag_name"/ { print $4; exit }')"
fi
[ -n "$version" ] || die "无法获取最新版本，可设置 ASMRONER_VERSION 指定"
version="${version#v}"

asset="https://github.com/${REPO}/releases/download/v${version}/${BIN}_${version}_${goos}_${goarch}.tar.gz"
log "下载 ${asset}"

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

curl -fsSL "$asset" -o "${tmpdir}/pkg.tar.gz" || die "下载失败: ${asset}"
tar -xzf "${tmpdir}/pkg.tar.gz" -C "$tmpdir"

target_dir="${ASMRONER_INSTALL_DIR:-}"
if [ -z "$target_dir" ]; then
	if [ -w /usr/local/bin ] 2>/dev/null; then
		target_dir="/usr/local/bin"
	else
		target_dir="${HOME}/.local/bin"
	fi
fi

mkdir -p "$target_dir"
mv "${tmpdir}/${BIN}" "${target_dir}/${BIN}"
chmod 0755 "${target_dir}/${BIN}"

log "已安装 ${BIN} ${version} -> ${target_dir}/${BIN}"
case ":${PATH}:" in
*":${target_dir}:"*) ;;
*) log "提示：请把 ${target_dir} 加入 PATH 后重新打开终端" ;;
esac