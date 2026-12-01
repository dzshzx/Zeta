#!/bin/bash
# 直连远程主机端到端验证（覆盖三条主路）：
# 1. Zeta 自带密钥直连（无 Debian）：测两轮对话断线重连、无 ssh 进程、经直连自动安装 zeta-helper。
# 2. 从手机 Debian 的 ~/.ssh/config 转直连（含指纹不符拦截）：
#    - known_hosts 主机指纹不符时停下弹「主机指纹与记录不符」，不自动信任、保持经 Debian；
#    - known_hosts 匹配时自动探通并把命中的 Debian 私钥加密存入密钥库，主机切为 direct 并记下 key 与 hostKey。
# 3. 用已导入密钥直连（无 Debian，且删掉 Debian 原私钥文件、authorized_keys 仅放行导入密钥）：
#    - 确认重启后 zeta-hub 经应用解密导入密钥完成直连认证与对话。
#
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/remote-direct.sh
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
  rm -f $SSH_DIR/zeta_e2e_ed25519 $SSH_DIR/zeta_e2e_ed25519.pub $SSH_DIR/zeta_e2e_wrong $SSH_DIR/zeta_e2e_wrong.pub $SSH_DIR/zeta_e2e_kh
  rm -rf $KEY_STORE_DIR" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# 连接在应用里，不经 Debian 的 OpenSSH
no_app_ssh() { [[ -z $(app_ssh_pids) ]] || { echo "测试版底下有 ssh 进程：走的是 Debian 的 OpenSSH，不是直连"; return 1; }; }
# 在那台主机上掐断连接：结束 sshd 给每条连接开的 sshd-session（监听的 sshd 留着），托管的 Claude 自成一组，不受影响
cut_sessions() {
  local sessions
  sessions=$(debian_pids sshd-session)
  [[ -n $sessions ]] || { echo "设备的 sshd 上没有连接：对话没走直连的主机"; return 1; }
  echo "掐断直连的 SSH 连接（sshd-session $sessions）"
  # shellcheck disable=SC2086  # 进程号以空格分开，各是一个参数
  end_pids $sessions
}

# ---- 1. Zeta 自带密钥直连（无 Debian） ----
android "touch $NEWER"
vd fake "$HERE/fake/remote.jsonl"
ensure_loopback_sshd
hostkey=$(android "cut -d' ' -f2 $ROOTFS/etc/ssh/ssh_host_ed25519_key.pub" | tr -d '\r')
[[ -n $hostkey ]] || { echo "读不到 sshd 的 Ed25519 主机密钥"; exit 1; }
id=r-phonedirect
vd hub-prefs-set "remoteHosts=[{\"id\":\"$id\",\"name\":\"直连回环\",\"target\":\"$ZETA_LINUX_USER@127.0.0.1:8022\",\"home\":\"/home/$ZETA_LINUX_USER\",\"cwd\":\"/home/$ZETA_LINUX_USER\",\"via\":\"direct\",\"hostKey\":\"$hostkey\"}]" \
  "backend=$id"
vd prefs-set "rootfs=/data/local/zeta/no-debian-for-this-test"
android "rm -f $TEST_PUB"
helper_bin=${HOSTS%/hosts}/bin
android "rm -rf $helper_bin"
vd launch
authorize_test_key
sleep 6 # 冷启动后马上输入会丢字

two_turns_across_drop cut_sessions no_app_ssh
installed=$(android "ls $helper_bin 2>/dev/null" | grep -E '^zeta-helper-[0-9a-f]{16}$' || true)
[[ -n $installed ]] || { echo "直连的主机上没装上 zeta-helper"; exit 1; }
echo "zeta-helper 经直连装进了那台主机：$installed"

# ---- 2. 从 Debian ~/.ssh/config 转直连（含指纹不符与成功迁移） ----
android "rm -rf $SSH_BAK $KEY_STORE_DIR && mkdir -p $SSH_BAK
  [ -f $SSH_DIR/config ] && cp -a $SSH_DIR/config $SSH_BAK/config || true
  [ -f $SSH_DIR/authorized_keys ] && cp -a $SSH_DIR/authorized_keys $SSH_BAK/authorized_keys || true"

# 在 Debian 中生成临时测试私钥和错误主机密钥；authorized_keys 移除 Zeta 自带测试公钥，仅允许临时导入私钥登录
test_pub_line=$(android "cat $TEST_PUB" | tr -d '\r')
vd debian "set -e
  mkdir -p ~/.ssh && chmod 700 ~/.ssh
  rm -f ~/.ssh/zeta_e2e_ed25519 ~/.ssh/zeta_e2e_ed25519.pub ~/.ssh/zeta_e2e_wrong ~/.ssh/zeta_e2e_wrong.pub ~/.ssh/zeta_e2e_kh
  ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/zeta_e2e_ed25519 -C zeta-e2e-imported
  ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/zeta_e2e_wrong -C zeta-e2e-wrong
  wrong=\$(cut -d' ' -f1-2 ~/.ssh/zeta_e2e_wrong.pub)
  printf '[127.0.0.1]:8022 %s\n' \"\$wrong\" > ~/.ssh/zeta_e2e_kh
  chmod 600 ~/.ssh/zeta_e2e_kh
  touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
  grep -vxF '$test_pub_line' ~/.ssh/authorized_keys > ~/.ssh/authorized_keys.new || true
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
vd prefs-set "rootfs=$ROOTFS"
vd launch
wait_text '.' 30 || { echo "冷启动后一直没有控件"; vd shot migrate-launch-missing.png >/dev/null; exit 1; }

