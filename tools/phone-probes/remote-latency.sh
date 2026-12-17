#!/bin/bash
# phone-run: --no-launch
# 每条核心 RPC 要多久：Zeta 直连远程主机，经测试版的 Go 中枢（core/diag/LatencyBench，只在测试版的 manifest 里登记）
# 调用 system.cpu。先预热一次，再复用常驻连接跑 WARM 次（默认 20），再经中枢断开重连
# COLD 次（默认 5）。不起 Claude，不建会话。
# 模拟器上连回工作站临时 sshd（经 adb reverse 暴露到 127.0.0.1，测试版的公钥由脚本加进临时 authorized_keys），
# 不经外网，量的是直连的固定开销。真机上连工作站 ~/.ssh/config 里的别名 LATENCY_ALIAS（或 git config zeta.latencyAlias）：
# 地址取 ssh -G 解析出的用户、主机、端口，主机指纹用 ssh-keyscan 取。
# 真机上测试版的公钥要已经在那台主机上（往主机上加公钥是新增访问权限，脚本不做），不在时直连记成失败。
# NETWORK=cellular（只在真机上）：先关掉 Wi-Fi，走蜂窝再测，测完开回。关之前在手机上起一个兜底进程，
# 10 分钟后开回 Wi-Fi（工作站和手机失联时也恢复）；正常收尾时删掉它认的标记，它到点就不动。
#   [LATENCY_ALIAS=<别名>] [NETWORK=cellular] ZETA_PHONE_OWNER=<任务名> [ZETA_DEVICE=phone] tools/phone-run tools/phone-probes/remote-latency.sh
# 产物：latency.txt（次数、中位数、平均、最少、最多，毫秒），samples.txt（LatencyBench 的原始输出）。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-probes/lib.sh"
WARM=${WARM:-20} COLD=${COLD:-5} NETWORK=${NETWORK:-}
[[ -z $NETWORK || ($NETWORK == cellular && $ZETA_DEVICE == phone) ]] || { echo "NETWORK 只能是 cellular，且只在手机上"; exit 1; }

guard=''
cleanup() {
  if [[ -n $guard ]]; then
    android "rm -f $guard; cmd wifi set-wifi-enabled enabled" >/dev/null 2>&1 || true
  fi
  stop_remote_fixture
}
trap cleanup EXIT
trap 'exit 143' TERM INT

if [[ $ZETA_DEVICE == emu ]]; then
  start_remote_fixture --no-launch
  install_fake_claude "$HERE/fake/remote.jsonl"
  target="临时 sshd（127.0.0.1:$PROBE_SSH_PORT）"
  launch_on_fixture
else
  alias=$(zeta_config LATENCY_ALIAS latencyAlias)
  [[ -n $alias ]] || { echo "真机上要连哪台主机：设 LATENCY_ALIAS，或 git config zeta.latencyAlias <工作站 ssh 别名>"; exit 1; }
  zeta_resolve_ssh "$alias"
  target=$SSH_TARGET
  use_host r-latdirect 延迟-直连 "$SSH_TARGET" "$SSH_HOME" "$SSH_HOST_KEY"
  vd launch >/dev/null
fi
echo "直连：$target"
sleep 8 # 启动时连远程主机的那几条命令（会话列表、默认值）跑完，不和计时的抢

if [[ $NETWORK == cellular ]]; then
  guard=/data/local/tmp/zeta-latency-wifi-guard
  [[ $(android 'settings get global wifi_on' | tr -d '\r') == 1 ]] || { echo "Wi-Fi 本来就关着，不动"; exit 1; }
  # 兜底到点时标记还是这次写的才开回 Wi-Fi；正常收尾删掉标记，它到点什么都不做（不靠发信号结束它）
  token=$(date +%s%N)
  android "echo $token > $guard; setsid sh -c 'sleep 600; [ \"\$(cat $guard 2>/dev/null)\" = $token ] && cmd wifi set-wifi-enabled enabled && rm -f $guard' </dev/null >/dev/null 2>&1 &"
  android 'cmd wifi set-wifi-enabled disabled' >/dev/null
  # 等 Wi-Fi 真关了、蜂窝网络可用
  for _ in $(seq 30); do
    [[ $(android 'settings get global wifi_on' | tr -d '\r') == 0 ]] && android "ping -c 1 -W 3 $SSH_HOST >/dev/null 2>&1" && break
    sleep 2
  done
  [[ $(android 'settings get global wifi_on' | tr -d '\r') == 0 ]] || { echo "Wi-Fi 没关掉"; exit 1; }
  echo "已关 Wi-Fi，走蜂窝"
  sleep 3 # Zeta 收到换网络、断开旧连接
fi

t0=$(android 'date +%s' | tr -d '\r')
android "am broadcast -n $PKG/com.dzshzx.zeta.core.diag.LatencyBench --ei warm $WARM --ei cold $COLD" >/dev/null
for _ in $(seq 240); do
  android "logcat -d -v raw -s ZetaLatency -t '$t0.000'" | tr -d '\r' >samples.txt
  grep -qx "done" samples.txt && break
  sleep 0.5
done
grep -qx "done" samples.txt || { echo "LatencyBench 两分钟没跑完"; cat samples.txt; exit 1; }

# 一列毫秒数 → 次数、中位数、平均、最少、最多
stats() {
  sort -n | awk '{ a[NR] = $1; s += $1 }
    END { if (NR) printf "%d 次，中位 %.0f，平均 %.0f，最少 %.0f，最多 %.0f\n", NR, NR % 2 ? a[(NR + 1) / 2] : (a[NR / 2] + a[NR / 2 + 1]) / 2, s / NR, a[1], a[NR] }'
}
{
  echo "每条核心 RPC（system.cpu）从发出到收齐结果，毫秒；直连：$target；网络：${NETWORK:-默认}"
  for kind in warm cold; do
    case $kind in warm) what=复用连接 ;; cold) what=重新握手 ;; esac
    line=$(awk -v k=$kind '$1 == "sample" && $2 == k && $4 == 0 { print $3 }' samples.txt | stats)
    [[ -z $line ]] || echo "$what：$line"
  done
} | tee latency.txt

bad=$(grep -E '^(skip|stderr) ' samples.txt || true)
failed=$(awk '$1 == "sample" && $4 != 0' samples.txt)
if [[ -n $bad$failed ]]; then
  echo "没量成："
  printf '%s\n' "$bad" "$failed" | grep -v '^$'
  exit 1
fi
