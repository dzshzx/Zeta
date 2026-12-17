# shellcheck shell=bash disable=SC2034 # 这里的变量给 source 它的脚本用
# 工作站上的临时 sshd 夹具和 SSH 别名解析，由 tools/devicetest、tools/phone-probes/lib.sh source。

# 本机的 sshd，没有时报错。
zeta_sshd_bin() {
  local bin
  bin=$(command -v sshd 2>/dev/null || echo /usr/sbin/sshd)
  [[ -x $bin ]] || { echo "远程测试夹具缺少 sshd（检查 /usr/sbin/sshd）" >&2; return 1; }
  printf '%s' "$bin"
}

zeta_pick_port() {
  local p
  for _ in $(seq 1 50); do
    p=$((28000 + RANDOM % 20000))
    [[ -z $(ss -Hltn "sport = :$p" 2>/dev/null) ]] && { printf '%d' "$p"; return 0; }
  done
  echo "找不到空闲本地端口" >&2
  return 1
}

# zeta_sshd_fixture <sshd> <目录> <端口> <SetEnv 的内容>：在 <目录> 里生成主机密钥（host_key）和 sshd_config，
# 远端家目录是 <目录>/home；打印主机公钥。
zeta_sshd_fixture() {
  local sshd=$1 dir=$2 port=$3 env=$4
  mkdir -p "$dir/home/.ssh"
  chmod 700 "$dir/home/.ssh"
  ssh-keygen -q -t ed25519 -N "" -f "$dir/host_key"
  cat >"$dir/sshd_config" <<EOF
ListenAddress 127.0.0.1:$port
HostKey $dir/host_key
PidFile $dir/sshd.pid
AuthorizedKeysFile $dir/home/.ssh/authorized_keys
StrictModes no
UsePAM no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
AllowAgentForwarding no
AllowTcpForwarding yes
SetEnv $env
Subsystem sftp internal-sftp
EOF
  # 连接都来自 127.0.0.1：一次认证失败就会让 OpenSSH 9.8 起的 sshd 拒绝后面的连接好几秒，老版本没有这一项
  if "$sshd" -t -f "$dir/sshd_config" -o PerSourcePenalties=no 2>/dev/null; then
    echo "PerSourcePenalties no" >>"$dir/sshd_config"
  fi
  awk '{print $2}' "$dir/host_key.pub"
}

# zeta_resolve_ssh <别名>：按 ~/.ssh/config 解析成直连要的几项，放进 SSH_HOST、SSH_TARGET（用户@主机:端口）、SSH_HOME、SSH_HOST_KEY。
zeta_resolve_ssh() {
  local alias=$1 user port jump
  read -r user SSH_HOST port jump < <(ssh -G -- "$alias" |
    awk '$1 == "user" { u = $2 } $1 == "hostname" { h = $2 } $1 == "port" { p = $2 } $1 == "proxyjump" { j = $2 }
      END { print u, h, p, (j == "" ? "none" : j) }')
  [[ $jump == none ]] || { echo "$alias 经跳板（$jump）：直连连不到同一处" >&2; return 1; }
  [[ $SSH_HOST == *:* ]] && SSH_TARGET="$user@[$SSH_HOST]:$port" || SSH_TARGET="$user@$SSH_HOST:$port"
  SSH_HOME=$(ssh -o BatchMode=yes -- "$alias" 'printf %s "$HOME"')
  [[ -n $SSH_HOME ]] || { echo "连 $alias 取不到家目录" >&2; return 1; }
  SSH_HOST_KEY=$(ssh-keyscan -p "$port" -t ed25519 -- "$SSH_HOST" 2>/dev/null | awk '$2 == "ssh-ed25519" { print $3 }') || true # 连不上时 pipefail 会让 set -e 的脚本不出声就退出
  [[ $SSH_HOST_KEY =~ ^AAAAC3NzaC1lZDI1NTE5[A-Za-z0-9+/=]+$ ]] || { echo "取不到 $SSH_TARGET 的 Ed25519 主机公钥" >&2; return 1; }
}
