#!/bin/bash
# 直连远程主机用 Android 密钥库里的私钥（只留手机系统这一段）：
# 1. 主机页把经 Debian 连的主机改成 Zeta 直连：从 Debian 的 ~/.ssh/config 探通，把命中的 Debian 私钥用 AndroidKeyStore 加密存进
#    应用私有目录（files/ssh_keys/<编号>.enc，里面不是明文私钥），设备清单记下这把密钥；
# 2. 删掉 Debian 里的原私钥、让测试版找不到 Debian（rootfs 指向不存在的目录），冷启动后 zeta-hub 经应用解密这把密钥直连、答完一轮，
#    测试版底下没有 ssh 进程（连接在应用里，不经 Debian 的 OpenSSH）。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/remote-direct.sh
#
# 由单元测试管的：直连断线重连后接回同一个托管进程、第二轮答完（Go 的 hub/remote_e2e_test.go 的
# TestDirectReconnectKeepsHostedProcess）；迁移时指纹不符弹「主机指纹与记录不符」、设备清单不动，探通后设置页把直连、地址、
# 主机公钥、密钥写进中枢的设备清单（Robolectric 的 DebianDirectSwitchTest）；从 ~/.ssh/config 解析、known_hosts 核对、
# 成功后才存私钥（DebianDirectMigrationTest）。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

NEWER=/data/local/tmp/zeta-remote-direct.mark
SSH_DIR="$ROOTFS/home/$ZETA_LINUX_USER/.ssh"
SSH_BAK=/data/local/tmp/zeta-rd-ssh-bak
KEY_STORE_DIR="/data/user/0/$PKG/files/ssh_keys"

