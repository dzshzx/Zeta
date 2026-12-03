#!/bin/bash
# 手机换网络时，Zeta 关掉经 Debian 连远程主机的 ssh 主连接：测试版的侧栏切到设备自己的 Debian（经 Debian 的 OpenSSH，
# 同 remote-host.sh），等 Debian 里有了 Zeta 的 ControlMaster 主连接，开关一次飞行模式（系统的默认网络回调报断网、恢复），
# 核对 Zeta 自己关掉了这条主连接（连的是 127.0.0.1，换网络本身断不了它，主连接没了只能是 Zeta 关的）。
# 开关飞行模式会断掉设备的网络，所以只在模拟器上跑。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/remote-network-change.sh
#
# 只留手机系统这一段：系统网络回调 → 中枢 drop_all → 主连接被关。哪些回调要断开重连由 NetworkChangeTest 测；关掉主连接、
# 重连后接回同一个托管进程、下一轮答完，由 Go 的 hub/remote_e2e_test.go（TestConversationViaDebianOpenSSH）测。
#
# 设备上的准备同 remote-host.sh。vd stop 改回 remoteHosts、backend 两项设置和假 Claude，飞行模式在退出时关掉。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
[[ $ZETA_DEVICE == emu ]] || { echo "这个测试要开关飞行模式，只在模拟器上跑"; exit 2; }
trap 'android "cmd connectivity airplane-mode disable" >/dev/null 2>&1 || true' EXIT

# vd fake 放好进 Debian 的进入脚本（回环 sshd 没在跑时靠它起），也免得有对话时起真的 Claude
vd fake "$HERE/fake/remote.jsonl"
use_loopback_host r-phonetest debian
vd launch

# Debian 里 Zeta 的 ssh 主连接：OpenSSH 把它的进程标题改成「ssh: <ControlPath> [mux]」。
# 读一次 ps 再在本地过滤：逐个进程起 tr 读 cmdline，设备忙时会拖过 vd sh 的限时。用 CMDLINE 列：ARGS 列会去掉
# 第一个参数里最后一个 / 之前的部分，标题只剩「zeta-… [mux]」。
masters() {
  android "ps -A -w -o PID,CMDLINE" | tr -d '\r' |
    awk '{ pid = $1; $1 = ""; if ($0 ~ /^ ssh: .*\/\.ssh\/zeta-.* \[mux\]/) print pid }' | xargs
}

before=''
for _ in $(seq 60); do
  before=$(masters)
  [[ -n $before ]] && break
  sleep 0.5
done
[[ -n $before ]] || { echo "冷启动 30 秒后 Debian 里还没有 Zeta 的 ssh 主连接：没经 Debian 的 OpenSSH 连那台主机"; exit 1; }
echo "开关一次飞行模式；Zeta 的 ssh 主连接：$before"
android "cmd connectivity airplane-mode enable"
sleep 2
android "cmd connectivity airplane-mode disable"
gone=0
for _ in $(seq 40); do
  gone=1
  for p in $before; do alive "$p" && gone=0; done
  ((gone)) && break
  sleep 0.5
done
((gone)) || { keep_evidence still-there; echo "换网络 20 秒后原来的主连接（$before）还在：Zeta 没关它"; exit 1; }
echo "换网络后原来的主连接已由 Zeta 关掉"
