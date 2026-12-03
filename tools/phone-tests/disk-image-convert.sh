#!/bin/bash
# 磁盘镜像（assets/zeta_image_android.sh）之一：测试版起来后磁盘上的 image.sh 是这一版的；每次跑都真的转换一次：
#   - 环境还是普通目录时，把它转成 16 GB 的镜像（之后 disk-image-maintain.sh、disk-image-page.sh 要用镜像）；
#   - 已经是镜像时，在临时目录 $T 下搭一个小环境（Debian 自己的 bash、tar 和它们要的库），用同一份 image.sh
#     （只把它写死的几个路径换到 $T 下）把它转成 2 GB 的镜像，真的环境不动。
# 两种都核对转换后的状态、文件数、标签、开机脚本，镜像里还能执行环境里的程序；再在真的镜像上写入又删掉 64 MB，释放空间要放出空间。
# 接着跑 disk-image-maintain.sh、disk-image-page.sh：
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/disk-image-convert.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
. "$HERE/disk-image-lib.sh"

# 测试版就绪时把应用里的这份脚本写到磁盘上
for _ in $(seq 30); do
  android "[ -f /data/local/zeta/image.sh ]" && break
  sleep 1
done
android "cat /data/local/zeta/image.sh" | cmp -s - "$ZETA_ROOT/app/src/main/assets/zeta_image_android.sh" ||
  { echo "磁盘上的 image.sh 和这一版的不一样"; exit 1; }

# 临时环境的目录：和真的环境在同一个上级目录下（同样的 SELinux 标签），收尾整个删掉
T=/data/local/zeta/image-convert-test
g() { echo "$BB nsenter -t 1 -m -- $*"; }
cleanup() {
  # 先卸下临时镜像（转换中途的新镜像挂在环境里面），再删目录；路径写死，不会删到别处
  android "for m in $T/debian/rootfs/.zeta-image-new $T/debian/rootfs; do $BB grep -q \" \$m \" /proc/1/mounts && $(g "$BB umount \$m"); done; rm -rf $T" || true
}
trap cleanup EXIT

# converted <镜像上限 GB> <转换前的文件数>：转换做完后的状态、文件数、标签、开机脚本，镜像里能执行环境的 bash
converted() {
  [[ $(value image) == 1 && $(value mounted) == 1 && $(value old) == 1 ]] || { echo "转换后的状态不对：$STATUS"; exit 1; }
  [[ $(value size) == "$(gib "$1")" ]] || { echo "镜像上限不是 $1 GB：$(value size)"; exit 1; }
  local copied label
  copied=$(android "find $R -xdev | wc -l")
  # 原来的每个文件都在（镜像根目录多一个 lost+found）
  ((copied >= $2)) || { echo "转换前 $2 个文件，镜像里只有 $copied 个"; exit 1; }
  # 文件跟着上级目录标成和原来一样的 system_data_file
  label=$(android "ls -Zd $R/bin $R/bin/bash" | awk '{print $1}' | sort -u)
  [[ $label == u:object_r:system_data_file:s0 ]] || { echo "镜像里的标签不对：$label"; exit 1; }
  android "[ -f $IMG_BASE/debian/rootfs.img ] && [ -x $R/bin/bash ]" || { echo "镜像文件或环境的 bash 不在"; exit 1; }
  [[ $(android "$(g "$BB chroot $R /bin/bash -c 'echo ok'")" | tr -d '\r') == ok ]] || { echo "镜像里执行不了环境的 bash"; exit 1; }
  echo "转换前后各 $2、$copied 个文件"
}

status
if [[ $(value image) == 0 ]]; then
  [[ $(value convertible) == 1 ]] || { echo "没有可以转换的环境：$STATUS"; exit 1; }
  echo "== 环境还是普通目录：转成 16 GB 的镜像"
  files=$(android "find $R -xdev | wc -l")
  image start convert 16
  wait_op convert
  converted 16 "$files"
  debian_ok convert
