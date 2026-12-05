package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.HubExits
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaAccessibility
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test

/**
 * 中枢起不来时应用照样起来：经 root 去掉测试版 zeta-hub 可执行文件的执行权限，结束应用进程（kill -9，不 force-stop）再打开应用， 核对中枢启动失败记进退出记录
 * （连续启动失败往上加）、子进程没起来、测试版的无障碍服务照样连上。结束时执行权限和退出记录都放回原样，再冷启动核对中枢照常起来。
 *
 * 中枢晚起来以后空白新对话自己开成、模型菜单里有中枢下发的 Sonnet 由 BlankChatHubLateScreenTest、BlankChatModelMenuTest 管。
 * 不发消息，不建会话。
 */
class BlankChatHubLateTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun appComesUpWhileTheHubCannotStart() {
        // 上次超时中断可能留下 chmod 600，先恢复可执行权限并冷启动拉起中枢
        val restored =
            Device.sh(
                    """
                    for f in ${'$'}(dirname ${Zeta.APK})/lib/*/libzeta_hub*.so; do
                      if [ -f "${'$'}f" ] && [ ! -x "${'$'}f" ]; then chmod 755 "${'$'}f"; echo restored; fi
                    done
                    """
                        .trimIndent(),
                )
                .trim()
        if (restored.isNotEmpty()) Zeta.coldStart()
        ZetaAccessibility.enable()
        val hub = waitFor("测试版的 zeta-hub 子进程", 60_000) { Zeta.hubPid() }
        val bin = Device.sh("readlink /proc/$hub/exe").trim()
        val mode = Device.sh("stat -c %a $bin").trim()
        val saved = HubExits.save()
        try {
            Device.sh("chmod 600 $bin")
            val app = waitFor("测试版的进程", 10_000) { Zeta.pid() }
            Device.sh("kill -9 $app")
            waitUntil("应用进程 $app 结束", 15_000, 100) { !Zeta.alive(app) }
            // 无障碍服务绑着，系统可能已经把应用拉起来了；launch 对已在跑的进程只是把界面拉到前台
            Zeta.launch()
            waitUntil(
                "中枢启动失败记进退出记录（开跑前 failures=${saved.failures}）",
                20_000,
                seen = { "退出记录 ${HubExits.describe()}" },
            ) {
                HubExits.failures() > saved.failures
            }
            waitUntil("应用重新打开后测试版的无障碍服务连上", 30_000, 300) { ZetaAccessibility.connected() }
            assertNull("去掉执行权限后中枢还是起来了", Zeta.hubPid())
        } finally {
            Device.sh("chmod $mode $bin")
            HubExits.restoreAndRelaunch(saved)
        }
    }
}
