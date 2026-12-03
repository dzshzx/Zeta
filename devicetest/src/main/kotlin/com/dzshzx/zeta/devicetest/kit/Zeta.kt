package com.dzshzx.zeta.devicetest.kit

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.UiObject2

/**
 * 被测的测试版（com.dzshzx.zeta.dev）：启动、冷启动、压后台，在聊天页发消息，读它的进程、窗口和控件。
 *
 * 测试版开在模拟器的主屏（屏号 0）上：模拟器的主屏没人用，UiAutomator、输入法都只认主屏；Zeta 的「主屏」（悬浮层、手机工具）也就是它。 不对正式版做任何事。
 */
object Zeta {
    const val PKG = "com.dzshzx.zeta.dev"
    const val ACTIVITY = "com.dzshzx.zeta.ui.MainActivity"
    const val DATA = "/data/user/0/$PKG"

    /** 空的新对话上的开场白。 */
    const val GREETING = "有什么可以帮你？"

    /** 设备 Debian 的根目录、Zeta 用的 Linux 用户（tools/devicetest 按本机配置传进来）和他的家目录。 */
    const val ROOTFS = "/data/local/zeta/debian/rootfs"
    val linuxUser: String by lazy { Device.arg("linuxUser") ?: "zeta" }
    val home: String
        get() = "$ROOTFS/home/$linuxUser"

    /** 测试版的托管目录：每个对话一个子目录，out.jsonl 是 Claude（或假 Claude）的输出。 */
    val hosts: String
        get() = "$home/.cache/zeta-dev/hosts"

    fun forceStop() {
        Device.sh("am force-stop $PKG")
    }

    /** 在主屏上启动测试版（已经在跑就拉到前台），等 Activity 起来才返回。 */
    fun launch() {
        Device.sh("am start -W --user 0 --display 0 -n $PKG/$ACTIVITY >/dev/null")
    }

    /** 冷启动：结束测试版再在主屏上打开，等聊天页的输入框出来，返回它。 */
    fun coldStart(): UiObject2 {
        forceStop()
        Device.sh("input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard")
        launch()
        return composer()
    }

    /**
     * 在聊天页上开一个空的新对话（顶栏「更多」› 「新对话」），等开场白出来。不在聊天页时（开着设置、菜单等）先按返回键退回聊天页， 最多按 3 次。
     *
     * 点「更多」前等测试版的窗口拿到输入焦点：从别的应用底下拉回前台时，控件已经读得到，窗口还在切换，这时点下去会丢（菜单不出来）。 点了菜单还没出来就再点，最多 3 次。
     */
    fun newChat() {
        val more = { Device.ui.findObject(By.displayId(0).pkg(PKG).desc("更多")) }
        val newChat = { Device.ui.findObject(By.displayId(0).pkg(PKG).text("新对话")) }
        for (i in 1..3) {
            if (more() != null) break
            Device.back()
            within("按返回键后回到聊天页", 2_000) { more() != null }
        }
        waitUntil("测试版的窗口拿到输入焦点", 5_000) { focusedWindow() == "$PKG/$ACTIVITY" }
        val opened =
            (1..3).any {
                waitFor("聊天页顶栏的「更多」", 5_000) { more() }.tap("更多")
                within("菜单里的「新对话」", 2_000) { newChat() != null }
            }
        if (!opened) throw AssertionError("点了 3 次「更多」，菜单里的「新对话」没出来")
        waitFor("菜单里的「新对话」", 2_000) { newChat() }.tap("新对话")
        waitUntil("新对话的开场白", 10_000) {
            Device.ui.hasObject(By.displayId(0).pkg(PKG).text(GREETING))
        }
        // 新对话共用一份草稿：上个测试没发出去的字会留在这里，清掉
        if (!composer().text.isNullOrEmpty()) composer().text = ""
        waitUntil("空的新对话（开场白、输入框是空的）", 5_000) { Clean.onEmptyChat() }
    }

    // 每次新建：BySelector 的 text()、desc() 这些是改它自己再返回自己，共用一个会把条件越叠越多
    private fun inputBox(): BySelector = By.displayId(0).pkg(PKG).clazz("android.widget.EditText")

    /** 等聊天页的输入框出来。 */
    fun composer(timeoutMs: Long = 20_000): UiObject2 =
        waitFor("测试版的输入框", timeoutMs) { Device.ui.findObject(inputBox()) }