cleanup() {
  android "rm -f $NEWER" >/dev/null 2>&1 || true
  android "if [ -d $SSH_BAK ]; then
    if [ -f $SSH_BAK/config ]; then cat $SSH_BAK/config > $SSH_DIR/config; else rm -f $SSH_DIR/config; fi
    if [ -f $SSH_BAK/authorized_keys ]; then cat $SSH_BAK/authorized_keys > $SSH_DIR/authorized_keys; fi
    rm -rf $SSH_BAK
  fi
  rm -f $SSH_DIR/zeta_e2e_ed25519 $SSH_DIR/zeta_e2e_ed25519.pub $SSH_DIR/zeta_e2e_kh
  rm -rf $KEY_STORE_DIR" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# 连接在应用里，不经 Debian 的 OpenSSH
no_app_ssh() { [[ -z $(app_ssh_pids) ]] || { echo "测试版底下有 ssh 进程：走的是 Debian 的 OpenSSH，不是直连"; return 1; }; }

vd fake "$HERE/fake/remote.jsonl"
ensure_loopback_sshd
hostkey=$(android "cut -d' ' -f2 $ROOTFS/etc/ssh/ssh_host_ed25519_key.pub" | tr -d '\r')
[[ -n $hostkey ]] || { echo "读不到 sshd 的 Ed25519 主机密钥"; exit 1; }

# ---- 1. 经 Debian 的主机改成直连：Debian 私钥加密存进密钥库 ----
android "rm -rf $SSH_BAK $KEY_STORE_DIR && mkdir -p $SSH_BAK
  [ -f $SSH_DIR/config ] && cp -a $SSH_DIR/config $SSH_BAK/config || true
  [ -f $SSH_DIR/authorized_keys ] && cp -a $SSH_DIR/authorized_keys $SSH_BAK/authorized_keys || true"

# 在 Debian 中生成临时测试私钥；authorized_keys 去掉 Zeta 自带的测试公钥，只放行这把私钥；known_hosts 记着 sshd 真的主机公钥
test_pub_line=$(android "cat $TEST_PUB 2>/dev/null" | tr -d '\r' || true)
vd debian "set -e
  mkdir -p ~/.ssh && chmod 700 ~/.ssh
  rm -f ~/.ssh/zeta_e2e_ed25519 ~/.ssh/zeta_e2e_ed25519.pub ~/.ssh/zeta_e2e_kh
  ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/zeta_e2e_ed25519 -C zeta-e2e-imported
  printf '[127.0.0.1]:8022 ssh-ed25519 %s\n' '$hostkey' > ~/.ssh/zeta_e2e_kh
  chmod 600 ~/.ssh/zeta_e2e_kh
  touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
  grep -vxF '${test_pub_line:-no-test-key}' ~/.ssh/authorized_keys > ~/.ssh/authorized_keys.new || true
  cat ~/.ssh/zeta_e2e_ed25519.pub >> ~/.ssh/authorized_keys.new
  cat ~/.ssh/authorized_keys.new > ~/.ssh/authorized_keys
  rm -f ~/.ssh/authorized_keys.new
  {
    printf 'Host zeta-e2e-loopback\n'
    printf '    HostName 127.0.0.1\n'
    printf '    Port 8022\n'
    printf '    User %s\n' '$ZETA_LINUX_USER'
    printf '    IdentityFile ~/.ssh/zeta_e2e_ed25519\n'
    printf '    UserKnownHostsFile ~/.ssh/zeta_e2e_kh\n'
    printf '\n'
    [ -f ~/.ssh/config ] && cat ~/.ssh/config || true
  } > ~/.ssh/config.new
  mv ~/.ssh/config.new ~/.ssh/config
  chmod 600 ~/.ssh/config"
restart_loopback_sshd

mig_id=r-e2emigrate
vd hub-prefs-set \
  "remoteHosts=[{\"id\":\"$mig_id\",\"name\":\"迁移测试\",\"target\":\"zeta-e2e-loopback\",\"home\":\"/home/$ZETA_LINUX_USER\",\"cwd\":\"/home/$ZETA_LINUX_USER\",\"via\":\"debian\"}]" \
  "backend=local"
vd launch
wait_text '.' 30 || { echo "冷启动后一直没有控件"; vd shot migrate-launch-missing.png >/dev/null; exit 1; }
# shown <在的控件> <不在的控件> <最多等几秒>：读得到前一个、读不到后一个（无障碍服务连着、新页面滑进来盖住了旧页面）。
# 滑入动画没放完时，旧页面的控件还读得到，这时滑屏会落到底下那一页、或被当成点按
on_page() { [[ -n $(vd nodes "$1") && -z $(vd nodes "$2") ]]; }
shown() { until_ok "$3" on_page "$1" "$2"; }
# scroll_to <控件>：往下滑到读得到它。每次滑之前先等读得到控件（无障碍服务连上），读不到时不盲滑
scroll_to() {
  local _
  for _ in 1 2 3 4 5 6 7 8; do
    wait_text '.' 15 || { echo "读不到控件：测试版的无障碍服务没连上"; return 1; }
    [[ -n $(vd nodes "$1") ]] && return 0
    vd swipe 600 2000 600 800 400 >/dev/null
  done
  wait_text "$1" 5
}

# 进入设置首页 → 迁移测试主机页 → 滚到连接方式
android "am start --display $DISPLAY_ID --activity-single-top -n $PKG/com.dzshzx.zeta.ui.MainActivity --es com.dzshzx.zeta.extra.SETTINGS_PAGE Permissions >/dev/null"
wait_text '^权限与状态$' 30 || { echo "没打开权限健康页"; vd shot migrate-permissions-missing.png >/dev/null; exit 1; }
vd key 4 >/dev/null
shown '^迁移测试$' '^权限与状态$' 15 || { echo "设置页找不到「迁移测试」"; vd shot migrate-settings-missing.png >/dev/null; exit 1; }
vd tap-text '^迁移测试$' >/dev/null
shown '^新对话默认工具$' '^添加远程设备$' 15 || { echo "没进到「迁移测试」的主机页"; vd shot migrate-host.png >/dev/null; exit 1; }
scroll_to '^连接方式$' || { echo "主机页找不到「连接方式」"; vd shot migrate-via-missing.png >/dev/null; exit 1; }

vd tap-text '^连接方式$' >/dev/null
sleep 1
wait_text '^Zeta 直连$' 5 || { echo "连接方式菜单里找不到「Zeta 直连」"; vd shot migrate-menu-missing.png >/dev/null; exit 1; }
vd tap-text '^Zeta 直连$' >/dev/null
migrated=''
for _ in $(seq 30); do
  cur=$(hub_pref remoteHosts)
  if [[ $(jq -r '.[0].via // empty' <<<"$cur") == "direct" ]]; then
    migrated=$cur
    break
  fi
  sleep 1
done
[[ -n $migrated ]] || { echo "30 秒内未完成 Debian → 直连迁移：$(hub_pref remoteHosts)"; vd shot migrate-direct-timeout.png >/dev/null; exit 1; }
vd shot migrate-direct.png >/dev/null
mig_key=$(jq -r '.[0].key // empty' <<<"$migrated")
[[ $mig_key == k-* ]] || { echo "迁移后未记录导入密钥编号：$migrated"; exit 1; }
enc=$KEY_STORE_DIR/$mig_key.enc
android "[ -s $enc ]" || { echo "密钥库密文文件不存在：$enc"; exit 1; }
# 存的是 AndroidKeyStore 加密过的密文：里面没有 OpenSSH 私钥的明文标记
if android "grep -q 'PRIVATE KEY' $enc"; then echo "$enc 里是明文私钥，没经密钥库加密"; exit 1; fi
echo "已从 Debian SSH 配置迁移为直连，导入的密钥 $mig_key 加密存在 $enc"

# ---- 2. 没有 Debian、删掉 Debian 原私钥：冷启动后解密导入的密钥直连 ----
vd debian "rm -f ~/.ssh/zeta_e2e_ed25519 ~/.ssh/zeta_e2e_ed25519.pub"
android "touch $NEWER"
log=''
vd hub-prefs-set "remoteHosts=$migrated" "backend=$mig_id"
vd prefs-set "rootfs=/data/local/zeta/no-debian-for-this-test"
vd launch
sleep 6 # 冷启动后马上输入会丢字

send "imported-1"
wait_result 1 40 || { vd shot imported-timeout.png >/dev/null; keep_evidence imported-timeout; exit 1; }
sleep 1.5
vd shot imported-key.png >/dev/null
no_app_ssh
[[ $RESULT == *"第一轮"* ]] || { echo "用导入密钥直连的回答不对：$RESULT"; exit 1; }
echo "没有 Debian、删掉原私钥后，冷启动用密钥库里的导入密钥直连认证并完成对话"