else
  echo "== 环境已经是镜像：在 $T 下转换一个临时环境"
  cleanup
  # 同一份脚本，只把写死的路径换到 $T 下（换完除注释外不该再有真环境的路径）：环境、锁和状态（BASE）、脚本自己（SELF）、开机脚本（BOOT）、工作区（WORKSPACE）
  android "mkdir -p $T/debian/rootfs && sed -e 's#^BASE=/data/local/zeta/debian\$#BASE=$T/debian#' \
    -e 's#^SELF=/data/local/zeta/image.sh\$#SELF=$T/image.sh#' -e 's#^BOOT=/data/adb/service.d/89-zeta-image.sh\$#BOOT=$T/89-zeta-image.sh#' \
    -e 's#^WORKSPACE=/data/local/zeta/workspace\$#WORKSPACE=$T/workspace#' /data/local/zeta/image.sh > $T/image.sh"
  patched=$(android "cat $T/image.sh")
  for line in "BASE=$T/debian" "SELF=$T/image.sh" "BOOT=$T/89-zeta-image.sh" "WORKSPACE=$T/workspace"; do
    [[ $(grep -cxF "$line" <<<"$patched") == 1 ]] || { echo "临时脚本里没换好：$line"; exit 1; }
  done
  ! grep -qE '/data/local/zeta/(debian|image\.sh|workspace)|89-zeta-image' <<<"$(grep -vE "^(BASE|SELF|BOOT|WORKSPACE)=|^ *#" <<<"$patched")" ||
    { echo "临时脚本里还有真环境的路径"; exit 1; }
  # 小环境：Debian 的 bash、tar 和 ldd 列出的库（符号链接取实际文件；ldd 给几个文件时每个前面有一行「文件名:」，不算），
  # 用 Debian 自己的 tar 打包、BusyBox 的 tar 解开
  android "set -e -o pipefail; libs=\$($(g "$BB chroot $ROOTFS /usr/bin/ldd /bin/bash /bin/tar") | $BB awk '/=> \\// {print \$3} \$1 ~ /^\\// && \$1 !~ /:\$/ {print \$1}' | $BB sort -u); \
    $(g "$BB chroot $ROOTFS /bin/tar -chf - /bin/bash /bin/tar \$libs") | $BB tar -xf - -C $T/debian/rootfs"
  IMG_BASE=$T R=$T/debian/rootfs
  files=$(android "find $R -xdev | wc -l")
  status
  [[ $(value image) == 0 && $(value convertible) == 1 ]] || { echo "临时环境不能转换：$STATUS"; exit 1; }
  image start convert 2
  wait_op convert
  converted 2 "$files"
  android "[ -f $T/89-zeta-image.sh ] && grep -qF '$T/image.sh' $T/89-zeta-image.sh" || { echo "临时环境没有写开机脚本"; exit 1; }
  cleanup
  android "[ ! -e $T ] && ! $BB grep -q ' $T/' /proc/1/mounts" || { echo "临时环境没收拾干净：$T 还在或还挂着"; exit 1; }
  IMG_BASE=/data/local/zeta R=$ROOTFS
fi
# 真的环境的开机脚本：转换时写；早先转的、缺了的由 mount 补上
image mount
android "[ -f /data/adb/service.d/89-zeta-image.sh ]" || { echo "没有开机脚本"; exit 1; }

status
before=$(value alloc)
android "$BB dd if=/dev/urandom of=$R/tmp/zeta-image-test bs=1048576 count=64 2>/dev/null && sync && rm $R/tmp/zeta-image-test && sync"
out=$(image trim)
trimmed=$(sed -n 's/^trimmed=//p' <<<"$out")
((${trimmed:-0} > 0)) || { echo "fstrim 没放出空间：$out"; exit 1; }
status
echo "释放空间：放出 $trimmed 字节，镜像实占 $before → $(value alloc) 字节"
