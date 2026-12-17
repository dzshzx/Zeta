package com.dzshzx.zeta.core

import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.phone.tools.RootShell
import com.dzshzx.zeta.phone.tools.Shell
import kotlin.concurrent.thread

/**
 * 旧版把 Debian 跑在手机上时，在 root 管理器的开机目录里写过两个脚本：挂磁盘镜像、起 sshd。应用里已经没有入口能关掉它们， 不删的话 sshd
 * 每次开机都会起来。升级后删一次；已经在跑的等下次重启就没了。`/data/local/zeta` 里的镜像和工作区是用户的文件，不动。
 */
internal object PhoneLinuxLeftovers {
    /** 旧版记 Debian 装在哪的设置：有它就是从那些版本升上来的，删完一起去掉。 */
    const val LEGACY_KEY = "rootfs"

    const val REMOVE_BOOT_SCRIPTS =
        "rm -f /data/adb/service.d/89-zeta-image.sh /data/adb/service.d/90-zeta-sshd.sh"

    /** 测试版不做：这两个脚本是正式版和测试版共用的，正式版可能还没升级。 */
    fun clearAsync(settings: Settings) {
        if (BuildConfig.TEST_BUILD || LEGACY_KEY !in settings.stored) return
        thread(name = "zeta-leftovers", isDaemon = true) { clear(settings, RootShell) }
    }

    /** 没有 root 或删失败时留着 [LEGACY_KEY]，下次启动再试。 */
    internal fun clear(settings: Settings, sh: Shell) {
        val done = runCatching { sh.run(REMOVE_BOOT_SCRIPTS, 30_000).exitCode == 0 }
        if (done.getOrDefault(false)) {
            settings.forget(LEGACY_KEY)
            DiagLog.info(DiagTopic.App, "已删掉旧版手机 Linux 的开机脚本")
        }
    }
}
