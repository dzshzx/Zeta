package com.dzshzx.zeta.devicetest.kit

import java.io.ByteArrayOutputStream
import java.util.concurrent.TimeUnit
import org.junit.rules.TestRule
import org.junit.rules.Timeout
import org.junit.runner.Description
import org.junit.runners.model.Statement

/**
 * 每个设备测试都挂的规则（`@get:Rule val zeta = ZetaRule()`）：
 * - 开头在设备上放一个记号（[MARK]，[FakeLog] 只认比它新的托管日志），把测试版的主机切回手机本机（中枢设置 backend=local，已经是就不动）；
 * - 失败时把现场存进产物目录：主屏截图、界面树、窗口列表、Zeta 自己读到的控件（含悬浮层）、测试版的运行日志与 logcat；
 * - 结束时（成功失败都一样）撤下假 Claude、改回这次改过的设置（[ZetaPrefs]、[HubPrefs]）、force-stop 测试版，不给下一个测试留状态；
 * - 一个测试最多跑 [timeoutSec] 秒。
 *
 * 测试里冷启动测试版用 [Zeta.coldStart]：要改设置或调短计时器（[shortenTimers]）的先改再冷启动。
 */
class ZetaRule(private val timeoutSec: Long = 120) : TestRule {
    override fun apply(base: Statement, description: Description): Statement {
        // 限时在里层：超时也在测试线程上留现场、收尾
        val timed = Timeout(timeoutSec, TimeUnit.SECONDS).apply(base, description)
        return object : Statement() {
            override fun evaluate() {
                Device.sh("touch $MARK")
                if (HubPrefs.get("backend") != "local") HubPrefs.set("backend" to "local")
                try {
                    timed.evaluate()
                } catch (failure: Throwable) {
                    runCatching { saveEvidence(description) }
                        .onFailure { failure.addSuppressed(it) }
                    throw failure
                } finally {
                    cleanUp()
                }
            }
        }
    }

    private fun cleanUp() {
        FakeClaude.off()
        ZetaPrefs.restore()
        HubPrefs.restore()
        Zeta.forceStop()
    }

    private fun saveEvidence(description: Description) {
        val dir = Device.arg("artifacts") ?: "/data/local/tmp/zeta-devicetest/manual"
        val name = "$dir/${description.testClass.simpleName}.${description.methodName}"
        Device.sh("mkdir -p $dir")
        Device.screenshot("$name-screen.png")
        val tree = ByteArrayOutputStream().also { Device.ui.dumpWindowHierarchy(it) }.toByteArray()
        Device.writeFile("$name-ui.xml", tree)
        val nodes = runCatching { Nodes.on().joinToString("\n") }.getOrElse { "读不到：$it" }
        Device.writeFile("$name-nodes.txt", nodes.toByteArray())
        Device.run(
            """
            dumpsys window windows > $name-windows.txt
            tail -n 200 ${Zeta.DATA}/files/diag/events.jsonl > $name-events.jsonl
            for p in ${'$'}(pidof ${Zeta.PKG}); do logcat -d -t 600 --pid=${'$'}p; done > $name-logcat.txt
            """
                .trimIndent(),
        )
    }

    companion object {
        /** 这个测试开始的记号（设备上的文件）。 */
        const val MARK = "/data/local/tmp/zeta-devicetest.mark"
    }
}
