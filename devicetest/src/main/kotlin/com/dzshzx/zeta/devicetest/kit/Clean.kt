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
 * - 没有在跑的假 AGY（上个测试的对话都结束了，它们的托管日志不会再变）；
 * - 设置都改回了（[ZetaPrefs]、[HubPrefs] 没有记着原值）；
 * - Zeta 的悬浮窗口（胶囊、结果卡片、边缘流光、手势指示）都收起了；
 * - 主屏以外的屏上没有别的应用的任务（上个测试经手机工具在后台屏幕上开的应用）；
 * - 测试版在主屏前台，停在空的新对话上（有开场白、输入框是空的）。
 *
 * [ZetaRule] 每个测试结束后把状态收回干净（[reset]），再核对一遍（[leftovers]）；收不干净就让这个测试失败并说出剩下的是什么，然后结束测试版，
 * 下一个测试冷启动。每个测试开跑前再核对一遍。
 */
object Clean {
    val OVERLAYS =
        listOf(
            "ZetaCapsule",
            "ZetaResultCard",
            "ZetaEdgeGlow",
            "ZetaGestureIndicator",
            "ZetaDragTargets",
        )

    private fun fakeCheckSnippet(): String {
        val bin = RemoteHost.agyBin ?: return "fake_running=0"
        return "fake_running=0\n" + FakeAgy.matchAgyArgv0Loop(bin, "fake_running=1; break")
    }

    fun fakeAgyRunning(): Boolean {
        if (!RemoteHost.configured) return false
        return RemoteHost.run("${fakeCheckSnippet()}\n[ \"${'$'}fake_running\" = 1 ]").ok
    }

    fun overlays(): List<String> = OVERLAYS.filter { it in ZetaWindows.now().overlays }

    /** 干净与否要看的设备与远端状态（每个测试前后各读一次）。 */
    private class State(
        val fakeRunning: Boolean,
        val scenario: Boolean,
        val prefs: List<String>,
        val overlays: List<String>,
        val tasks: List<String>,
        val resumed: Boolean,
        val hubNotExecutable: Boolean,
        val authBackup: Boolean,
    )

    private fun state(): State {
        val lines =
            Device.sh(
                    """
                    for f in /data/local/tmp/${Zeta.PKG}-prefs-orig.json /data/local/tmp/${Zeta.PKG}-hub-prefs-*; do [ -e "${'$'}f" ] && echo "prefs ${'$'}f"; done
                    apk=${Zeta.APK}
                    if [ -n "${'$'}apk" ]; then for f in "${'$'}(dirname "${'$'}apk")"/lib/*/libzeta_hub*.so; do [ -f "${'$'}f" ] && [ ! -x "${'$'}f" ] && echo hub_noexec && break; done; fi
                    dumpsys window windows | grep -E 'Window\{' | sed 's/^/window /'
                    ${TASKS.replace("print d", "print \"task\", d")}
                    dumpsys activity activities | grep -E 'ResumedActivity' | grep -q '${Zeta.PKG}/' && echo resumed
                    true
                    """
                        .trimIndent(),
                )
                .lines()
        val remoteLines =
            if (RemoteHost.configured) {
                val dirQ = Device.q(FakeAgy.dir)
                RemoteHost.run(
                        """
                        ${fakeCheckSnippet()}
                        [ "${'$'}fake_running" = 1 ] && echo fake
                        [ -e $dirQ ] && echo scenario
                        true
                        """
                            .trimIndent(),
                    )
                    .out
                    .lines()
            } else {
                emptyList()
            }
        fun tagged(tag: String) =
            lines.filter { it.startsWith("$tag ") }.map { it.substring(tag.length + 1) }
        val windows = ZetaWindows.parse(tagged("window"))
        return State(
            fakeRunning = "fake" in remoteLines,
            scenario = "scenario" in remoteLines,
            prefs = tagged("prefs"),
            overlays = OVERLAYS.filter { it in windows.overlays },
            tasks = tagged("task"),
            resumed = "resumed" in lines,
            hubNotExecutable = "hub_noexec" in lines,
            authBackup = RemoteHost.hasAuthBackup(),
        )
    }

    /** 主屏以外的屏上的任务：「屏号 任务号 包名/类名」。 */
    fun foreignTasks(): List<String> = Device.sh(TASKS).lines().filter { it.isNotBlank() }

    private val TASKS =
        """
        am stack list | awk '
          /^RootTask id=/ { d = ""; for (i = 1; i <= NF; i++) if (${'$'}i ~ /^displayId=/) { d = ${'$'}i; sub(/displayId=/, "", d) } }
          /^ +taskId=/ && d != "" && d != "0" { t = ${'$'}1; sub(/taskId=/, "", t); sub(/:${'$'}/, "", t); print d, t, ${'$'}2 }'
        """
            .trimIndent()

