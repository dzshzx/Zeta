package com.dzshzx.zeta.devicetest.kit

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.UiObject2

/** 系统设置的包名：手机工具测试在后台屏幕上开的应用。 */
const val SETTINGS_APP = "com.android.settings"

/**
 * 被测的测试版（com.dzshzx.zeta.dev）：启动、冷启动、压后台，在聊天页发消息，读它的进程、窗口和控件。
 *
 * 测试版开在模拟器的主屏（屏号 0）上：模拟器的主屏没人用，UiAutomator、输入法都只认主屏；Zeta 的「主屏」（悬浮层、手机工具）也就是它。 不对正式版做任何事。
 */
object Zeta {
    const val PKG = "com.dzshzx.zeta.dev"
    const val ACTIVITY = "com.dzshzx.zeta.ui.MainActivity"
    const val DATA = "/data/user/0/$PKG"

    /** shell 里展开成测试版安装包（base.apk）的路径；装了别的版本以后也跟着变，所以每次现查。 */
    const val APK = "\$(pm path $PKG | sed -n 's/^package://p' | grep -m1 'base.apk\$')"

    /** 带上它（布尔 true）打开测试版：开一个空的新对话（MainActivity.acceptNewChat，只有测试版认）。 */
    const val EXTRA_NEW_CHAT = "com.dzshzx.zeta.extra.NEW_CHAT"

    /** 带上主机的编号打开测试版：直接打开那台主机的设置页（SettingsLink.HOST_EXTRA，只有测试版认）。 */
    const val EXTRA_SETTINGS_HOST = "com.dzshzx.zeta.extra.SETTINGS_HOST"

    /** 带上页名打开：直接打开设置里的那一页（SettingsLink.EXTRA，通知用的，页名是 SettingsSubPage.link）。 */
    const val EXTRA_SETTINGS_PAGE = "com.dzshzx.zeta.extra.SETTINGS_PAGE"

    /** 带上会话号打开：切到那个对话（MainActivity.acceptConversation，胶囊和通知用的）。 */
    const val EXTRA_CONVERSATION = "com.dzshzx.zeta.extra.CONVERSATION"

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

    /**
     * 测试版停着时以 root 跑 [script]（改它的数据文件用），返回输出。停、跑、再停放在同一条命令里：被 force-stop 后系统可能马上又把测试版拉起来
     * （通知监听重新绑定），拉起来的进程要是先读了旧数据，之后自己保存时会把这次改的冲掉。返回时测试版是停着的。
     */
    fun whileStopped(script: String): String =
        Device.sh("am force-stop $PKG\n$script\nam force-stop $PKG")

    /**
     * 测试版停着时把它的数据文件 [path]（[DATA] 下）写成 [data]，[data] 为 null 时删掉。文件已在时原地写，保住所有者与 SELinux 标签； 还没有时经
     * run-as 以应用的身份建（连同目录）。返回时测试版是停着的。
     */
    fun putFile(path: String, data: ByteArray?) {
        require(path.startsWith("$DATA/")) { "不是测试版的数据文件：$path" }
        if (data == null) {
            whileStopped("rm -f $path")
            return
        }
        val tmp = "/data/local/tmp/zeta-devicetest-put"
        val rel = path.removePrefix("$DATA/")
        Device.writeFile(tmp, data)
        whileStopped(
            """
            if [ -f $path ]; then cat $tmp > $path; else run-as $PKG sh -c 'mkdir -p ${rel.substringBeforeLast('/')} && cat > $rel' < $tmp; fi
            rm -f $tmp
            """
                .trimIndent(),
        )
    }

    /**
     * 在主屏上启动测试版（已经在跑就拉到前台，由 onNewIntent 收下），等 Activity 起来才返回。[extras] 是启动参数（上面的
     * `EXTRA_…`），值是布尔或字符串。
     */
    fun launch(vararg extras: Pair<String, Any>) {
        val args =
            extras.joinToString("") { (name, value) ->
                when (value) {
                    is Boolean -> " --ez $name $value"
                    else -> " --es $name ${Device.q(value.toString())}"
                }
            }
        Device.sh("am start -W --user 0 --display 0 -n $PKG/$ACTIVITY$args >/dev/null")
    }

    /** 冷启动：结束测试版再在主屏上打开，等聊天页的输入框出来，返回它。 */
    fun coldStart(): UiObject2 {
        forceStop()
        Device.sh("input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard")
        launch()
        return composer()
    }

    /**
     * 开一个空的新对话，等开场白出来：带 NEW_CHAT 的 Intent 打开测试版（同顶栏菜单里的「新对话」，盖在聊天页上的页面一并关掉；没在前台时拉到前台）。
     * 开场白没出来（盖着对话框、弹出菜单，Intent 收不掉）就按一下返回键再来，最多 3 次。新对话共用一份草稿：上个测试没发出去的字会留在输入框里，清掉。
     */
    fun newChat() {
        val opened =
            (1..3).any {
                if (it > 1) Device.back()
                launch(EXTRA_NEW_CHAT to true)
                within("新对话的开场白", 3_000) {
                    Device.ui.hasObject(By.displayId(0).pkg(PKG).text(GREETING))
                }
            }
        if (!opened) throw AssertionError("开不出新对话：按了两次返回键也没等到开场白")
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

    /**
     * 前台（resumed）的测试版 Activity，写成「包名/类名」（比如
     * `com.dzshzx.zeta.dev/com.dzshzx.zeta.ui.MainActivity`）；不在前台时为 null。
     */
    fun resumedActivity(): String? =
        Regex("""${Regex.escape(PKG)}/[A-Za-z0-9_.]+""")
            .find(Device.sh("dumpsys activity activities | grep -E 'ResumedActivity' || true"))
            ?.value

    /** 测试版有 Activity 在前台（resumed）。 */
    fun resumed(): Boolean = resumedActivity() != null

    /** 名字以 [component] 开头的 Activity（比如 "com.android.settings/"）的状态（RESUMED、STOPPED 等）；没有时为 null。 */
    fun activityState(component: String): String? =
        Device.sh(
                "dumpsys activity activities | grep -A40 'Hist.*$component' | grep -m1 -oE ' state=[A-Z_]+' || true",
            )
            .trim()
            .removePrefix("state=")
            .ifEmpty { null }

    /** 测试版的界面停下了（onStop 过）。 */
    fun uiStopped(): Boolean = activityState("$PKG/") == "STOPPED"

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

    /** 窗口列表里挂着 Zeta 的悬浮窗口 [title]（ZetaCapsule、ZetaResultCard 等，读法见 [ZetaWindows]）。 */
    fun hasWindow(title: String): Boolean = title in ZetaWindows.now().overlays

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
