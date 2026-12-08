#!/bin/bash
# 把桌面版和 iOS 版要带到主机上的程序和资源放进两处内嵌目录（go:embed 读它们，不进 Git）：
# 1. hub/assets/helperbin/gen：zeta-helper 的 linux arm64、amd64 两份，编法同 app/build.gradle.kts 的 GoProgramTask，
#    与 APK 里的逐字节一致，主机按内容哈希装的是同一份；独立目录避免改 helper/ 击穿下游仅依赖 ratex/licenses 的 Go 测试缓存。
# 2. hub/assets/gen：排公式的 RaTeX（wasm 和 KaTeX 字体，从 npm 下载，按 sha256 核对，缓存在用户缓存目录）与关于页列的开源许可全文。
# 检查在检查 hub/、windows/ 之前跑它；改了 helper/、这几个脚本或 hub/、windows/ 的依赖后，本地跑 hub/、windows/ 的测试前也先跑一次。
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
out=$root/hub/assets/gen
helper_out=$root/hub/assets/helperbin/gen
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# 清理拆分前的历史残留目录，防止旧 zeta-helper 继续留在 hub/assets/gen 中被内嵌。
rm -rf "$root/hub/assets/gen/zeta-helper"
mkdir -p "$tmp/helper/zeta-helper" "$tmp/licenses"

wait_all() {
  local pid fail=0
  for pid in "$@"; do
    wait "$pid" || fail=1
  done
  return "$fail"
}

