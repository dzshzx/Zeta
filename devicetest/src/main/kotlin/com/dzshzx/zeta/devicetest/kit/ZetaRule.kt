package com.dzshzx.zeta.devicetest.kit

import java.io.ByteArrayOutputStream
import java.util.concurrent.TimeUnit
import org.junit.rules.TestRule
import org.junit.rules.Timeout
import org.junit.runner.Description
import org.junit.runners.model.Statement

/**
 * 每个设备测试都挂的规则（`@get:Rule val zeta = ZetaRule()`）。测试之间不杀测试版，靠干净状态隔离（什么算干净见 [Clean]）：
 * - 开跑前：中枢设置 backend 定成
 *   local（[HubPrefs.baseline]，已经是就不动，不改回：模拟器上的测试版只给测试用）；一次运行里的第一个测试（或测试版没在前台时）冷启动测试版，之后的测试接着用；
 *   测试版停在主屏前台的空新对话上。再核对一遍干净，不干净就失败并说出上个测试留下了什么。最后放记号（[MARK]，[FakeLog] 只认比它新的托管日志）。 挂了 [ColdStart]
 *   的测试，规则只结束测试版，由测试自己改好设置再 [Zeta.coldStart]。
 * - 失败时把现场存进产物目录：主屏截图、界面树、窗口列表、Zeta 自己读到的控件（含悬浮层）、测试版的运行日志与 logcat；然后结束测试版， 下一个测试冷启动。
 * - 结束后（[Clean.reset]）：撤下假 Claude 并等它退出、改回这次改过的设置（[ZetaPrefs]、[HubPrefs]，会结束测试版）、移走主屏以外的任务、
 *   开一个新对话、等悬浮窗口收起；再核对干净，收不干净就让这个测试失败并说出剩下了什么，结束测试版。
 * - 一个测试最多跑 [timeoutSec] 秒。
 */
class ZetaRule(private val timeoutSec: Long = 120) : TestRule {
    override fun apply(base: Statement, description: Description): Statement {
        // 限时在里层：超时也在测试线程上留现场、收尾
        val timed = Timeout(timeoutSec, TimeUnit.SECONDS).apply(base, description)
        return object : Statement() {
            override fun evaluate() {
                var failure: Throwable? = null
                try {
                    prepare(description)
                    timed.evaluate()
                } catch (e: Throwable) {
                    failure = e
                    runCatching { saveEvidence(description) }.onFailure { e.addSuppressed(it) }
                }
                try {
                    finish(failed = failure != null, description)
                } catch (e: Throwable) {
                    failure?.addSuppressed(e) ?: run { failure = e }
                }
                failure?.let { throw it }
            }
        }
    }

    private fun prepare(description: Description) {
        val cold =
            description.getAnnotation(ColdStart::class.java)
                ?: description.testClass?.getAnnotation(ColdStart::class.java)
        if (!started) Clean.reset(ui = false) // 上一次运行半路没了留下的
        if (!started) Device.sh("$ANIMATIONS; $NO_HEADS_UP")
        HubPrefs.baseline("backend" to "local")
        when {
            cold != null -> Zeta.forceStop()
            // 测试版没在前台也冷启动：上个测试停下它以后，系统可能只把进程拉了起来（无障碍服务重新绑定），没有界面
            !started || !Zeta.resumed() -> {
                Zeta.coldStart()
                if (!Clean.onEmptyChat()) Zeta.newChat()
            }
        }
        started = true
        val left = Clean.leftovers(chat = cold == null)
        if (left.isNotEmpty()) {
            throw AssertionError("开跑前状态不干净（上个测试没收干净）：\n" + left.joinToString("\n"))
        }
        Device.sh("touch $MARK")
    }

    private fun finish(failed: Boolean, description: Description) {
        if (failed) {
            Clean.reset(ui = false)
            Zeta.forceStop()
            return
        }
        // 收尾本身失败（比如开不了新对话）也和收不干净一样：留现场、结束测试版，下一个测试冷启动，不把半截状态留给它
        val left =
            try {
                Clean.leftovers(chat = Clean.reset())
            } catch (e: Throwable) {
                listOf("收尾时出错：${e.message}")
            }
        if (left.isEmpty()) return
        runCatching { saveEvidence(description) }
        Zeta.forceStop()
        throw AssertionError("测试结束后收不干净，结束了测试版（下一个测试冷启动）：\n" + left.joinToString("\n"))
    }

    private fun saveEvidence(description: Description) {
        val dir = Device.arg("artifacts") ?: "/data/local/tmp/zeta-devicetest/manual"
        val name = "$dir/${description.testClass.simpleName}.${description.methodName}"
        Device.sh("mkdir -p $dir")
        runCatching { Device.screenshot("$name-screen.png") }
        runCatching {
            val tree =
                ByteArrayOutputStream().also { Device.ui.dumpWindowHierarchy(it) }.toByteArray()
            Device.writeFile("$name-ui.xml", tree)
        }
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
        /**
         * 一次运行开头把模拟器的动画时长定成常用的样子：窗口、切换动画关掉（同 Espresso 的建议），其余动画 1 倍。动画时长是模拟器上的全局设置， 别处改过（量到过
         * animator_duration_scale=10）时菜单、键盘的动画慢十倍，UiAutomator 每次点按都要等动画走完，冷启动后头一下点按卡 3 秒，
         * 动画途中点的还会丢。
         */
        private const val ANIMATIONS =
            "settings put global window_animation_scale 0; settings put global transition_animation_scale 0; settings put global animator_duration_scale 1"

        /**
         * 一次运行开头关掉系统的横幅通知：模拟器上别的应用随时会来消息，横幅收起的那半秒多里通知栏的窗口盖满整个屏幕，
         * 这时点哪里都点在通知栏上，到不了测试版（量到过发送键这样点丢）。测试版的结果卡片是自己的悬浮窗口，不受影响。
         */
        private const val NO_HEADS_UP = "settings put global heads_up_notifications_enabled 0"

        /** 这个测试开始的记号（设备上的文件）。 */
        const val MARK = "/data/local/tmp/zeta-devicetest.mark"

        /** 这个测试进程里已经有测试开跑过（第一个测试前冷启动一次）。 */
        @Volatile private var started = false
    }
}
