#!/bin/bash
# 本机 Debian 对话：测试版在手机本机的 Debian 上开新对话，真 Claude（测试版新对话默认补 Haiku，见 docs/testing.md）答两轮，
# 核对两轮都正常结束、回答里有这次要它说的记号，第二轮接着的还是同一个托管进程，模型是 Haiku。
# 截图 first.png、second.png。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-probes/real-claude.sh
# 测试会话带记号（zeta-local-one-<随机>），开头和收尾都按记号收掉：结束接着它的托管进程，删会话记录和托管目录。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-probes/lib.sh"

NONCE=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
ONE=zeta-local-one-$NONCE TWO=zeta-local-two-$NONCE
MARK=/data/local/tmp/zeta-local-chat.mark
# 上次被打断时留下的测试会话也按记号的样子收掉
reap_marked 'zeta-local-(one|two)-[0-9a-f]{8}'
android "touch $MARK"
trap 'reap_marked "zeta-local-(one|two)-[0-9a-f]{8}"; android "rm -f $MARK" >/dev/null 2>&1 || true' EXIT

# real_log：这次的托管日志（比 MARK 新、不是假 Claude 起的、最新的那份；设备由 phone-run 独占，这期间只有这个测试起对话）；
# 只看已经答完过一轮的（中枢查模型清单时另起的 claude 不答话）；不按记号找：Claude 出错时回答里没有记号，要靠它把错报出来。
# 还没有时是空的
real_log() {
  android "set -- \$(find $HOSTS -mindepth 2 -maxdepth 2 -name out.jsonl -newer $MARK 2>/dev/null); [ \$# -gt 0 ] || exit 0; for f in \$(ls -t \"\$@\"); do \\
grep -q '\"fake_claude\":true' \$f || ! grep -q '\"type\":\"result\"' \$f || { echo \$f; break; }; done; true" | tr -d '\r'
}

# wait_real <第几轮> <最多等几秒>：等日志里有第 n 个 result，放进 RESULT
wait_real() {
  local n=$1 i count
  for ((i = 0; i < $2; i++)); do
    [[ -n $log ]] || log=$(real_log)
    if [[ -n $log ]]; then
      count=$(android "grep -c '\"type\":\"result\"' $log" | tr -d '\r' || true)
      if ((${count:-0} >= n)); then
        RESULT=$(android "grep '\"type\":\"result\"' $log | sed -n '${n}p'")
        return 0
      fi
    fi
    sleep 1
  done
  echo "第 $n 轮 $2 秒没等到回答（日志：${log:-还没找到带记号的托管日志}）"
  return 1
}

# check_turn <第几轮> <记号>：这一轮正常结束、回答里有记号
check_turn() {
  [[ $(jq -r '.is_error' <<<"$RESULT") == false ]] ||
    { echo "第 $1 轮出错结束：$(jq -r '.result // .subtype' <<<"$RESULT" | head -c 200)"; return 1; }
  [[ $(jq -r '.result' <<<"$RESULT") == *"$2"* ]] || { echo "第 $1 轮的回答里没有 $2"; return 1; }
}

log=''
new_chat
send "Reply with exactly $ONE and nothing else. Do not use any tools."
wait_real 1 150 || { vd shot first-timeout.png >/dev/null; exit 1; }
check_turn 1 "$ONE"
host_dir=${log%/out.jsonl}
pid=$(android "cat $host_dir/pid" | tr -d '\r')
model=$(android "grep -m1 '\"subtype\":\"init\"' $log" | jq -r '.model')
echo "第一轮答完（模型 $model）"
[[ $model == *haiku* ]] || { echo "测试版新对话没默认用 Haiku：$model"; exit 1; }
sleep 1.5
vd shot first.png >/dev/null

send "Now reply with exactly $TWO and nothing else."
wait_real 2 150 || { vd shot second-timeout.png >/dev/null; exit 1; }
check_turn 2 "$TWO"
after=$(android "cat $host_dir/pid" | tr -d '\r')
[[ $after == "$pid" ]] || { echo "第二轮换了托管进程（$pid → $after）"; exit 1; }
sleep 1.5
vd shot second.png >/dev/null
echo "本机 Debian 上真 Claude 答完两轮，接着的是同一个进程"
