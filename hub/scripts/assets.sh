#!/bin/bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
out=$root/hub/assets/gen
helper_out=$root/hub/assets/helperbin/gen
fonts_out=$root/windows/internal/fonts/gen
tmp=$(mktemp -d)
cleanup_paths=("$tmp")
cleanup() {
  local p
  for p in "${cleanup_paths[@]}"; do
    [[ -n $p ]] && rm -rf "$p"
  done
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

rm -rf "$root/hub/assets/gen/zeta-helper" "$root/hub/assets/gen/fonts"
mkdir -p "$tmp/licenses"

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
  local dst=$1 url=$2 want=$3 label=$4 dir part
  if [[ -f $dst ]] && sha256sum --status -c <<<"$want  $dst"; then
    return 0
  fi
  dir=$(dirname -- "$dst")
  mkdir -p "$dir"
  part=$(mktemp "$dir/${label}.XXXXXX.part")
  cleanup_paths+=("$part")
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
# 桌面端随包内嵌的小米官方原版 MiSans 可变字体（不修改、不单独再分发，仅从官方压缩包原样提取 MiSansVF.ttf）
misans_version=4.009
misans_zip_url=https://hyperos.mi.com/font-download/MiSans.zip
misans_zip_sha256=b6aa1fc827035922612df8edf36e5609bca1c5441e25cd57572204569b7b81d9
misans_ttf_sha256=0ddef90648998900175cfdca9a6f087a2544c182f130b0ad4f7e94a03a115e79
# 离线渲染 Mermaid 图表（MIT）
mermaid_version=13.0.0
mermaid_sha256=b53f1c4cf2da9c6c17fc1f09c47e5468a53df95b946bf971de53fcd675e0400f
cache=${XDG_CACHE_HOME:-$HOME/.cache}/zeta-assets
tgz=$cache/ratex-wasm-$ratex_version.tgz
mermaid_tgz=$cache/mermaid-$mermaid_version.tgz
misans_ttf=$cache/MiSansVF-$misans_version.ttf

ensure_ratex_tgz() {
  ensure_cached_file "$tgz" "https://registry.npmjs.org/ratex-wasm/-/ratex-wasm-$ratex_version.tgz" "$ratex_sha256" "ratex-wasm-$ratex_version.tgz"
}

ensure_mermaid_tgz() {
  ensure_cached_file "$mermaid_tgz" "https://registry.npmjs.org/mermaid/-/mermaid-$mermaid_version.tgz" "$mermaid_sha256" "mermaid-$mermaid_version.tgz"
}

mermaid_ready() {
  local dir=$out/mermaid stamp=$out/mermaid/.stamp
  [[ -f $stamp && $(cat "$stamp") == "$mermaid_version $mermaid_sha256" && -s $dir/mermaid.min.js ]]
}

extract_mermaid() {
  mermaid_ready && return 0
  ensure_mermaid_tgz
  rm -rf "$out/mermaid"
  mkdir -p "$out/mermaid"
  tar -xzf "$mermaid_tgz" -O package/dist/mermaid.min.js >"$out/mermaid/mermaid.min.js"
  printf '%s %s\n' "$mermaid_version" "$mermaid_sha256" >"$out/mermaid/.stamp"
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

extract_ratex() {
  ratex_ready && return 0
  ensure_ratex_tgz
  rm -rf "$out/ratex"
  mkdir -p "$out/ratex/fonts"
  tar -xzf "$tgz" -O package/pkg/ratex_wasm_bg.wasm >"$out/ratex/ratex.wasm"
  tar -xzf "$tgz" -C "$out/ratex/fonts" --strip-components=2 --wildcards 'package/fonts/KaTeX_*.ttf'
  printf '%s %s\n' "$ratex_version" "$ratex_sha256" >"$out/ratex/.stamp"
}

ensure_misans_ttf() {
  if [[ -f $misans_ttf ]] && sha256sum --status -c <<<"$misans_ttf_sha256  $misans_ttf"; then
    return 0
  fi
  command -v unzip >/dev/null || {
    echo "assets.sh: 缺 unzip（Debian/Ubuntu 上运行 sudo apt install unzip）" >&2
    exit 1
  }
  mkdir -p "$cache"
  local zip=$tmp/MiSans.zip part matches=()
  if [[ -f $cache/MiSans.zip ]] && sha256sum --status -c <<<"$misans_zip_sha256  $cache/MiSans.zip"; then
    zip=$cache/MiSans.zip
  else
    cleanup_paths+=("$zip")
    ensure_cached_file "$zip" "$misans_zip_url" "$misans_zip_sha256" "MiSans.zip"
  fi
  mapfile -t matches < <(unzip -Z1 "$zip" 'MiSans/*/MiSansVF.ttf' || true)
  if ((${#matches[@]} != 1)); then
    [[ $zip == "$tmp/"* ]] && rm -f "$zip"
    echo "assets.sh: MiSans.zip 中期望匹配 1 个 MiSansVF.ttf，实际匹配 ${#matches[@]} 个" >&2
    exit 1
  fi
  part=$(mktemp "$cache/MiSansVF-$misans_version.XXXXXX.part")
  cleanup_paths+=("$part")
  if ! unzip -p "$zip" "${matches[0]}" >"$part"; then
    [[ $zip == "$tmp/"* ]] && rm -f "$zip"
    rm -f "$part"
    echo "assets.sh: 从 MiSans.zip 提取 MiSansVF.ttf 失败" >&2
    exit 1
  fi
  [[ $zip == "$tmp/"* ]] && rm -f "$zip"
  if ! sha256sum --status -c <<<"$misans_ttf_sha256  $part"; then
    rm -f "$part"
    echo "assets.sh: 提取的 MiSansVF.ttf 和固定的 sha256 对不上" >&2
    exit 1
  fi
  chmod 644 "$part"
  mv -f "$part" "$misans_ttf"
}

misans_ready() {
  local stamp=$fonts_out/.stamp
  [[ -f $stamp && $(cat "$stamp") == "$misans_version $misans_ttf_sha256" && -s $fonts_out/MiSansVF.ttf ]]
}

extract_misans() {
  misans_ready && return 0
  ensure_misans_ttf
  rm -rf "$fonts_out"
  mkdir -p "$fonts_out"
  cp -p "$misans_ttf" "$fonts_out/MiSansVF.ttf"
  printf '%s %s\n' "$misans_version" "$misans_ttf_sha256" >"$fonts_out/.stamp"
}

helper_stamp_value() {
  local build_id go_ver src_hash
  build_id=$("$root/tools/build-helper.sh" --build-id)
  go_ver=$(cd "$root/helper" && go env GOVERSION)
  src_hash=$(
    {
      printf '%s\n' "$root/go.mod" "$root/go.sum" "$root/tools/build-helper.sh"
      find "$root/helper" -type f \
        ! -name '*_test.go' \
        ! -path '*/testdata/*' \
        ! -path "$root/helper/tests/*" \
        ! -name 'go-deps-allowlist.txt'
    } | LC_ALL=C sort | xargs sha256sum | sha256sum | awk '{print $1}'
  )
  printf '%s %s %s\n' "$build_id" "$go_ver" "$src_hash"
}

helper_ready() {
  local want=$1 stamp=$helper_out/.stamp
  [[ -f $stamp && $(cat "$stamp") == "$want" && -s $helper_out/zeta-helper/linux-arm64 && -s $helper_out/zeta-helper/linux-amd64 ]]
}

ratex_was_ready=0
if ratex_ready; then
  ratex_was_ready=1
fi
mermaid_was_ready=0
if mermaid_ready; then
  mermaid_was_ready=1
fi

helper_want=$(helper_stamp_value)
helper_need_build=1
if helper_ready "$helper_want"; then
  helper_need_build=0
fi

pids=()
# spawn 在子 shell 里后台跑命令，各自清理自己的临时路径。
spawn() {
  (
    cleanup_paths=()
    trap cleanup EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM
    "$@"
  ) &
  pids+=("$!")
}
if ((helper_need_build == 1)); then
  spawn "$root/tools/build-helper.sh" "$tmp/helper"
fi
spawn extract_ratex
spawn extract_mermaid
spawn extract_misans
wait_all "${pids[@]}"
if ((helper_need_build == 1)); then
  sync_dir "$tmp/helper" "$helper_out"
  printf '%s\n' "$helper_want" >"$helper_out/.stamp"
fi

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
if ((mermaid_was_ready)) && [[ -s $out/licenses/mermaid ]]; then
  cp "$out/licenses/mermaid" "$lic/mermaid"
else
  ensure_mermaid_tgz
  tar -xzf "$mermaid_tgz" -O package/LICENSE >"$lic/mermaid"
fi
printf 'app\tgithub.com/mermaid-js/mermaid\t%s\tmermaid\n' "$mermaid_version" >>"$lic/index.tsv"
write_licenses host "$tmp/host.list"
sync_dir "$lic" "$out/licenses"
