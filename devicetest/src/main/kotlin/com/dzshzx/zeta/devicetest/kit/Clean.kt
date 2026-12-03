package com.dzshzx.zeta.devicetest.kit

import androidx.test.uiautomator.By

/**
 * 这个测试自己冷启动测试版（通常先 [shortenTimers] 或 [ZetaPrefs.set]，再 [Zeta.coldStart]）。挂在类或方法上：[ZetaRule] 在它之前不打开
 * 测试版，只把它结束掉，免得白启动一次。没挂的测试，开跑时测试版已经开着、停在一个空的新对话上（见 [Clean]）。
 */
@Target(AnnotationTarget.CLASS, AnnotationTarget.FUNCTION)
@Retention(AnnotationRetention.RUNTIME)
annotation class ColdStart

/**
 * 测试之间不杀进程，靠「干净状态」隔离：一次运行里只在第一个测试前冷启动测试版，之后的测试接着用。干净是指：
 * - 没有在跑的假 Claude（上个测试的对话都结束了，它们的托管日志不会再变）；
 * - 设置都改回了（[ZetaPrefs]、[HubPrefs] 没有记着原值）；
 * - Zeta 的悬浮窗口（胶囊、结果卡片、边缘流光、手势指示）都收起了；
 * - 主屏以外的屏上没有别的应用的任务（上个测试经手机工具在后台屏幕上开的应用）；
 * - 测试版在主屏前台，停在空的新对话上（有开场白、输入框是空的）。
 *
 * [ZetaRule] 每个测试结束后把状态收回干净（[reset]），再核对一遍（[leftovers]）；收不干净就让这个测试失败并说出剩下的是什么，然后结束测试版，
 * 下一个测试冷启动。每个测试开跑前再核对一遍。
 */
object Clean {
    /** Zeta 自己的悬浮窗口在窗口列表里的标题。 */
    val OVERLAYS = listOf("ZetaCapsule", "ZetaResultCard", "ZetaEdgeGlow", "ZetaGestureIndicator")

    private const val FAKE = "fake-claude/fake-claude.sh"

    fun fakeClaudeRunning(): Boolean = Device.run("pgrep -f $FAKE >/dev/null").ok

    /** 还挂着的 Zeta 悬浮窗口。 */
    fun overlays(): List<String> {
        val windows =
            Device.sh("dumpsys window windows | grep -oE 'Window\\{[^}]* Zeta[A-Za-z]*\\}' || true")
        return OVERLAYS.filter { windows.contains(" $it}") }
    }

    /** 主屏以外的屏上的任务：「屏号 任务号 包名/类名」。 */
    fun foreignTasks(): List<String> =
        Device.sh(
                """
                am stack list | awk '
                  /^RootTask id=/ { d = ""; for (i = 1; i <= NF; i++) if (${'$'}i ~ /^displayId=/) { d = ${'$'}i; sub(/displayId=/, "", d) } }
                  /^ +taskId=/ && d != "" && d != "0" { t = $1; sub(/taskId=/, "", t); sub(/:${'$'}/, "", t); print d, t, $2 }'
                """
                    .trimIndent(),
            )
            .lines()
            .filter { it.isNotBlank() }

    /** 测试版停在空的新对话上：主屏前台是它，有开场白，输入框是空的。 */
    fun onEmptyChat(): Boolean =
        Zeta.resumed() &&
            Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text(Zeta.GREETING)) &&
            Device.ui
                .findObject(By.displayId(0).pkg(Zeta.PKG).clazz("android.widget.EditText"))
                ?.text
                .isNullOrEmpty()

    /** 剩下的、不干净的东西，一样一行；干净时为空。[chat] 为 false 时不看测试版的界面（它没在跑时）。 */
    fun leftovers(chat: Boolean = true): List<String> = buildList {
        if (fakeClaudeRunning()) add("还有在跑的假 Claude（上个对话没结束）")
        val prefs =
            Device.sh(
                "ls /data/local/tmp/${Zeta.PKG}-prefs-orig.json /data/local/tmp/${Zeta.PKG}-hub-prefs-* 2>/dev/null || true",
            )
        if (prefs.isNotBlank()) add("改过的设置没改回：${prefs.trim().lines().joinToString()}")
        overlays().takeIf { it.isNotEmpty() }?.let { add("悬浮窗口还挂着：${it.joinToString()}") }
        foreignTasks()
            .takeIf { it.isNotEmpty() }
            ?.let { add("主屏以外还有任务（屏号 任务号 Activity）：${it.joinToString("；")}") }
        if (chat && !onEmptyChat()) add("测试版没停在主屏前台的空新对话上")
    }

    /**
     * 把状态收回干净：撤下假 Claude 并等它退出，改回设置，移走主屏以外的任务，测试版在跑时把它拉回前台、开一个新对话，等悬浮窗口收起。
     * 改回设置会结束测试版（改设置都是先停再写），这时下一个测试冷启动。[ui] 为 false 时不碰测试版的界面（测试失败后、运行开头）。
     */
    fun reset(ui: Boolean = true) {
        FakeClaude.off()
        within("假 Claude 退出", 5_000) { !fakeClaudeRunning() }
        ZetaPrefs.restore()
        HubPrefs.restore()
        val tasks = foreignTasks()
        for (task in tasks) {
            trace("移走", android.os.SystemClock.uptimeMillis(), "主屏以外的任务 $task")
            Device.run("am stack remove ${task.split(' ')[1]}")
        }
        // 移走是异步的：任务里的 Activity 要等退场做完才从列表里消失
        if (tasks.isNotEmpty()) within("主屏以外的任务移走", 5_000) { foreignTasks().isEmpty() }
        if (!ui || Zeta.pid() == null) return
        Zeta.launch()
        Zeta.newChat()
        within("悬浮窗口收起", 5_000) { overlays().isEmpty() }
    }
}