    private fun sendKey(): UiObject2? = Device.ui.findObject(By.pkg(PKG).desc("发送"))

    /**
     * 在聊天页的输入框里填 [text]，等框里正是这些字再点发送，输入框清空了才算发出。填一次、点一次：冷启动后中枢晚到的草稿只在输入框还空着时回填
     * （ComposerDrafts.applyHubDrafts，单元测试
     * applyHubDraftsDoesNotOverwriteUserEdits），不会盖掉填好的字；点了发送不清空就是真出了问题。
     */
    fun send(text: String) {
        composer().text = text
        waitUntil("输入框里是「$text」", 5_000) { Device.ui.hasObject(inputBox().text(text)) }
        waitFor("发送键", 5_000) { sendKey() }.tap("发送")
        waitUntil("输入框清空（发出去了）", 10_000) { !Device.ui.hasObject(inputBox().text(text)) }
    }

    /** 测试版主进程的进程号；没在跑时为 null。 */
    fun pid(): Int? = Device.run("pidof $PKG").out.trim().split(' ').firstOrNull()?.toIntOrNull()

    /** 测试版主进程的 zeta-hub 子进程（父进程是它、可执行文件是 libzeta_hub*.so）的进程号；没有时为 null。 */
    fun hubPid(): Int? {
        val app = pid() ?: return null
        // 只看它的直接子进程（pgrep -P）：逐个翻 /proc 下几百个进程、每个都起 cut 要 5 到 10 秒
        return Device.run(
                """
                for p in ${'$'}(pgrep -P $app); do
                  case ${'$'}(readlink /proc/${'$'}p/exe 2>/dev/null) in *libzeta_hub*) echo ${'$'}p ;; esac
                done
                """
                    .trimIndent(),
            )
            .out
            .lines()
            .firstOrNull { it.isNotBlank() }
            ?.trim()
            ?.toIntOrNull()
    }

    /** 设备上这个进程还在。 */
    fun alive(pid: Int): Boolean = Device.run("[ -d /proc/$pid ]").ok

    /** 测试版有 Activity 在前台（resumed）。 */
    fun resumed(): Boolean =
        Device.sh("dumpsys activity activities | grep -E 'ResumedActivity' || true")
            .contains("$PKG/")

    /** 测试版的界面停下了（onStop 过）。 */
    fun uiStopped(): Boolean =
        Device.sh(
                "dumpsys activity activities | grep -A40 'Hist.*$PKG/' | grep -m1 -oE ' state=[A-Z_]+' || true",
            )
            .contains("STOPPED")

    /**
     * 把测试版压到后台：主屏上开「系统跟踪」（NEW_TASK | EXCLUDE_FROM_RECENTS，不在最近任务里留记录），等测试版不在前台、界面也停下才返回。
     * 别的应用盖上来以后系统要等它空闲才停下被盖住的 Activity（最多约 10 秒），停下之前 Zeta 还算在前台。「系统跟踪」要开着开发者选项，否则一启动就退出。
     */
    fun background() {
        Device.sh(
            "am start -W --display 0 -f 0x10800000 -n com.android.traceur/.MainActivity >/dev/null 2>&1 || true",
        )
        waitUntil("测试版退到后台（开发者选项开着吗？）", 10_000) { !resumed() }
        waitUntil("测试版的界面停下（onStop）", 20_000) { uiStopped() }
    }

    /** 窗口列表（dumpsys window windows）里有标题是 [title] 的窗口：悬浮层 ZetaCapsule、ZetaResultCard 等。 */
    fun hasWindow(title: String): Boolean =
        Device.run("dumpsys window windows | grep -qE 'Window\\{.* $title\\}'").ok

    /** 名字以 [component] 开头的 Activity（比如 "com.android.settings/"）所在的屏号。 */
    fun displaysWith(component: String): Set<Int> {
        var display: Int? = null
        val found = mutableSetOf<Int>()
        for (line in Device.sh("dumpsys activity activities").lines()) {
            Regex("""^\s*Display #(\d+)""").find(line)?.let { display = it.groupValues[1].toInt() }
            val d = display
            if (d != null && line.contains(component)) found += d
        }
        return found
    }

    /** 测试版运行日志（files/diag/events.jsonl）的末尾 [lines] 行。 */
    fun events(lines: Int = 50): String =
        Device.run("tail -n $lines $DATA/files/diag/events.jsonl").out
}
