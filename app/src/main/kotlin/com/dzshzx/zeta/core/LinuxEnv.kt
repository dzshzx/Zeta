package com.dzshzx.zeta.core

/** Debian 环境里，Claude Code 所属的那个 Linux 用户。 */
data class LinuxEnvConfig(
    val rootfs: String,
    val user: String,
    val uid: Int,
    val gid: Int,
    val home: String,
    val defaultCwd: String,
)

/**
 * 手机本机 Debian 环境的路径、镜像挂载与进入脚本；底层 root 进程启动、读取、超时与查杀全部委托给 [RootExec]。 进入 Debian 环境的方式照 Eta：`su -c` →
 * 管理器自带的 BusyBox → 从属挂载命名空间（`--propagation slave`，命名空间内挂载不外泄回宿主且宿主卸载可单向同步进来）→ chroot。与 Eta 不同的两点：先
 * `nsenter -t 1 -m` 回到全局挂载命名空间（`su` 默认留在本应用的挂载命名空间里，那里有 Android
 * 的应用数据隔离，看不到别的应用的数据目录，共享文件夹指到那里就绑不上）， 进去以后用 setpriv 降到普通用户，Claude Code 的登录状态和配置都在那个用户的家目录里。
 */
object LinuxEnv {
    /** Zeta 自己装的 Debian 放在这里。特意不放进应用数据目录：那里的东西会随卸载、清除数据一起消失， 而这个环境里有 Claude Code 的全部会话和登录状态。 */
    const val OWN_BASE = "/data/local/zeta/debian"
    const val OWN_ROOTFS = "$OWN_BASE/rootfs"

    /**
     * Linux 里的 /workspace 绑的是这个目录：用户自己的文件，正式版和测试版共用。放在 rootfs 外面，换环境、重装环境都不动它。
     * 进入环境时还没有就建出来，交给进来的用户（装环境时进来的是 root，建用户那一步再把空的它交给新用户）。
     */
    const val WORKSPACE = "/data/local/zeta/workspace"

    /** Zeta 自带的环境存在磁盘镜像里时的镜像文件（见 assets 的 zeta_image_android.sh）。 */
    const val OWN_IMAGE = "$OWN_BASE/rootfs.img"

    /** Zeta 写到磁盘上的那份镜像脚本：进环境前、开机时经它挂上镜像。 */
    const val IMAGE_SCRIPT = "/data/local/zeta/image.sh"

    /** 以 root 身份进入 [rootfs]（装环境时用，这时还没有普通用户）。 */
    fun rootConfig(rootfs: String) = LinuxEnvConfig(rootfs, "root", 0, 0, "/root", "/")

    /**
     * 环境在磁盘镜像里、还没挂上（刚开机、做完维护）时先挂上，各条以 root 碰环境的脚本开头都带着它。挂不上的原因写到标准错误，接下来的命令照常报环境不在。 已经挂着时只多读一次
     * /proc/1/mounts。
     */
    const val MOUNT_IMAGE =
        "[ -f $OWN_IMAGE ] && ! \"\$BB\" grep -q ' $OWN_ROOTFS ' /proc/1/mounts && " +
            "\"\$BB\" sh $IMAGE_SCRIPT \"\$BB\" mount >&2; "

    /** 碰环境的脚本的开头：找到 BusyBox，环境在磁盘镜像里还没挂上时先挂上（[MOUNT_IMAGE]）。 */
    internal const val FIND_BUSYBOX_MOUNTED = RootExec.FIND_BUSYBOX + MOUNT_IMAGE

    // 参数：$1 BusyBox，$2 rootfs，$3 要执行的命令，$4 家目录，$5 用户名，$6 uid，$7 gid，$8 时区，
    // $9 共享文件夹（每行“名字<Tab>Android 侧目录”，见 SharedFolders.mountSpec）。
    // 环境变量 ZETA_NAME 告诉 Debian 里的脚本 Zeta 自己的目录叫什么（正式版 zeta，测试版 zeta-dev，见 AppVariant）。
    private val MOUNT_AND_CHROOT =
        """
        BB=${'$'}1; R=${'$'}2
        [ -x "${'$'}R/bin/sh" ] || { echo "zeta: rootfs not found: ${'$'}R" >&2; exit 125; }
        "${'$'}BB" mount -o bind "${'$'}R" "${'$'}R" && "${'$'}BB" mount -o remount,bind,suid "${'$'}R" "${'$'}R"
        "${'$'}BB" mount -t proc proc "${'$'}R/proc" || exit 125
        "${'$'}BB" mount -o rbind /dev "${'$'}R/dev" || exit 125
        "${'$'}BB" mount -o rbind /sys "${'$'}R/sys" 2>/dev/null
        [ -d /storage/emulated/0 ] && "${'$'}BB" mount -o bind /storage/emulated/0 "${'$'}R/storage/emulated/0" 2>/dev/null
        "${'$'}BB" mkdir -p "${'$'}R/data/local/tmp" "${'$'}R/workspace"
        [ -d $WORKSPACE ] || { "${'$'}BB" mkdir -p $WORKSPACE && "${'$'}BB" chown "${'$'}6:${'$'}7" $WORKSPACE; }
        "${'$'}BB" mount -o bind /data/local/tmp "${'$'}R/data/local/tmp"
        "${'$'}BB" mount -o bind $WORKSPACE "${'$'}R/workspace"
        # 共享文件夹：跟上面一样只绑在这个命名空间里，命令结束就没了；源目录不在的跳过，不影响进入环境
        [ -n "${'$'}9" ] && printf '%s\n' "${'$'}9" | while IFS="${'$'}(printf '\t')" read -r n s; do
          [ -n "${'$'}n" ] && [ -d "${'$'}s" ] && "${'$'}BB" mkdir -p "${'$'}R${SharedFolders.LINUX_ROOT}/${'$'}n" &&
            "${'$'}BB" mount -o bind "${'$'}s" "${'$'}R${SharedFolders.LINUX_ROOT}/${'$'}n"
        done 2>/dev/null
        exec "${'$'}BB" chroot "${'$'}R" /usr/bin/env -i HOME="${'$'}4" USER="${'$'}5" LOGNAME="${'$'}5" SHELL=/bin/bash \
          LANG=C.UTF-8 TERM=dumb TZ="${'$'}8" ${AppVariant.LINUX_NAME_ENV}=${RootExec.quote(AppVariant.current.linuxName)} /usr/bin/setpriv --reuid="${'$'}6" --regid="${'$'}7" --init-groups /bin/bash -lc "${'$'}3"
    """
            .trimIndent()