sync_dir() { # <源目录> <目标目录>：增量同步，仅覆盖内容或权限有变化的文件，再清理多余文件与空目录
  local src=$1 dst=$2 rel
  mkdir -p "$dst"
  while IFS= read -r -d '' rel; do
    rel=${rel#./}
    mkdir -p "$dst/$rel"
  done < <(cd "$src" && find . -mindepth 1 -type d -print0)
  while IFS= read -r -d '' rel; do
    rel=${rel#./}
    if [[ ! -f $dst/$rel ]] || ! cmp -s "$src/$rel" "$dst/$rel"; then
      cp -p "$src/$rel" "$dst/$rel"
    elif [[ -x $src/$rel && ! -x $dst/$rel ]] || [[ ! -x $src/$rel && -x $dst/$rel ]]; then
      cp -p "$src/$rel" "$dst/$rel"
    fi
  done < <(cd "$src" && find . -mindepth 1 -type f -print0)
  while IFS= read -r -d '' rel; do
    rel=${rel#./}
    if [[ ! -e $src/$rel ]]; then
      if [[ -d $dst/$rel ]]; then
        rmdir "$dst/$rel" 2>/dev/null || true
      else
        rm -f "$dst/$rel"
      fi
    fi
  done < <(cd "$dst" && find . -mindepth 1 -depth -print0)
}

# zeta-helper 的构建序号（main.build）：helper/ 与仓根 go.mod/go.sum 最后一次提交的时刻，同 build.gradle.kts 的 helperBuild
build=$(git -C "$root" log -1 --format=%ct -- helper go.mod go.sum 2>/dev/null || true)

# 排公式的 RaTeX（同手机版的 ratex-android，版本取 gradle/libs.versions.toml 的 ratex）：npm 包 ratex-wasm 里编好的 wasm 和 KaTeX 的 TTF 字体，
# 桌面版和 iOS 版用 wazero 跑它（hub/mathtex）。包按 sha256 核对，存在用户缓存目录里，核对过的就不再下载。
# 手机版升级 RaTeX 后这里对不上版本会失败：把 ratex_version、ratex_sha256 改成新版本的（npm 包的 sha256）。
ratex_version=0.1.16
ratex_sha256=8d43782743633071097884384e534476b27e95f5249a95df3eac031b40d3fcf8
want=$(sed -n 's/^ratex = "\(.*\)"$/\1/p' "$root/gradle/libs.versions.toml")
[[ $want == "$ratex_version" ]] || {
  echo "assets.sh: 手机版的 RaTeX 是 ${want:-（没读出）}，这里固定的是 $ratex_version：改 ratex_version 和 ratex_sha256" >&2
  exit 1
}
cache=${XDG_CACHE_HOME:-$HOME/.cache}/zeta-assets
tgz=$cache/ratex-wasm-$ratex_version.tgz

ensure_ratex_tgz() {
  if ! [[ -f $tgz ]] || ! sha256sum --status -c <<<"$ratex_sha256  $tgz"; then
    mkdir -p "$cache"
    curl -fsSL --retry 3 -o "$tgz.part" "https://registry.npmjs.org/ratex-wasm/-/ratex-wasm-$ratex_version.tgz"
    sha256sum --status -c <<<"$ratex_sha256  $tgz.part" || {
      echo "assets.sh: 下载的 ratex-wasm-$ratex_version.tgz 和固定的 sha256 对不上" >&2
      exit 1
    }
    mv "$tgz.part" "$tgz"
  fi
}

ratex_ready() {
  local dir=$out/ratex stamp=$out/ratex/.stamp fonts=() f
  [[ -f $stamp && $(cat "$stamp") == "$ratex_version $ratex_sha256" ]] || return 1
  [[ -s $dir/ratex.wasm ]] || return 1
  shopt -s nullglob
  fonts=("$dir"/fonts/KaTeX_*.ttf)
  shopt -u nullglob
  ((${#fonts[@]} > 0)) || return 1
  for f in "${fonts[@]}"; do
    [[ -s $f ]] || return 1
  done
  return 0
}

build_helper() {
  local arch=$1
  (
    cd "$root/helper"
    export CGO_ENABLED=0 GOOS=linux GOARCH=$arch
    go build -trimpath -buildvcs=false -ldflags="-s -w -buildid= -X=main.build=${build:-0}" -o "$tmp/helper/zeta-helper/linux-$arch" .
  )
}

extract_ratex() {
  ratex_ready && return 0
  ensure_ratex_tgz
  rm -rf "$out/ratex"
  mkdir -p "$out/ratex/fonts"
  tar -xzf "$tgz" -O package/pkg/ratex_wasm_bg.wasm >"$out/ratex/ratex.wasm"
  tar -xzf "$tgz" -C "$out/ratex/fonts" --strip-components=2 --wildcards 'package/fonts/KaTeX_*.ttf'
  printf '%s %s\n' "$ratex_version" "$ratex_sha256" >"$out/ratex/.stamp"
}

# 在后台解包改写 .stamp 前记录初始状态，避免版本升级时误把旧许可证当成最新缓存直接复用
ratex_was_ready=0
if ratex_ready; then
  ratex_was_ready=1
fi

pids=()
build_helper arm64 &
pids+=("$!")
build_helper amd64 &
pids+=("$!")
extract_ratex &
pids+=("$!")
wait_all "${pids[@]}"
sync_dir "$tmp/helper" "$helper_out"

# 第三方许可证全文，关于页列它们（windows/internal/ui/about、iOS 的 hub/mobile/diag.go）：Windows 程序链接的模块（按 windows/amd64 编的 windows/ 全部包）记作 app，
# 带到主机上的 zeta-helper 链接的（按 linux 编的 helper/）记作 host，各取模块目录里的许可证文件（包所在目录里另有许可证的，那个包单列一项）；
# 两边都静态链接 Go 标准库和运行时，取 GOROOT 的 LICENSE；Zeta 自己的是仓根 LICENSE。index.tsv 一行一项：用在哪、模块、版本、文件名。
lic=$tmp/licenses
cp "$root/LICENSE" "$lic/Zeta"
{
  read -r go_version
  read -r go_root
} < <(cd "$root/windows" && go env GOVERSION GOROOT)
cp "$go_root/LICENSE" "$lic/Go"
printf '%s\tGo\t%s\tGo\n' app "$go_version" ios "$go_version" host "$go_version" >"$lic/index.tsv"

list_licenses() { # <模块目录> <GOOS> <包模式...>
  local dir=$1 goos=$2
  shift 2
  # 每个模块一行（一定要有许可证）；包所在目录不是模块根目录的，那个包也一行（目录里另有许可证时单列，像 mygo 的 internal/shader 是 Apache-2.0）
  (cd "$dir" && GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 go list -deps \
    -f '{{if not .Standard}}{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}} module{{if ne .Dir $.Dir}}{{"\n"}}{{$.ImportPath}} {{.Version}} {{$.Dir}} package{{end}}{{end}}{{end}}{{end}}' "$@") |
    sed '/^$/d' | LC_ALL=C sort -u
}

declare -A license_file_cache=()

write_licenses() { # <用在哪> <列表文件>
  local where=$1 list=$2 path version from kind files f first name notice
  while read -r path version from kind; do
    if [[ -v license_file_cache[$from] ]]; then
      files=${license_file_cache[$from]}
    else
      files=$(find "$from" -maxdepth 1 -type f \( -name 'LICENSE*' -o -name 'LICENCE*' -o -name 'COPYING*' \) ! -name 'LICENSE-LOGO*' | LC_ALL=C sort)
      license_file_cache[$from]=$files
    fi
    if [[ -z $files ]]; then
      [[ $kind == package ]] && continue
      echo "assets.sh: $path $version 里没有许可证文件" >&2
      exit 1
    fi
    name=$(tr / _ <<<"$path@$version")
    # 两边用同一个模块的同一个版本时文件只放一份；同目录带其余适用 LICENSE*（排除 LICENSE-LOGO）或 NOTICE*（如 wazero）一并接在主许可证后面，Apache-2.0 第 4(d) 条要求随分发附上
    if [[ ! -e $lic/$name ]]; then
      : >"$lic/$name"
      first=1
      while IFS= read -r f; do
        [[ -z $f ]] && continue
        ((first)) || printf '\n\n' >>"$lic/$name"
        cat "$f" >>"$lic/$name"
        first=0
      done <<<"$files"
      notice=$(find "$from" -maxdepth 1 -type f -name 'NOTICE*' | LC_ALL=C sort | head -1)
      if [[ -n $notice ]]; then
        printf '\n\n' >>"$lic/$name"
        cat "$notice" >>"$lic/$name"
      fi
    fi
    printf '%s\t%s\t%s\t%s\n' "$where" "$path" "$version" "$name" >>"$lic/index.tsv"
  done <"$list"
}

pids=()
list_licenses "$root/windows" windows ./... >"$tmp/app.list" &
pids+=("$!")
list_licenses "$root/hub" ios ./mobile ./runlog >"$tmp/ios.list" &
pids+=("$!")
list_licenses "$root/helper" linux ./... >"$tmp/host.list" &
pids+=("$!")
wait_all "${pids[@]}"

write_licenses app "$tmp/app.list"
# widget/icons.go 里照搬了 COUI 2 自带图标（coui-icons）的路径数据，它是 Apache-2.0：许可全文直接复用仓根 LICENSE（Zeta）；
# 版本是照搬时的 coui-icons 版本，重新照搬图标时跟着改
coui_version=2.1.0
printf 'app\tgithub.com/suqi8/coui（coui-icons 图标）\t%s\tZeta\n' "$coui_version" >>"$lic/index.tsv"
# 排公式的 RaTeX（wasm，MIT；它静态链接的 Rust 标准库和 crate 见它的 Cargo.lock）和它用的 KaTeX 字体（OFL-1.1，版权行同 THIRD_PARTY.md）
if ((ratex_was_ready)) && [[ -s $out/licenses/ratex ]] &&
  grep -Fq "blob/v$ratex_version/Cargo.lock" "$out/licenses/ratex"; then
  cp "$out/licenses/ratex" "$lic/ratex"
else
  ensure_ratex_tgz
  {
    tar -xzf "$tgz" -O package/LICENSE
    printf '\nratex.wasm 静态链接的 Rust 标准库和 crate 按各自的许可证（MIT、Apache-2.0、Unicode-3.0）分发，清单见 https://github.com/erweixin/RaTeX/blob/v%s/Cargo.lock\n' "$ratex_version"
  } >"$lic/ratex"
fi
# 桌面版和 iOS 版都带着它们（iOS 经 hub/mathtex 排、Swift 用这些字体画），两组各列一项
for where in app ios; do
  printf '%s\tgithub.com/erweixin/RaTeX（ratex-wasm）\t%s\tratex\n' "$where" "$ratex_version" >>"$lic/index.tsv"
done
{
  printf 'Copyright (c) 2009-2010, Design Science, Inc. (<www.mathjax.org>)\n'
  printf 'Copyright (c) 2014-2018 Khan Academy (<www.khanacademy.org>),\n'
  printf 'with Reserved Font Names KaTeX_AMS, KaTeX_Caligraphic, KaTeX_Fraktur, KaTeX_Main, KaTeX_Math, KaTeX_SansSerif, KaTeX_Script, KaTeX_Size1, KaTeX_Size2, KaTeX_Size3, KaTeX_Size4, KaTeX_Typewriter.\n\n'
  cat "$root/app/src/main/assets/licenses/OFL-1.1.txt"
} >"$lic/katex-fonts"
for where in app ios; do
  printf '%s\tgithub.com/KaTeX/KaTeX（KaTeX 字体）\t随 RaTeX %s\tkatex-fonts\n' "$where" "$ratex_version" >>"$lic/index.tsv"
done
# iOS 版链接的（按 ios 编的核心桥 hub/mobile 和它的入口用到的包）记作 ios，iOS 的关于页列 ios 和 host 两组
write_licenses ios "$tmp/ios.list"
write_licenses host "$tmp/host.list"
sync_dir "$lic" "$out/licenses"