    /** 主屏上的聊天页是空的新对话：有开场白，输入框是空的（不看前台是谁）。 */
    private fun emptyChatShown(): Boolean =
        Device.ui.hasObject(By.displayId(0).pkg(Zeta.PKG).text(Zeta.GREETING)) &&
            Device.ui
                .findObject(By.displayId(0).pkg(Zeta.PKG).clazz("android.widget.EditText"))
                ?.text
                .isNullOrEmpty()

    fun onEmptyChat(): Boolean = Zeta.resumed() && emptyChatShown()

    /** 剩下的、不干净的东西，一样一行；干净时为空。[chat] 为 false 时不看测试版的界面（它没在跑时）。 */
    fun leftovers(chat: Boolean = true): List<String> {
        val s = state()
        return listOfNotNull(
            "还有在跑的假 AGY（上个对话没结束）".takeIf { s.fakeRunning },
            "改过的设置没改回：${s.prefs.joinToString()}".takeIf { s.prefs.isNotEmpty() },
            "测试版的 libzeta_hub*.so 缺少可执行权限".takeIf { s.hubNotExecutable },
            "直连测试的远端 authorized_keys 备份未还原".takeIf { s.authBackup },
            "悬浮窗口还挂着：${s.overlays.joinToString()}".takeIf { s.overlays.isNotEmpty() },
            "主屏以外还有任务（屏号 任务号 Activity）：${s.tasks.joinToString("；")}"
                .takeIf {
                    s.tasks.isNotEmpty()
                },
            "测试版没停在主屏前台的空新对话上".takeIf { chat && !(s.resumed && emptyChatShown()) },
        )
    }

    /** 恢复被测试去掉可执行权限的 libzeta_hub*.so，并结束测试版让后续冷启动拉起中枢。 */
    private fun restoreHubExecutable() {
        Device.sh(
            """
            apk=${Zeta.APK}
            if [ -n "${'$'}apk" ]; then
              for f in "${'$'}(dirname "${'$'}apk")"/lib/*/libzeta_hub*.so; do
                [ -f "${'$'}f" ] && [ ! -x "${'$'}f" ] && chmod 755 "${'$'}f"
              done
            fi
            true
            """
                .trimIndent(),
        )
        Zeta.forceStop()
    }

    /**
     * 若前序测试中途失败被强杀并回滚 zeta.xml（清空 mutedApps），系统设置可能残留 TAKE_AUDIO_FOCUS: ignore；此处按需复位防止污染后续
     * PhoneGateTest。
     */
    internal fun restoreSettingsAudioFocus() {
        val current = Device.sh("cmd appops get --user 0 $SETTINGS_APP TAKE_AUDIO_FOCUS").trim()
        if ("TAKE_AUDIO_FOCUS: ignore" in current) {
            Device.run("cmd appops set --user 0 $SETTINGS_APP TAKE_AUDIO_FOCUS foreground")
        }
    }

    /**
     * 把状态收回干净，只收拾不干净的那几样（先读一遍状态）：撤下假 AGY 并等它退出，改回设置，恢复被改权限的 libzeta_hub*.so 与直连测试的远端
     * authorized_keys 备份，移走主屏以外的任务；测试版在跑、没停在空的新对话上时
     * 开一个新对话（顺带拉回前台）；悬浮窗口还挂着时等它收起。改回设置会结束测试版（改设置都是先停再写），这时下一个测试冷启动。 [ui] 为 false
     * 时不碰测试版的界面（测试失败后、运行开头）。返回收拾过测试版的界面没有：测试版没在跑时没收拾，之后核对也不该看界面（[leftovers] 的 chat）——
     * 测试版停着时系统随时可能把它的进程拉起来（无障碍服务、通知监听重新绑定），起来的只有进程、没有界面。
     */
    fun reset(ui: Boolean = true): Boolean {
        val s = state()
        if (s.scenario || s.fakeRunning) FakeAgy.off()
        if (s.fakeRunning) within("假 AGY 退出", 5_000) { !fakeAgyRunning() }
        if (s.prefs.isNotEmpty()) {
            ZetaPrefs.restore()
            HubPrefs.restore()
        }
        if (s.hubNotExecutable) restoreHubExecutable()
        if (s.authBackup) RemoteHost.restoreAuthorizedKeys()
        for (task in s.tasks) {
            trace("移走", android.os.SystemClock.uptimeMillis(), "主屏以外的任务 $task")
            Device.run("am stack remove ${task.split(' ')[1]}")
        }
        // 移走是异步的：任务里的 Activity 要等退场做完才从列表里消失
        if (s.tasks.isNotEmpty()) within("主屏以外的任务移走", 5_000) { foreignTasks().isEmpty() }
        restoreSettingsAudioFocus()
        if (!ui || Zeta.pid() == null) return false
        if (!(s.resumed && emptyChatShown())) Zeta.newChat()
        if (s.overlays.isNotEmpty()) within("悬浮窗口收起", 5_000) { overlays().isEmpty() }
        return true
    }
}
