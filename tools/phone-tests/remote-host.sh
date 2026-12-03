#!/bin/bash
# 远程主机经 Debian 的 OpenSSH：测试版的侧栏切到一台经 Debian 连的远程主机，冷启动后应用经 su 进 Debian 的 chroot 起 ssh
# （订阅那台的会话列表），核对测试版底下有 ssh 子进程、它们跑在 Debian 的根目录里。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/remote-host.sh
#
# 只留手机系统这一段接线。对话经 OpenSSH（ControlMaster）答一轮、掐断 ssh 客户端后自动重连、接回同一个托管进程、第二轮答完，
# 由 Go 的 hub/remote_e2e_test.go（TestConversationViaDebianOpenSSH，这台电脑上真的 OpenSSH 客户端连测试 SSH 服务器）测。
#
# 远程主机是设备自己的 Debian：经 127.0.0.1:8022 的 sshd 连回自己（ssh://<Linux 用户>@127.0.0.1:8022）。设备上要先准备好（一次）：
# 在 Debian 里装好并起着 sshd（设置 › Linux 环境 › SSH 服务），Linux 用户有一把密钥、它的公钥在自己的 authorized_keys 里。
# vd stop 改回 remoteHosts、backend 两项设置和假 Claude。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

# vd fake 放好进 Debian 的进入脚本（回环 sshd 没在跑时靠它起），也免得有对话时起真的 Claude
vd fake "$HERE/fake/remote.jsonl"
use_loopback_host r-phonetest
vd launch

pids=''
for _ in $(seq 60); do
  pids=$(app_ssh_pids | xargs)
  [[ -n $pids ]] && break
  sleep 0.5
done
[[ -n $pids ]] || { echo "冷启动 30 秒后测试版底下还没有 ssh 进程：没经 Debian 的 OpenSSH 连那台主机"; exit 1; }
for p in $pids; do
  root=$(android "readlink /proc/$p/root" | tr -d '\r')
  [[ $root == "$ROOTFS" ]] || { echo "ssh 进程 $p 的根目录是 $root，不是 Debian（$ROOTFS）"; exit 1; }
done
echo "测试版经 su 在 Debian 里起了 ssh：$pids"
