# shellcheck shell=bash
# 重的常驻进程（Gradle 守护进程连同它派生的测试进程、模拟器）各自单独一个 systemd 分组，不记在启动它的
# agent 会话的分组里。会话分组有自己的内存上限，这些进程却是各会话共用的：记在谁头上，谁撞上限时
# 内核就在谁的分组里回收和查杀，别的会话的构建和共用的模拟器也跟着卡住或被杀。
#
# 只在当前进程位于 app-agent.slice 的会话分组（agent-cpu-* / agent-acp-*）中、用户总线在时才包一层，
# 避开低优先级批量切片（app-agent-batch.slice）和已隔离的子分组；本机 CI runner、
# 托管机照旧直接启动。新分组和会话分组同级，挂在 app-agent.slice 下，并镜像父 slice 的 CPUQuota 给 Go 1.25+ 对齐核数。
# 设置和会话分组一致：撞上自己的上限时只杀单个进程（OOMPolicy=continue），交换最多 1G，结束后立即回收。
#
# 用法：source 本文件后 own_scope <名字> <内存上限> [额外 systemd-run 参数…]，再 exec "${OWN_SCOPE[@]}" <命令…>。
# 不包时 OWN_SCOPE 为空，命令原样执行。systemd-run --scope 在本进程里 exec 命令，打开的文件描述符（比如锁）和退出码都原样传下去；
# 关掉它对命令行的 $ 展开，参数（比如 --tests 'Foo$Bar'）原样交给命令。
own_scope() {
  OWN_SCOPE=()
  local bus=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/bus line cg="" rel quota_file max_us period_us quota_pct quota_arg=()
  while IFS= read -r line; do
    if [[ $line == 0::* ]]; then
      cg=$line
      break
    fi
  done <"${ZETA_CGROUP_FILE:-/proc/self/cgroup}"
  [[ $cg =~ /app-agent\.slice/agent-(cpu|acp)-[^/]*\.scope$ ]] || return 0
  [[ -S $bus ]] && command -v systemd-run >/dev/null || return 0
  rel=${cg#*::}
  quota_file=${ZETA_CG_ROOT:-/sys/fs/cgroup}${rel%/*}/cpu.max
  if [[ -r $quota_file ]] && read -r max_us period_us <"$quota_file" &&
    [[ $max_us =~ ^[0-9]+$ && $period_us =~ ^[0-9]+$ && $period_us -gt 0 ]]; then
    quota_pct=$((max_us * 100 / period_us))
    ((quota_pct > 0)) && quota_arg=(-p "CPUQuota=${quota_pct}%")
  fi
  # shellcheck disable=SC2034 # 由 source 本文件的脚本使用
  OWN_SCOPE=(systemd-run --user --scope --quiet --collect --expand-environment=no --slice=app-agent.slice --unit="$1-$$"
    -p OOMPolicy=continue -p MemoryMax="$2" -p MemorySwapMax=1G "${quota_arg[@]}" "${@:3}" --)
}
