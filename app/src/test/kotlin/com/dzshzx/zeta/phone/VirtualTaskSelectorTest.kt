package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.joinThreadsNamed
import com.dzshzx.zeta.phone.tools.Shell
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VirtualTaskSelectorTest {
    @Test
    fun filtersHyperOsEmptyPlaceholderStacks() {
        val tasks =
            listOf(
                RootTask(
                    id = 10,
                    displayId = 7,
                    packageName = null,
                    visible = true,
                    topActivity = null,
                ),
                RootTask(
                    id = 11,
                    displayId = 7,
                    packageName = "unknown",
                    visible = true,
                    topActivity = "unknown",
                ),
                RootTask(
                    id = 12,
                    displayId = 7,
                    packageName = "miui-magic-windows",
                    visible = true,
                    topActivity = "miui-magic-windows/.Empty",
                ),
                RootTask(
                    id = 13,
                    displayId = 7,
                    packageName = "com.example.shop",
                    visible = true,
                    topActivity = "",
                ),
                RootTask(
                    id = 14,
                    displayId = 7,
                    packageName = "com.example.shop",
                    visible = false,
                    topActivity = "com.example.shop/.Main",
                ),
                RootTask(
                    id = 15,
                    displayId = 7,
                    packageName = "com.example.map",
                    visible = true,
                    topActivity = "com.example.map/.MapActivity",
                ),
                RootTask(
                    id = 20,
                    displayId = 0,
                    packageName = "com.miui.home",
                    visible = true,
                    topActivity = "com.miui.home/.Launcher",
                ),
            )

        val selected = VirtualTaskSelector.selectTasks(tasks, displayId = 7)
        assertEquals(listOf(14, 15), selected.map { it.id })
        assertEquals(15, VirtualTaskSelector.topTask(tasks, displayId = 7)?.id)
        assertEquals(
            listOf("com.example.shop", "com.example.map"),
            VirtualTaskSelector.packagesOnDisplay(tasks, 7),
        )
        assertTrue(VirtualTaskSelector.hasRemainingTasks(tasks, 7))

        val placeholdersOnly = tasks.take(4)
        assertNull(VirtualTaskSelector.topTask(placeholdersOnly, 7))
        assertFalse(VirtualTaskSelector.hasRemainingTasks(placeholdersOnly, 7))
    }

    @Test
    fun handoffFallsBackToTier2VdHelperAtmWhenAmMoveStackFails() {
        val base = FakePhone()
        val system =
            object : Shell {
                override fun run(command: String, timeoutMs: Long): CommandResult {
                    if (command.startsWith("am display move-stack ")) {
                        base.log += command
                        return CommandResult(1, "", "SecurityException: denied")
                    }
                    return base.run(command, timeoutMs)
                }
            }
        var atmMovedTask: Pair<Int, Int>? = null
        val baseDisplay = FakeAgentDisplay(displayId = 7, log = base.log)
        val display =
            object : AgentDisplay by baseDisplay {
                override fun moveTaskToDisplay(taskId: Int, targetDisplayId: Int): Boolean {
                    atmMovedTask = taskId to targetDisplayId
                    val moved = base.tasks.first { it.id == taskId }
                    base.open(moved.packageName, targetDisplayId)
                    return true
                }
            }
        val settingsApp = InstalledApps.Launcher("设置", "com.android.settings", ".Settings")
        val phone =
            testPhoneTools(
                shell = system,
                observer = FakeScreenObserver(apps = listOf(settingsApp)),
                createDisplay = { display },
            )
        val openReply = phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        assertFalse(toolTextOf(openReply), toolIsError(openReply))

        val reply = phone.handle(mcpToolCall("show_to_user"))
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertNotNull("Tier 1 失败后应降级到 Tier 2 VdHelper ATM", atmMovedTask)
        assertEquals(0, atmMovedTask!!.second)
        assertEquals(1, baseDisplay.closeCalls)
    }

    @Test
    fun handoffFallsBackToTier3LaunchAndPollsMainSettleBeforeRelease() {
        var pollsBeforeMainVisible = 2
        val base = FakePhone()
        var pendingPkgOnMain: String? = null
        val system =
            object : Shell {
                override fun run(command: String, timeoutMs: Long): CommandResult {
                    if (command.startsWith("am display move-stack ")) {
                        base.log += command
                        return CommandResult(1, "", "failed")
                    }
                    if (command.startsWith("am start ") && "--display 0 " in command) {
                        base.log += command
                        val comp = command.substringAfter(" -n ").substringBefore(' ').trim('\'')
                        pendingPkgOnMain = comp.substringBefore('/')
                        return CommandResult(0, "", "")
                    }
                    if (command == "am stack list" && pendingPkgOnMain != null) {
                        if (pollsBeforeMainVisible-- <= 0) {
                            base.open(pendingPkgOnMain!!, display = 0)
                            pendingPkgOnMain = null
                        }
                    }
                    return base.run(command, timeoutMs)
                }
            }
        val baseDisplay = FakeAgentDisplay(displayId = 7, log = base.log)
        val display =
            object : AgentDisplay by baseDisplay {
                override fun moveTaskToDisplay(taskId: Int, targetDisplayId: Int): Boolean = false
            }
        val settingsApp = InstalledApps.Launcher("设置", "com.android.settings", ".Settings")
        val phone =
            testPhoneTools(
                shell = system,
                observer = FakeScreenObserver(apps = listOf(settingsApp)),
                createDisplay = { display },
            )
        val openReply = phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        assertFalse(toolTextOf(openReply), toolIsError(openReply))

        val reply = phone.handle(mcpToolCall("show_to_user"))
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertTrue(
            "Tier 3 应触发主屏 am start 兜底：${base.log}",
            base.log.any { it.startsWith("am start ") && "--display 0 " in it },
        )
        assertTrue("主屏落定轮询应已耗尽等待次数后再释放虚拟屏", pollsBeforeMainVisible <= 0)
        assertEquals("主屏落定后应释放空虚拟屏", 1, baseDisplay.closeCalls)
    }

    @Test
    fun crossAppForegroundOnVirtualDisplayRefreshesPackageAndMutesAudio() {
        val phone = FakePhone().apply { installed += "com.example.music" }
        val store = FakeAudioStore()
        val guard = AudioFocusGuard(phone, store, user = 0)
        val seen = ArrayList<String>()
        guard.registerVirtualDisplay(
            displayId = 7,
            mainForeground = { "com.miui.home" },
            onForegroundPackage = { seen += it },
        )

        guard.onWindowShown("com.example.video", displayId = 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode("com.example.video"))
        assertEquals(listOf("com.example.video"), seen)

        // 系统包与无效包名忽略
        guard.onWindowShown("com.android.systemui", displayId = 7) { 0 }
        guard.onWindowShown("invalid", displayId = 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals(listOf("com.example.video"), seen)

        // 切到另一应用自动补静音并刷新包名
        guard.onWindowShown("com.example.music", displayId = 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode("com.example.music"))
        assertEquals(listOf("com.example.video", "com.example.music"), seen)

        // 虚拟屏释放后注销追踪且还原音频焦点
        guard.unregisterVirtualDisplay(7)
        guard.screenGone(7)
        assertEquals("foreground", phone.mode("com.example.video"))
        assertEquals("foreground", phone.mode("com.example.music"))
    }
}
