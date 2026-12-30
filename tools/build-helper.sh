#!/bin/bash
# 编译 Linux 侧 zeta-helper 的唯一配方，供桌面版（hub/scripts/assets.sh）与手机版（app/build.gradle.kts）共用。
# 用法：
#   tools/build-helper.sh --build-id
#   tools/build-helper.sh --sources
#   tools/build-helper.sh [--build <id>] <out_dir> [arch...]
# 省略 arch... 时默认编译 arm64 amd64；产物输出到 <out_dir>/zeta-helper/linux-<arch>。
# --sources 输出决定构建产物的排序文件清单（与 app/build.gradle.kts 的 zetaHelper 输入口径一致）。
# 构建序号优先取 --build，否则取与 --sources 同口径（排除测试与测试夹具、纳入本脚本）的最后一次提交的 Unix 秒（没有时为 0）。
set -euo pipefail

root=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)

helper_build_id() {
  local id
  id=$(git -C "$root" log -1 --format=%ct -- \
    helper go.mod go.sum tools/build-helper.sh \
    ':(exclude)*_test.go' \
    ':(exclude)*/testdata/*' \
    ':(exclude)helper/tests/*' \
    ':(exclude)helper/go-deps-allowlist.txt' 2>/dev/null || true)
  printf '%s\n' "${id:-0}"
}

if [[ ${1:-} == --build-id ]]; then
  if (($# != 1)); then
    echo "build-helper.sh: --build-id 不接受额外参数" >&2
    exit 2
  fi
  helper_build_id
  exit 0
fi

if [[ ${1:-} == --sources ]]; then
  if (($# != 1)); then
    echo "build-helper.sh: --sources 不接受额外参数" >&2
    exit 2
  fi
  (
    cd "$root"
    {
      printf '%s\n' "go.mod" "go.sum" "tools/build-helper.sh"
      find helper -type f \
        ! -name '*_test.go' \
        ! -path '*/testdata/*' \
        ! -path 'helper/tests/*' \
        ! -path 'helper/go-deps-allowlist.txt'
    } | LC_ALL=C sort
  )
  exit 0
fi

build=
build_set=0
while (($# > 0)); do
  case $1 in
  --build)
    if (($# < 2)); then
      echo "build-helper.sh: --build 缺少参数" >&2
      exit 2
    fi
    build=$2
    build_set=1
    shift 2
    ;;
  --build=*)
    build=${1#--build=}
    build_set=1
    shift
    ;;
  --)
    shift
    break
    ;;
  -*)
    echo "build-helper.sh: 未知参数 $1" >&2
    exit 2
    ;;
  *)
    break
    ;;
  esac
done

if (($# < 1)); then
  echo "用法：tools/build-helper.sh --build-id | --sources | [--build <id>] <out_dir> [arch...]" >&2
  exit 2
fi

out_dir=$1
shift
if [[ -z $out_dir ]]; then
  echo "build-helper.sh: out_dir 不能为空" >&2
  exit 2
fi
mkdir -p -- "$out_dir/zeta-helper"
out_dir=$(CDPATH='' cd -- "$out_dir" && pwd)

if ((build_set == 0)); then
  build=$(helper_build_id)
fi

arches=("$@")
if ((${#arches[@]} == 0)); then
  arches=(arm64 amd64)
fi

build_arch() {
  local arch=$1
  (
    cd "$root/helper"
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
      go build -trimpath -buildvcs=false \
      -ldflags="-s -w -buildid= -X=main.build=$build" \
      -o "$out_dir/zeta-helper/linux-$arch" .
  )
}

pids=()
# shellcheck disable=SC2329
terminate() {
  local code=$1
  trap - INT TERM
  if ((${#pids[@]} > 0)); then
    kill -TERM "${pids[@]}" 2>/dev/null || true
    wait "${pids[@]}" 2>/dev/null || true
  fi
  exit "$code"
}
trap 'terminate 130' INT
trap 'terminate 143' TERM

for arch in "${arches[@]}"; do
  build_arch "$arch" &
  pids+=("$!")
done

fail=0
for pid in "${pids[@]}"; do
  wait "$pid" || fail=1
done
trap - INT TERM
exit "$fail"
