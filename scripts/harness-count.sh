#!/usr/bin/env bash
# 统计三个界面端和 hub/ 里按工具名（Claude Code、Antigravity）判断的代码行数，不含注释和测试。
# 「工具知识只在核心」要把这些数降下去：新的判断放进核心下发，各端照着画。
# 核心 helper/ 不统计：各工具自己的实现里照样按名字登记。
# 用法：scripts/harness-count.sh [--check]
#   无参数：打印现在的数，一行一个「名字 行数」，格式同基线文件 scripts/harness-count.txt。
#   --check：合入前检查用。行数只许降不许升：比分叉点（和 origin/master 的共同祖先）的基线多就失败；
#     基线文件要和现在的数一致，降了以后用 scripts/harness-count.sh > scripts/harness-count.txt 更新。
#     算不出分叉点或分叉点还没有基线文件时，只核对基线文件和现在的数一致。
set -euo pipefail
cd "$(dirname "$0")/.."

baseline=scripts/harness-count.txt

# count <正则> <路径…>：git grep 命中的行里去掉注释行后的行数。未跟踪、未忽略的新文件也算。
count() {
  local pattern=$1 out rc=0
  shift
  out=$(git grep --untracked -h -E "$pattern" -- "$@") || rc=$?
  if ((rc > 1)); then
    echo "harness-count: git grep 出错（退出码 $rc）" >&2
    return 1
  fi
  grep -v -E '^\s*(//|\*)' <<<"$out" | grep -c . || true
}

counts() {
  echo "android $(count 'Harnesses\.(AGY|CLAUDE)|isAgy\w*|isClaude\w*|"agy"|"claude"' 'app/src/main/*.kt')"
  echo "ios $(count 'Harness\.(agy|claude)|isAgy\w*|isClaude\w*|"agy"|"claude"' 'ios/*.swift' ':!ios/ZetaTests/*')"
  echo "windows $(count 'Harness(Agy|Claude)|isAgy\w*|"agy"|"claude"' 'windows/*.go' ':!windows/*_test.go')"
  echo "hub $(count 'Harness(Agy|Claude)|isAgy\w*|"agy"|"claude"' 'hub/*.go' ':!hub/*_test.go')"
}

case "${1:-}" in
  "")
    counts
    exit 0
    ;;
  --check) ;;
  *)
    echo "未知参数：$1" >&2
    exit 2
    ;;
esac

now=$(counts)
if [[ ! -f $baseline ]]; then
  echo "harness-count: 没有基线文件 $baseline" >&2
  exit 1
fi

failed=0
base=$(git merge-base HEAD refs/remotes/origin/master 2>/dev/null) || base=""
if [[ -n $base ]] && before=$(git show "$base:$baseline" 2>/dev/null); then
  while read -r name n; do
    was=$(awk -v name="$name" '$1 == name { print $2 }' <<<"$before")
    if [[ -n $was ]] && ((n > was)); then
      echo "harness-count: $name 里按工具名判断的行数从 $was 涨到 $n。新的判断放进核心下发，或在这一端减掉同样多的行；基线只许降。" >&2
      failed=1
    fi
  done <<<"$now"
fi
if [[ $now != "$(cat "$baseline")" ]]; then
  printf 'harness-count: 基线文件 %s 和现在的数对不上，现在是：\n%s\n' "$baseline" "$now" >&2
  echo "harness-count: 行数降了就运行 scripts/harness-count.sh > $baseline 更新基线。" >&2
  failed=1
fi
exit "$failed"
