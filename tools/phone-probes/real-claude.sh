#!/bin/bash
# 远程主机真 Claude 对话：测试版直连指定远程主机（ZETA_PROBE_SSH 或 git config zeta.probeSsh）开新对话，
# 真 Claude（测试版新对话默认补 Haiku，见 docs/testing.md）答两轮，核对两轮都正常结束、回答里有这次要它说的记号，
# 第二轮接着的还是同一个托管进程，模型是 Haiku。
# 要求测试版的 SSH 公钥（zeta_ssh.pub）已在该远程主机的 authorized_keys 里（脚本不主动加公钥）。
# 截图 first.png、second.png。
#   ZETA_PROBE_SSH=<SSH 别名> ZETA_PHONE_OWNER=<任务名> [ZETA_DEVICE=phone] tools/phone-run tools/phone-probes/real-claude.sh
# 测试会话带记号（zeta-real-one-<随机>），开头和收尾都按记号在远程主机上收掉：结束接着它的托管进程，删会话记录和托管目录。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-probes/lib.sh"

PROBE_SSH_ALIAS=$(zeta_config ZETA_PROBE_SSH probeSsh)
[[ -n $PROBE_SSH_ALIAS ]] || { echo "请指定远程主机 SSH 别名：设 ZETA_PROBE_SSH，或 git config zeta.probeSsh <别名>" >&2; exit 2; }

read -r user host port jump < <(ssh -G -- "$PROBE_SSH_ALIAS" |
  awk '$1 == "user" { u = $2 } $1 == "hostname" { h = $2 } $1 == "port" { p = $2 } $1 == "proxyjump" { j = $2 }
    END { print u, h, p, (j == "" ? "none" : j) }')
[[ $jump == none ]] || { echo "$PROBE_SSH_ALIAS 经跳板（$jump）：直连连不到同一处" >&2; exit 1; }
home=$(ssh -o BatchMode=yes -- "$PROBE_SSH_ALIAS" 'printf %s "$HOME"')
[[ -n $home ]] || { echo "连 $PROBE_SSH_ALIAS 取不到家目录" >&2; exit 1; }
hostkey=$(ssh-keyscan -p "$port" -t ed25519 -- "$host" 2>/dev/null | awk '$2 == "ssh-ed25519" { print $3 }')
[[ $hostkey =~ ^AAAAC3NzaC1lZDI1NTE5[A-Za-z0-9+/=]+$ ]] || { echo "取不到 $host:$port 的 Ed25519 主机公钥" >&2; exit 1; }
[[ $host == *:* ]] && direct_target="$user@[$host]:$port" || direct_target="$user@$host:$port"

HOSTS="$home/.cache/zeta-dev/hosts"
vd hub-prefs-set \
  "remoteHosts=[{\"id\":\"r-real-claude\",\"name\":\"实测主机\",\"target\":\"$direct_target\",\"home\":\"$home\",\"cwd\":\"$home\",\"via\":\"direct\",\"hostKey\":\"$hostkey\"}]" \
  "backend=r-real-claude" >/dev/null
vd launch >/dev/null
sleep 8

NONCE=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
ONE=zeta-real-one-$NONCE TWO=zeta-real-two-$NONCE
MARK="/tmp/zeta-real-chat-$$.mark"
NEWER=$MARK
# 上次被打断时留下的测试会话也按记号的样子收掉
reap_marked 'zeta-real-(one|two)-[0-9a-f]{8}'
run_probe_host "touch '$MARK'"
trap 'reap_marked "zeta-real-(one|two)-[0-9a-f]{8}"; run_probe_host "rm -f '\''$MARK'\''" >/dev/null 2>&1 || true' EXIT

# check_turn <第几轮> <记号>：这一轮正常结束、回答里有记号
check_turn() {
  [[ $(jq -r '.is_error' <<<"$RESULT") == false ]] ||
    { echo "第 $1 轮出错结束：$(jq -r '.result // .subtype' <<<"$RESULT" | head -c 200)"; return 1; }
  [[ $(jq -r '.result' <<<"$RESULT") == *"$2"* ]] || { echo "第 $1 轮的回答里没有 $2"; return 1; }
}

log=''
new_chat
send "Reply with exactly $ONE and nothing else. Do not use any tools."
wait_result --real --interval 1 1 150 || { vd shot first-timeout.png >/dev/null; exit 1; }
check_turn 1 "$ONE"
host_dir=${log%/out.jsonl}
pid=$(run_probe_host "cat '$host_dir/meta.json'" | jq -r .pid)
model=$(run_probe_host "grep -m1 '\"subtype\":\"init\"' '$log'" | jq -r '.model')
echo "第一轮答完（模型 $model）"
[[ $model == *haiku* ]] || { echo "测试版新对话没默认用 Haiku：$model"; exit 1; }
sleep 1.5
vd shot first.png >/dev/null

send "Now reply with exactly $TWO and nothing else."
wait_result --real --interval 1 2 150 || { vd shot second-timeout.png >/dev/null; exit 1; }
check_turn 2 "$TWO"
after=$(run_probe_host "cat '$host_dir/meta.json'" | jq -r .pid)
[[ $after == "$pid" ]] || { echo "第二轮换了托管进程（$pid → $after）"; exit 1; }
sleep 1.5
vd shot second.png >/dev/null
echo "远程主机（$PROBE_SSH_ALIAS）上真 Claude 答完两轮，接着的是同一个进程"
