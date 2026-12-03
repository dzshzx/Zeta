#!/bin/bash
# 强行停掉测试版，托管的 Claude Code 进程照样在：它的去留只看主机的闲置超时，和 Zeta 在不在无关（托管进程不在本应用的进程组里）。
# 摆一份测试会话，测试版换用假 Claude（剧本 fake/remote.jsonl 的第一轮），按会话号打开它发一轮、等它答完，记下托管的进程，
# am force-stop 测试版后核对进程还在。只在模拟器上跑。离开屏幕后前台服务停下由 ForegroundServiceReleaseTest 管，当前对话放开由
# IdleRetireTest 管，核心不再接着、回来接上同一个进程由 Go 的 helper/conv TestReleaseWhenIdle 与 helper/hosttest 管。
# 假 Claude 不写会话记录：会话要先摆好，核心才按它带 --resume 起进程。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/release-when-unwatched.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
DIR=/tmp/zeta-release-unwatched
ID=$(cat /proc/sys/kernel/random/uuid)
NEWER=/data/local/tmp/zeta-release-unwatched.mark
trap 'drop_session $ID $DIR; android "rm -f $NEWER" >/dev/null 2>&1 || true' EXIT

android "touch $NEWER"
vd fake "$HERE/fake/remote.jsonl"
seed_session "$ID" "$DIR" "release probe" "probe reply"
open_conversation "$ID" 10 # 冷启动后马上输入会丢字
send "fake-release-1"
wait_result 1 40 || exit 1
dir=${log%/out.jsonl}
pid=$(android "cat $dir/pid" | tr -d '\r')
echo "托管的进程 $pid"

android "am force-stop $PKG"
sleep 2
alive "$pid" || { echo "强行停掉测试版，进程跟着没了"; exit 1; }
echo "强行停掉测试版，托管的进程照样在"