    fun quote(s: String): String = RootExec.quote(s)

    /** 给 `su -c` 的整段脚本：在 Debian 里以 [config] 的用户身份、登录 shell 的环境执行 [command]。 */
    fun enterScript(config: LinuxEnvConfig, command: String): String =
        FIND_BUSYBOX_MOUNTED +
            "exec \"\$BB\" nsenter -t 1 -m -- \"\$BB\" unshare -m --propagation slave \"\$BB\" sh -c " +
            RootExec.quote(MOUNT_AND_CHROOT) +
            " zeta \"\$BB\" " +
            RootExec.quote(config.rootfs) +
            " " +
            RootExec.quote(command) +
            " " +
            RootExec.quote(config.home) +
            " " +
            RootExec.quote(config.user) +
            " " +
            config.uid +
            " " +
            config.gid +
            " " +
            // 手机的时区：Debian 那边的系统时区多半是 UTC，不传的话 Claude Code 看到的日期时间会差几个小时
            RootExec.quote(java.util.TimeZone.getDefault().id) +
            " " +
            RootExec.quote(SharedFolders.mountSpec())

    fun start(config: LinuxEnvConfig, command: String): Process =
        RootExec.start(enterScript(config, command), mergeStderr = false)

    /**
     * 给 `su -c` 的整段脚本：专供需要操作 Debian 镜像或 rootfs 的 Android 侧脚本使用。 先找到管理器的 BusyBox
     * 并确保磁盘镜像已挂载（[FIND_BUSYBOX_MOUNTED]），再在全局挂载命名空间执行 [script]（$1 是 BusyBox，后面是 [arguments]）。不碰
     * Debian 的纯 Android root 操作请走 [RootExec.busyboxScript]。
     */
    fun androidScript(script: String, vararg arguments: String): String =
        FIND_BUSYBOX_MOUNTED + RootExec.busyboxInvocation(script, "zeta-setup", *arguments)

    fun run(
        config: LinuxEnvConfig,
        command: String,
        stdin: String? = null,
        timeoutMs: Long = 30_000,
    ): CommandResult = EnvShell(config).run(command, stdin, timeoutMs)

    internal fun existsScript(rootfs: String): String =
        FIND_BUSYBOX_MOUNTED +
            "exec \"\$BB\" nsenter -t 1 -m -- \"\$BB\" test -x " +
            RootExec.quote("$rootfs/bin/bash")

    /** [rootfs] 那里是不是真有一个系统。 */
    fun exists(rootfs: String): Boolean = runCatching {
        RootExec.run(existsScript(rootfs)).exitCode == 0
    }
        .getOrDefault(false)

    internal fun detectScript(rootfs: String): String =
        FIND_BUSYBOX_MOUNTED +
            "exec \"\$BB\" nsenter -t 1 -m -- \"\$BB\" sh -c " +
            RootExec.quote(
                "R=\$1; [ -r \"\$R/etc/passwd\" ] || exit 3; " +
                    "while IFS=: read -r n p u g c h s; do [ \"\$u\" -ge 1000 ] 2>/dev/null && [ \"\$u\" -lt 60000 ] && " +
                    "{ { [ -d \"\$R\$h/.claude\" ] || [ -d \"\$R\$h/.gemini\" ] || [ -d \"\$R\$h/.codex\" ] || [ -e \"\$R\$h/.local/bin/claude\" ] || [ -e \"\$R\$h/.local/bin/agy\" ] || [ -e \"\$R\$h/.local/bin/codex\" ] || [ -e \"\$R\$h/.npm-global/bin/codex\" ]; } " +
                    "&& echo \"C:\$n:\$u:\$g:\$h\" || echo \"U:\$n:\$u:\$g:\$h\"; }; done < \"\$R/etc/passwd\"; exit 0",
            ) +
            " zeta " +
            RootExec.quote(rootfs)

    /**
     * 从 rootfs 的 passwd 里找出装了 Claude Code、Antigravity CLI 或 Codex CLI 的普通用户（家目录下有 .claude / .gemini
     * / .codex 或对应可执行文件）， 找不到就取第一个普通用户。返回 null 表示 rootfs 不存在或里面没有普通用户。
     */
    fun detect(rootfs: String): LinuxEnvConfig? {
        val result = runCatching { RootExec.run(detectScript(rootfs)) }.getOrNull() ?: return null
        if (result.exitCode != 0) return null
        val lines = result.stdout.lines().filter { it.length > 2 }
        val line = lines.firstOrNull { it.startsWith("C:") } ?: lines.firstOrNull() ?: return null
        val f = line.split(":")
        if (f.size < 5) return null
        val uid = f[2].toIntOrNull() ?: return null
        val gid = f[3].toIntOrNull() ?: return null
        // 默认工作目录是用户的家目录
        return LinuxEnvConfig(rootfs, f[1], uid, gid, f[4], f[4])
    }
}