# 进入设置首页 → 迁移测试主机页 → 滚到连接方式
android "am start --display $DISPLAY_ID --activity-single-top -n $PKG/com.dzshzx.zeta.ui.MainActivity --es com.dzshzx.zeta.extra.SETTINGS_PAGE Permissions >/dev/null"
wait_text '^权限与状态$' 30 || { echo "没打开权限健康页"; vd shot migrate-permissions-missing.png >/dev/null; exit 1; }
sleep 0.5
vd key 4 >/dev/null
wait_text '^迁移测试$' 15 || { echo "设置页找不到「迁移测试」"; vd shot migrate-settings-missing.png >/dev/null; exit 1; }
vd tap-text '^迁移测试$' >/dev/null
sleep 1.5
for _ in 1 2 3 4 5 6; do
  vd nodes '^连接方式$' | grep -q . && break
  vd swipe 600 2000 600 500 300 >/dev/null
  sleep 1
done
wait_text '^连接方式$' 10 || { echo "主机页找不到「连接方式」"; vd shot migrate-via-missing.png >/dev/null; exit 1; }

# 2a. 指纹不符时必须停下确认，不自动改连法
vd tap-text '^连接方式$' >/dev/null
sleep 1
wait_text '^Zeta 直连$' 5 || { echo "连接方式菜单里找不到「Zeta 直连」"; vd shot migrate-menu-missing.png >/dev/null; exit 1; }
vd tap-text '^Zeta 直连$' >/dev/null
wait_text '主机指纹与记录不符' 25 || { echo "指纹不符时未弹出确认框"; vd shot migrate-mismatch-missing.png >/dev/null; exit 1; }
vd shot migrate-mismatch.png >/dev/null
[[ $(hub_pref remoteHosts | jq -r '.[0].via') == "debian" ]] || { echo "指纹不符时竟提前改成了直连"; exit 1; }
vd tap-text '^取消$' >/dev/null
sleep 1
echo "指纹不符已正确拦截并保持经 Debian 连接"

# 2b. 写入正确的 known_hosts，重新切直连：自动探通、保存导入密钥并切换为 direct
vd debian "printf '[127.0.0.1]:8022 ssh-ed25519 %s\n' '$hostkey' > ~/.ssh/zeta_e2e_kh && chmod 600 ~/.ssh/zeta_e2e_kh"
wait_text '^连接方式$' 10 || { echo "取消对话框后未回到主机页"; vd shot migrate-after-cancel.png >/dev/null; exit 1; }
vd tap-text '^连接方式$' >/dev/null
sleep 1
wait_text '^Zeta 直连$' 5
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
mig_hk=$(jq -r '.[0].hostKey // empty' <<<"$migrated")
mig_target=$(jq -r '.[0].target // empty' <<<"$migrated")
[[ $mig_key == k-* ]] || { echo "迁移后未记录导入密钥编号：$migrated"; exit 1; }
[[ $mig_hk == "$hostkey" ]] || { echo "迁移后 hostKey 不匹配：$migrated"; exit 1; }
[[ $mig_target == "$ZETA_LINUX_USER@127.0.0.1:8022" ]] || { echo "迁移后 target 不对：$migrated"; exit 1; }
android "[ -s $KEY_STORE_DIR/$mig_key.enc ]" || { echo "密钥库密文文件不存在：$KEY_STORE_DIR/$mig_key.enc"; exit 1; }
echo "已从 Debian SSH 配置迁移为直连，并加密保存导入密钥 $mig_key"

# ---- 3. 用导入密钥直连（无 Debian，且删掉 Debian 原私钥） ----
vd debian "rm -f ~/.ssh/zeta_e2e_ed25519 ~/.ssh/zeta_e2e_ed25519.pub"
android "touch $NEWER"
log=''
vd fake "$HERE/fake/remote.jsonl"
vd hub-prefs-set "remoteHosts=$migrated" "backend=$mig_id"
vd prefs-set "rootfs=/data/local/zeta/no-debian-for-this-test"
vd launch
sleep 6

send "imported-1"
wait_result 1 40 || { vd shot imported-timeout.png >/dev/null; exit 1; }
sleep 1.5
vd shot imported-key.png >/dev/null
no_app_ssh
[[ $RESULT == *"第一轮"* ]] || { echo "用导入密钥直连的回答不对：$RESULT"; exit 1; }
echo "无 Debian 且删掉原私钥后，用导入密钥直连认证并完成对话"
