#!/usr/bin/env bash
# 统计各界面端、hub/ 与 client/ 里按工具名（Antigravity、Codex、历史 Claude）判断的代码行数，不含注释、测试与隔离迁移包。
# 「工具知识只在核心」要把这些数降下去：新的判断放进核心下发，各端照着画。
# 核心 helper/ 不统计：各工具自己的实现里照样按名字登记。
# 用法：scripts/harness-count.sh [--check]
#   无参数：打印现在的数，一行一个「名字 行数」。
#   --check：合入前与 CI 检查用。同时执行两道门槛：
#     1. 绝对上限（scripts/harness-budget.txt）：无论是否在 master 或 tag 检出都强制生效，绝不空跑；
#     2. 相对基线（若可算出与 origin/master 的分叉点）：行数只许降不许升。
set -euo pipefail
cd "$(dirname "$0")/.."

BUDGET_FILE="scripts/harness-budget.txt"

# count <提交|空> <正则> <路径…>：大小写不敏感 git grep 命中的行里去掉注释行后的行数；
# 提交为空时查工作区（含未跟踪、未忽略的新文件）。
count() {
  local rev=$1 pattern=$2 out rc=0
  shift 2
  if [[ -n $rev ]]; then
    out=$(git grep -i -h -E "$pattern" "$rev" -- "$@") || rc=$?
  else
    out=$(git grep --untracked -i -h -E "$pattern" -- "$@") || rc=$?
  fi
  if ((rc > 1)); then
    echo "harness-count: git grep 出错（退出码 $rc）" >&2
    return 1
  fi
  grep -v -E '^[[:space:]]*(//|\*)' <<<"$out" | grep -c . || true
}

counts() {
  local rev=${1:-} n
  local kt_pat='Harnesses\.(AGY|CLAUDE|CODEX)|is(Agy|Claude|Codex)[[:alnum:]_]*|"(agy|claude|codex)"'
  local go_pat='Harness(Agy|Claude|Codex)|is(Agy|Claude|Codex)[[:alnum:]_]*|"(agy|claude|codex)"'

  n=$(count "$rev" "$kt_pat" \
    'app/src/main/*.kt' 'app/src/shared/*.kt' \
    ':!app/src/main/kotlin/com/dzshzx/zeta/core/migration/*') || return 1
  echo "android $n"

  n=$(count "$rev" "$go_pat" \
    'windows/*.go' ':!windows/*_test.go') || return 1
  echo "windows $n"

  n=$(count "$rev" "$go_pat" \
    'hub/*.go' ':!hub/*_test.go' ':!hub/hubtest/*' ':!hub/settings/legacy.go') || return 1
  echo "hub $n"

  n=$(count "$rev" "$go_pat" \
    'client/*.go' ':!client/*_test.go') || return 1
  echo "client $n"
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

if [[ ! -f $BUDGET_FILE ]]; then
  echo "harness-count: 缺少绝对预算文件 $BUDGET_FILE" >&2
  exit 1
fi

declare -A budget=()
while IFS= read -r line; do
  line=${line%%#*}
  [[ -n ${line//[[:space:]]/} ]] || continue
  read -r k v extra <<<"$line"
  if [[ -n ${extra:-} || ! $v =~ ^[0-9]+$ ]]; then
    echo "harness-count: $BUDGET_FILE 格式无效：$line" >&2
    exit 1
  fi
  budget[$k]=$v
done <"$BUDGET_FILE"

now=$(counts)
failed=0

# 1. 始终校验签入的绝对上限（master 与 tag 检出同样生效，绝不空跑）
while read -r name n; do
  if [[ -z ${budget[$name]+x} ]]; then
    echo "harness-count: $BUDGET_FILE 缺少 $name 的绝对上限条目" >&2
    failed=1
    continue
  fi
  cap=${budget[$name]}
  if ((n > cap)); then
    echo "harness-count: $name 里按工具名判断的行数 $n 超过预算上限 $cap（$BUDGET_FILE）。新的判断放进核心下发，或在这一端减掉同样多的行。" >&2
    failed=1
  fi
done <<<"$now"

# 2. 若存在 origin/master 分叉点，额外校验相对基线只许降不许升
if base=$(git merge-base HEAD refs/remotes/origin/master 2>/dev/null); then
  before=$(counts "$base")
  while read -r name n; do
    was=$(awk -v name="$name" '$1 == name { print $2 }' <<<"$before")
    if [[ -n $was ]] && ((n > was)); then
      echo "harness-count: $name 里按工具名判断的行数从基线 $was 涨到 $n。新的判断放进核心下发，或在这一端减掉同样多的行；行数只许降。" >&2
      failed=1
    fi
  done <<<"$now"
elif [[ ${GITHUB_ACTIONS:-} != true ]]; then
  echo "harness-count: 算不出和 origin/master 的分叉点，已按 $BUDGET_FILE 绝对上限校验" >&2
fi

exit "$failed"
