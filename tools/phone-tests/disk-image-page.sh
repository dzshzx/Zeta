#!/bin/bash
# 磁盘镜像之三（先跑 disk-image-convert.sh）：删除转换前的目录（还在的话），再用假 Claude 跑一轮，确认做完维护后 Zeta 还能用这个环境。
# 「磁盘镜像」页显示什么由单元测试覆盖（DiskImagePageTest）。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/disk-image-page.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
. "$HERE/disk-image-lib.sh"

status
if [[ $(value old) == 1 ]]; then
  image start delete-old
  wait_op delete-old
  android "[ ! -e /data/local/zeta/debian/rootfs.old ]" || { echo "旧目录还在"; exit 1; }
fi

# 做完维护后 Zeta 还能在这个环境里跑一轮（核心断开后自己重连）
vd launch >/dev/null
sleep 10
new_chat
vd fake "$HERE/fake/text.jsonl"
send "fake-after-image"
wait_result 1 60 || { vd shot after-image.png >/dev/null; exit 1; }
[[ $(jq -r .is_error <<<"$RESULT") == false ]] || { echo "维护后这一轮出错：$RESULT"; exit 1; }
echo "维护后假 Claude 照常跑完一轮"
