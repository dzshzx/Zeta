#!/bin/bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
out=$root/hub/assets/gen
helper_out=$root/hub/assets/helperbin/gen
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

rm -rf "$root/hub/assets/gen/zeta-helper"
mkdir -p "$tmp/helper/zeta-helper" "$tmp/licenses"

wait_all() {
  local pid fail=0
  for pid in "$@"; do
    wait "$pid" || fail=1
  done
  return "$fail"
}

sync_dir() {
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

build=$(git -C "$root" log -1 --format=%ct -- helper go.mod go.sum 2>/dev/null || true)

read_toml_version() {
  local key=$1 val
  val=$(sed -n "s/^${key} = \"\\(.*\\)\"$/\\1/p" "$root/gradle/libs.versions.toml")
  [[ -n $val ]] || {
    echo "assets.sh: gradle/libs.versions.toml 里读不出 $key" >&2
    exit 1
  }
  printf '%s' "$val"
}

ensure_cached_file() {
  local dst=$1 url=$2 want=$3 label=$4 part
  if [[ -f $dst ]] && sha256sum --status -c <<<"$want  $dst"; then
    return 0
  fi
  mkdir -p "$cache"
  part=$(mktemp "$cache/${label}.XXXXXX.part")
  if ! curl -fsSL --retry 3 --connect-timeout 30 --max-time 300 -o "$part" "$url"; then
    rm -f "$part"
    echo "assets.sh: 下载 $label 失败：$url" >&2
    exit 1
  fi
  if ! sha256sum --status -c <<<"$want  $part"; then
    rm -f "$part"
    echo "assets.sh: 下载的 $label 和固定的 sha256 对不上" >&2
    exit 1
  fi
  mv -f "$part" "$dst"
}

ratex_version=0.1.16
ratex_sha256=8d43782743633071097884384e534476b27e95f5249a95df3eac031b40d3fcf8
want=$(read_toml_version ratex)
[[ $want == "$ratex_version" ]] || {
  echo "assets.sh: 手机版的 RaTeX 是 ${want:-（没读出）}，这里固定的是 $ratex_version：改 ratex_version 和 ratex_sha256" >&2
  exit 1
}
zeta_fonts_version=$(read_toml_version zeta-fonts)
zeta_fonts_sha256=$(read_toml_version zetaFontsSha256)
cache=${XDG_CACHE_HOME:-$HOME/.cache}/zeta-assets
tgz=$cache/ratex-wasm-$ratex_version.tgz
zeta_fonts_ttc=$cache/ZetaSC-VF-v$zeta_fonts_version.ttc

ensure_ratex_tgz() {
  ensure_cached_file "$tgz" "https://registry.npmjs.org/ratex-wasm/-/ratex-wasm-$ratex_version.tgz" "$ratex_sha256" "ratex-wasm-$ratex_version.tgz"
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

ensure_zeta_fonts() {
  ensure_cached_file "$zeta_fonts_ttc" "https://github.com/dzshzx/zeta-fonts/releases/download/v$zeta_fonts_version/ZetaSC-VF.ttc" "$zeta_fonts_sha256" "ZetaSC-VF-v$zeta_fonts_version.ttc"
}

zeta_fonts_ready() {
  local dir=$out/fonts stamp=$out/fonts/.stamp
  [[ -f $stamp && $(cat "$stamp") == "$zeta_fonts_version $zeta_fonts_sha256" && -s $dir/ZetaSC-VF.ttc ]]
}

extract_zeta_fonts() {
  zeta_fonts_ready && return 0
  ensure_zeta_fonts
  rm -rf "$out/fonts"
  mkdir -p "$out/fonts"
  cp -p "$zeta_fonts_ttc" "$out/fonts/ZetaSC-VF.ttc"
  printf '%s %s\n' "$zeta_fonts_version" "$zeta_fonts_sha256" >"$out/fonts/.stamp"
}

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
extract_zeta_fonts &
pids+=("$!")
wait_all "${pids[@]}"
sync_dir "$tmp/helper" "$helper_out"

lic=$tmp/licenses
cp "$root/LICENSE" "$lic/Zeta"
{
  read -r go_version
  read -r go_root
} < <(cd "$root/windows" && go env GOVERSION GOROOT)
cp "$go_root/LICENSE" "$lic/Go"
printf '%s\tGo\t%s\tGo\n' app "$go_version" host "$go_version" >"$lic/index.tsv"

list_licenses() {
  local dir=$1 goos=$2
  shift 2
  # 生成 licenses/ 时尚无 gen/licenses，传 no_embed_assets 避免 go list 提前检查内嵌资产（两套构建的第三方模块完全一致）
  (cd "$dir" && GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 go list -tags no_embed_assets -deps \
    -f '{{if not .Standard}}{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}} module{{if ne .Dir $.Dir}}{{"\n"}}{{$.ImportPath}} {{.Version}} {{$.Dir}} package{{end}}{{end}}{{end}}{{end}}' "$@") |
    sed '/^$/d' | LC_ALL=C sort -u
}

declare -A license_file_cache=()

write_licenses() {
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
printf 'app\tgithub.com/erweixin/RaTeX（ratex-wasm）\t%s\tratex\n' "$ratex_version" >>"$lic/index.tsv"
{
  printf 'Copyright (c) 2009-2010, Design Science, Inc. (<www.mathjax.org>)\n'
  printf 'Copyright (c) 2014-2018 Khan Academy (<www.khanacademy.org>),\n'
  printf 'with Reserved Font Names KaTeX_AMS, KaTeX_Caligraphic, KaTeX_Fraktur, KaTeX_Main, KaTeX_Math, KaTeX_SansSerif, KaTeX_Script, KaTeX_Size1, KaTeX_Size2, KaTeX_Size3, KaTeX_Size4, KaTeX_Typewriter.\n\n'
  cat "$root/app/src/main/assets/licenses/OFL-1.1.txt"
} >"$lic/katex-fonts"
printf 'app\tgithub.com/KaTeX/KaTeX（KaTeX 字体）\t随 RaTeX %s\tkatex-fonts\n' "$ratex_version" >>"$lic/index.tsv"
{
  printf 'Copyright (c) 2014-2021 Adobe (http://www.adobe.com/), with Reserved Font Name '\''Source'\''.\n'
  printf 'Copyright (c) 2016 The Inter Project Authors (https://github.com/rsms/inter)\n'
  printf 'Copyright (c) 2022 The Maple Mono Project Authors (https://github.com/subframe7536/maple-font)\n'
  printf 'Copyright (c) 2026 Zeta Fonts Contributors (https://github.com/dzshzx/zeta-fonts)\n\n'
  cat "$root/app/src/main/assets/licenses/OFL-1.1.txt"
} >"$lic/zeta-fonts"
printf 'app\tgithub.com/dzshzx/zeta-fonts（ZetaSC-VF 内置可变字体）\t%s\tzeta-fonts\n' "$zeta_fonts_version" >>"$lic/index.tsv"
write_licenses host "$tmp/host.list"
sync_dir "$lic" "$out/licenses"
