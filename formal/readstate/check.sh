#!/usr/bin/env bash
# Zeta 跨端已读状态机 TLA+ 形式化验证一键运行脚本（固定 TLC tla2tools.jar v1.7.4）。
# 用法：
#   bash formal/readstate/check.sh            # 跑全部核心基线 + 3 条严格属性（任一失败即非零退出）
#   bash formal/readstate/check.sh --core     # 仅跑当前应全部通过的核心基线（多端断连 + 多回合时钟回拨）
#   bash formal/readstate/check.sh --strict   # 仅跑严格全量配置与 3 条独立严格属性
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(cd "$SCRIPT_DIR/../.." && pwd)
SPEC="$SCRIPT_DIR/ReadStateSync.tla"

TLA_VERSION="1.7.4"
TLA_SHA256="936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88"
TLA_URL="https://github.com/tlaplus/tlaplus/releases/download/v${TLA_VERSION}/tla2tools.jar"

MODE="all"
case "${1:-}" in
  "" | --all) MODE="all" ;;
  --core) MODE="core" ;;
  --strict) MODE="strict" ;;
  -h | --help)
    sed -n '2,6p' "$0"
    exit 0
    ;;
  *)
    echo "formal/readstate/check.sh: 未知参数: $1（支持 --all / --core / --strict）" >&2
    exit 2
    ;;
esac

resolve_java() {
  if [[ -n ${JAVA:-} && -x $JAVA ]]; then
    printf '%s\n' "$JAVA"
    return 0
  fi
  if [[ -x "$REPO_ROOT/tools/java-home" ]]; then
    local jh
    if jh=$("$REPO_ROOT/tools/java-home" 2>/dev/null) && [[ -x "$jh/bin/java" ]]; then
      printf '%s\n' "$jh/bin/java"
      return 0
    fi
  fi
  if command -v java >/dev/null 2>&1; then
    command -v java
    return 0
  fi
  echo "formal/readstate/check.sh: 未找到可用 Java（请设置 JAVA 或安装 JDK）" >&2
  return 1
}

resolve_tla_jar() {
  local jar="${TLA2TOOLS:-${XDG_CACHE_HOME:-$HOME/.cache}/gate-tools/tla2tools-${TLA_VERSION}.jar}"
  if [[ -f $jar ]]; then
    if ! printf '%s  %s\n' "$TLA_SHA256" "$jar" | sha256sum -c --quiet - 2>/dev/null; then
      echo "formal/readstate/check.sh: 缓存的 $jar 校验和与 v${TLA_VERSION} 不符" >&2
      return 1
    fi
    printf '%s\n' "$jar"
    return 0
  fi
  local dir tmp
  dir=$(dirname "$jar")
  mkdir -p "$dir"
  tmp=$(mktemp "$dir/tla2tools.XXXXXX")
  if curl -fsSL --retry 3 -o "$tmp" "$TLA_URL" &&
    printf '%s  %s\n' "$TLA_SHA256" "$tmp" | sha256sum -c --quiet - >&2; then
    mv "$tmp" "$jar"
    printf '%s\n' "$jar"
    return 0
  fi
  rm -f "$tmp"
  echo "formal/readstate/check.sh: 下载或校验 tla2tools v${TLA_VERSION} 失败" >&2
  return 1
}

JAVA_BIN=$(resolve_java)
TLA_JAR=$(resolve_tla_jar)

WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/zeta-readstate-tlc.XXXXXX")
trap 'rm -rf "$WORK_DIR"' EXIT

# 复制 .tla 与 .cfg 到临时目录，避免 TLC 在仓内写出 states/ 目录。
cp "$SPEC" "$SCRIPT_DIR"/*.cfg "$WORK_DIR/"

core_fail=0
strict_fail=0

run_cfg() {
  local tier=$1 label=$2 cfg=$3
  local log="$WORK_DIR/${cfg%.cfg}.log"
  local meta="$WORK_DIR/meta_${cfg%.cfg}"
  mkdir -p "$meta"
  local rc=0
  (
    cd "$WORK_DIR"
    "$JAVA_BIN" -XX:+UseParallelGC -cp "$TLA_JAR" tlc2.TLC \
      -workers auto -metadir "$meta" -config "$cfg" "ReadStateSync.tla"
  ) >"$log" 2>&1 || rc=$?

  local summary
  summary=$(grep -E 'distinct states found|Error: (Invariant|Action property|Temporal properties|Deadlock)' "$log" | tail -n 3 || true)
  if [[ $rc -eq 0 ]]; then
    printf '[PASS] %-28s (%s)\n' "$label" "$cfg"
    grep -E 'distinct states found|Finished in' "$log" | tail -n 2 | sed 's/^/       /'
  else
    printf '[FAIL] %-28s (%s, exit=%d)\n' "$label" "$cfg" "$rc"
    printf '%s\n' "$summary" | sed 's/^/       /'
    if [[ $tier == core ]]; then
      core_fail=1
    else
      strict_fail=1
    fi
  fi
}

echo "TLC: $TLA_JAR (v${TLA_VERSION})"
echo "Java: $JAVA_BIN"
echo ""

if [[ $MODE == all || $MODE == core ]]; then
  run_cfg core "core-multi-device" "ReadStateSync_CoreMultiDevice.cfg"
  run_cfg core "core-multi-turn-rollback" "ReadStateSync_CoreMultiTurn.cfg"
fi

if [[ $MODE == all || $MODE == strict ]]; then
  run_cfg strict "strict-items-before-read" "ReadStateSync_StrictItems.cfg"
  run_cfg strict "strict-monotonic-full" "ReadStateSync_StrictMono.cfg"
  run_cfg strict "strict-transient-rpc" "ReadStateSync_StrictTransient.cfg"
fi

echo ""
if [[ $core_fail -ne 0 ]]; then
  echo "RESULT: CORE REGRESSION DETECTED (core_fail=$core_fail, strict_fail=$strict_fail)" >&2
  exit 1
fi
if [[ $strict_fail -ne 0 ]]; then
  echo "RESULT: CORE PASSED, STRICT FINDINGS OPEN (strict_fail=$strict_fail)" >&2
  exit 1
fi
echo "RESULT: ALL CHECKS PASSED"
