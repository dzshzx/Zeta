#!/bin/bash
# 后台屏幕的睡与醒（虚拟屏真的关掉、再打开）。用假 Claude 的剧本 fake/phone-gate.jsonl 在一个对话里跑两轮：
#   1. 在后台屏幕上开系统设置，脚本读到结果后放标记，Claude Code 进程随即意外退出：对话把后台屏幕留着、让它睡下（胶囊上显示「休眠中」）；
#   2. 新进程接着会话再调 screen：后台屏幕被唤醒，结果里提一句「刚从休眠中唤醒」。
# 唤醒与那一句的判断、暂停与接管的闸门由单元测试覆盖（AgentDisplayWakeTest、ControlGateTest）。
# 不等真模型，半分钟左右：
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/phone-gate.sh
# 假 Claude 不写会话记录，没有要删的测试会话；phone-run 收尾的 vd stop 删掉剧本和后台屏幕。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

# 这个脚本开始以来假 Claude 交回的工具结果数。按 tool_use_id 记：进程换了以后同一个对话的 out.jsonl 会重写，
# 不能直接数行，每次看到的新 id 都记进 gate-new-ids，开始时已有的（gate-base-ids）不算
ids() {
  android "cat $HOSTS/*/out.jsonl 2>/dev/null | grep '\"type\":\"tool_result\"' | grep -o '\"tool_use_id\":\"[^\"]*\"' | sort -u" | tr -d '\r' || true
}
results() {
  { ids | grep -vxF -f gate-base-ids || true; cat gate-new-ids; } | sort -u >gate-new-ids.tmp
  mv gate-new-ids.tmp gate-new-ids
  wc -l <gate-new-ids
}
# wait_results <至少几个> <最多等几秒>
wait_results() {
  local i
  for ((i = 0; i < $2 * 2; i++)); do
    (($(results) >= $1)) && return 0
    sleep 0.5
  done
  return 1
}
# 最后一个工具结果（最近写过的那份日志里）：文字和是否出错
last_result() {
  android "grep '\"type\":\"tool_result\"' \$(ls -t $HOSTS/*/out.jsonl | head -n 1) | tail -n 1" | jq -c "$RESULT_OF"
}
vd fake "$HERE/fake/phone-gate.jsonl"
ids >gate-base-ids
: >gate-new-ids

send gate-sleep
wait_results 1 30 || { vd shot sleep-timeout.png >/dev/null; echo "第一轮的 open_app 30 秒没有结果"; exit 1; }
[[ $(last_result | jq -r .error) == false ]] || { echo "open_app 出错：$(last_result)"; exit 1; }
# 剧本等这个标记再让进程退出：先读到工具结果，不和进程退出抢；进程退出后对话让后台屏幕睡下
mark seen
wait_text '休眠中' 30 || { vd shot sleep-missing.png >/dev/null; echo "进程退出后 30 秒，后台屏幕没有睡下"; exit 1; }
send gate-wake
wait_results 2 30 || { vd shot wake-timeout.png >/dev/null; echo "第二轮的 screen 30 秒没有结果"; exit 1; }
woke=$(last_result)
echo "接着会话后的 screen：$(jq -r '.text[:120]' <<<"$woke")"
[[ $(jq -r .error <<<"$woke") == false && $(jq -r .text <<<"$woke") == *"刚从休眠中唤醒"* ]] ||
  { echo "后台屏幕没有睡下再唤醒（结果里没有「刚从休眠中唤醒」）"; exit 1; }
echo "后台屏幕睡下后再用时唤醒了"
