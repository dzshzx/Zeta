package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneToolsOrchestrationTest {
    private val settingsApp =
        InstalledApps.Launcher(
            label = "设置",
            packageName = "com.android.settings",
            activity = ".Settings",
        )

    private fun snapOf(vararg items: Triple<String, Int, Int>): ScreenSnapshot =
        ScreenSnapshot(
            found = items.map { (label, x, y) -> PhoneTools.Seen(null, x, y, label) },
            lines =
                items.mapIndexed { i, (label, x, y) ->
                    "[$i] Button \"$label\" ($x,$y) 可点"
                },
            topApp = "com.android.settings",
        )

    private fun openSettingsInBackground(
        phone: PhoneTools,
        shell: RecordingShell,
    ) {
        val reply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject { put("app", "设置") },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertTrue(phone.onAgentDisplay)
        assertTrue(
            shell.commands.any {
                it.startsWith("am start --user 0 --display 7 ") &&
                    it.contains("com.android.settings/.Settings")
            },
        )
        shell.commands.clear()
    }

    @Test
    fun blindActionsSkipAfterUserTouchOnBackgroundDisplayWhileScreenAndOpenAppProceed() {
        val display = FakeAgentDisplay(displayId = 7)
        val userTapDone = CountDownLatch(1)
        val shell = RecordingShell { cmd ->
            if (cmd == "input -d 7 tap 540 1200") userTapDone.countDown()
            CommandResult(0, "", "")
        }
        var currentSnap = snapOf(Triple("旧按钮", 100, 200))
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> currentSnap },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        openSettingsInBackground(phone, shell)
        phone.onReply("reply-1")

        val blindCases =
            listOf(
                "tap" to buildJsonObject { put("node", 0) },
                "long_press" to buildJsonObject { put("node", 0) },
                "swipe" to
                    buildJsonObject {
                        put("x1", 100)
                        put("y1", 500)
                        put("x2", 100)
                        put("y2", 100)
                    },
                "scroll" to buildJsonObject { put("direction", "down") },
                "type_text" to buildJsonObject { put("text", "abc") },
                "press_key" to buildJsonObject { put("key", "back") },
            )
        for ((index, case) in blindCases.withIndex()) {
            val (name, args) = case
            currentSnap = snapOf(Triple("新画面-$name", 500, 600))
            if (index == 0) {
                phone.userTap(0.5f, 0.5f, longPress = false)
                assertTrue(phone.userControlling)
                assertTrue(userTapDone.await(5, TimeUnit.SECONDS))
                phone.resumeByUser()
            } else {
                phone.touchedByUser.set(true)
            }
            shell.commands.clear()

            val reply = phone.handle(mcpToolCall(name, args))
            val text = toolTextOf(reply)
            assertTrue("$name 应算跳过报错：$text", toolIsError(reply))
            assertTrue("$name 应提示用户操作过：$text", "用户刚才在后台屏幕上手动操作过" in text)
            assertTrue("$name 应说明动作未执行：$text", "所以这次的 $name 没有执行" in text)
            assertTrue("$name 应交回新画面：$text", "新画面-$name" in text)
            assertTrue(
                "$name 跳过时不得发出任何 input 命令：${shell.commands}",
                shell.commands.none { it.startsWith("input ") },
            )
            assertEquals("新画面-$name", phone.listed(0)?.label)
        }

        currentSnap = snapOf(Triple("新读屏", 222, 333))
        phone.touchedByUser.set(true)
        val screenReply = phone.handle(mcpToolCall("screen"))
        assertFalse(toolTextOf(screenReply), toolIsError(screenReply))
        assertTrue("用户刚才在后台屏幕上手动操作过" in toolTextOf(screenReply))
        assertFalse("screen 不应被跳过", "没有执行" in toolTextOf(screenReply))
        assertTrue("新读屏" in toolTextOf(screenReply))

        shell.commands.clear()
        phone.touchedByUser.set(true)
        val openReply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject { put("app", "设置") },
                ),
            )
        assertFalse(toolTextOf(openReply), toolIsError(openReply))
        assertTrue("用户刚才在后台屏幕上手动操作过" in toolTextOf(openReply))
        assertFalse("open_app 不应被跳过", "没有执行" in toolTextOf(openReply))
        assertTrue(shell.commands.any { it.startsWith("am start --user 0 --display 7 ") })
    }

    @Test
    fun sameReplyLocksSeenUntilOnReplySwitchesToNewMessageId() {
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell()
        var currentSnap = snapOf(Triple("确定", 100, 200), Triple("取消", 300, 400))
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> currentSnap },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        openSettingsInBackground(phone, shell)

        phone.onReply("msg-1")

        currentSnap = snapOf(Triple("提交", 900, 900))

        val tap0 = phone.handle(mcpToolCall("tap", buildJsonObject { put("node", 0) }))
        assertFalse(toolTextOf(tap0), toolIsError(tap0))
        assertTrue(
            "第 1 次点击应命中 seen[0] (100,200)：${shell.commands}",
            "input -d 7 tap 100 200" in shell.commands,
        )
        assertTrue("结果里交回新画面", "提交" in toolTextOf(tap0))

        phone.onReply("msg-1")
        shell.commands.clear()
        assertTrue(
            "胶囊描述仍按旧 seen 编号",
            "取消" in phone.describeCall("tap", buildJsonObject { put("node", 1) }),
        )

        val tap1 = phone.handle(mcpToolCall("tap", buildJsonObject { put("node", 1) }))
        assertFalse(toolTextOf(tap1), toolIsError(tap1))
        assertTrue(
            "同回复第 2 次点击仍应命中 seen[1] (300,400)：${shell.commands}",
            "input -d 7 tap 300 400" in shell.commands,
        )

        phone.onReply("msg-2")
        shell.commands.clear()
        val tapNew0 = phone.handle(mcpToolCall("tap", buildJsonObject { put("node", 0) }))
        assertFalse(toolTextOf(tapNew0), toolIsError(tapNew0))
        assertTrue(
            "新回复后应命中 latest[0] (900,900)：${shell.commands}",
            "input -d 7 tap 900 900" in shell.commands,
        )

        val tapMissing = phone.handle(mcpToolCall("tap", buildJsonObject { put("node", 1) }))
        assertTrue(toolIsError(tapMissing))
        assertTrue("没有编号 1 的控件" in toolTextOf(tapMissing))
    }

    @Test
    fun lostBackgroundDisplayKeepsOnAgentDisplayTrueAndNeverFallsBackToMain() {
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell()
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("按钮", 100, 200)) },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        openSettingsInBackground(phone, shell)

        display.crash()
        assertTrue("失屏后必须保持 onAgentDisplay = true", phone.onAgentDisplay)

        val followUps =
            listOf(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 100)
                        put("y", 200)
                    },
                ),
                mcpToolCall("screen"),
                mcpToolCall("press_key", buildJsonObject { put("key", "back") }),
                mcpToolCall("show_to_user"),
            )
        for (req in followUps) {
            shell.commands.clear()
            val reply = phone.handle(req)
            assertTrue("失屏后应报错：${toolTextOf(reply)}", toolIsError(reply))
            assertTrue("应包含失屏说明：${toolTextOf(reply)}", "后台屏幕已经关掉了" in toolTextOf(reply))
            assertTrue("必须保持 onAgentDisplay = true", phone.onAgentDisplay)
            assertTrue(
                "绝不得向主屏执行命令：${shell.commands}",
                shell.commands.none { it.startsWith("input ") || it.startsWith("am ") },
            )
        }

        val mainScreen =
            phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertFalse(toolTextOf(mainScreen), toolIsError(mainScreen))
        assertFalse(phone.onAgentDisplay)
        assertTrue("主屏" in toolTextOf(mainScreen))
    }

    @Test
    fun testModeOpenAppFailureDoesNotFallBackToTestDisplay() {
        val shell = RecordingShell()
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val phone =
            testPhoneTools(
                settings = testSettings(mapOf("phoneDisplay" to 5)),
                shell = shell,
                observer = observer,
                createDisplay = { throw IllegalStateException("辅助进程 10 秒内没有回应") },
            )

        for (displayArg in listOf("auto", "background")) {
            shell.commands.clear()
            val reply =
                phone.handle(
                    mcpToolCall(
                        "open_app",
                        buildJsonObject {
                            put("app", "设置")
                            put("display", displayArg)
                        },
                    ),
                )
            val text = toolTextOf(reply)
            assertTrue("display=$displayArg 建屏失败应报错：$text", toolIsError(reply))
            assertTrue("应说明不回退测试屏：$text", "不回退到测试屏" in text)
            assertTrue("应包含原始失败原因：$text", "辅助进程 10 秒内没有回应" in text)
            assertTrue(
                "绝不能把应用开到测试屏 display 5 上：${shell.commands}",
                shell.commands.none { it.startsWith("am start") },
            )
            assertFalse(phone.onAgentDisplay)
        }

        val explicitMain =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("display", "main")
                    },
                ),
            )
        assertFalse(toolTextOf(explicitMain), toolIsError(explicitMain))
        assertTrue(shell.commands.any { it.startsWith("am start --user 0 --display 5 ") })
    }

    @Test
    fun normalMainDisplayStillFallsBackWhenBackgroundDisplayCreationFails() {
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val phone =
            testPhoneTools(
                settings = testSettings(mapOf("phoneDisplay" to 0)),
                shell = shell,
                observer = observer,
                createDisplay = { throw IllegalStateException("没有 root") },
            )

        val reply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject { put("app", "设置") },
                ),
            )
        val text = toolTextOf(reply)
        assertFalse(text, toolIsError(reply))
        assertTrue("真主屏上应回退主屏打开：$text", "改在主屏上打开" in text)
        assertFalse(phone.onAgentDisplay)
        assertTrue(shell.commands.any { it.startsWith("am start --user 0 --display 0 ") })
    }

    @Test
    fun explicitBackgroundDisplayFailureDoesNotFallBackToNormalMainDisplay() {
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val phone =
            testPhoneTools(
                settings = testSettings(mapOf("phoneDisplay" to 0)),
                shell = shell,
                observer = observer,
                createDisplay = { throw IllegalStateException("辅助进程 20 秒内没有回应") },
            )

        val reply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("display", "background")
                    },
                ),
            )
        val text = toolTextOf(reply)
        assertTrue("显式要求 background 且建屏失败时不应回退到主屏：$text", toolIsError(reply))
        assertTrue("应包含失败原因：$text", "后台屏幕没能建起来" in text)
        assertFalse(phone.onAgentDisplay)
        assertTrue("不应改在主屏启动应用：${shell.commands}", shell.commands.none { "am start" in it })
    }

    @Test
    fun unreadableScreenIsReadAgainAndNeverCapturedWhileLocked() {
        val blank = ScreenSnapshot(emptyList(), emptyList())
        var loaded = false
        val observer =
            FakeScreenObserver(
                snapshotProvider = { _, _, _ ->
                    if (loaded) snapOf(Triple("刚加载出来", 100, 200)) else blank
                },
            )
        val phone = testPhoneTools(observer = observer, sleep = { loaded = true })
        val text = toolTextOf(phone.handle(mcpToolCall("screen")))
        assertTrue("第一次空着就再读一次：$text", "刚加载出来" in text)
        assertEquals(2, observer.snapshotCalls)

        observer.mainLocked = true
        observer.snapshotProvider = { _, _, _ -> blank }
        val locked = phone.handle(mcpToolCall("screen"))
        assertFalse(toolTextOf(locked), toolIsError(locked))
        assertTrue(toolTextOf(locked), "手机锁着屏，没有截图" in toolTextOf(locked))
        assertTrue(
            "锁着时不往锁屏上输入",
            toolIsError(
                phone.handle(mcpToolCall("type_text", buildJsonObject { put("text", "1234") })),
            ),
        )
    }

    @Test
    fun capturesAreRefusedWhileTypingPasswordsEvenWhenAsked() {
        val observer =
            FakeScreenObserver(
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(
                        emptyList(),
                        listOf("[0] EditText (1,1) 密码"),
                        typingPassword = true,
                    )
                },
            )
        val shell = RecordingShell()
        val phone = testPhoneTools(observer = observer, shell = shell)
        val text =
            toolTextOf(
                phone.handle(mcpToolCall("screen", buildJsonObject { put("screenshot", true) })),
            )
        assertTrue(text, "正在输入密码，没有截图" in text)
        assertTrue("不换 root 截：${shell.commands}", shell.commands.none { "screencap" in it })
    }

    @Test
    fun tapThatChangesNothingSaysSo() {
        var label = "下一步"
        val observer =
            FakeScreenObserver(snapshotProvider = { _, _, _ -> snapOf(Triple(label, 100, 200)) })
        val phone = testPhoneTools(observer = observer)
        val tap =
            mcpToolCall(
                "tap",
                buildJsonObject {
                    put("x", 100)
                    put("y", 200)
                },
            )
        assertFalse("没看过屏，没得比", "没有变化" in toolTextOf(phone.handle(tap)))
        assertTrue("没有变化" in toolTextOf(phone.handle(tap)))
        label = "完成"
        assertFalse("没有变化" in toolTextOf(phone.handle(tap)))
    }

    @Test
    fun openAppUsesInjectedSleepAndNeverBlocksWallTime() {
        val slept = ArrayList<Long>()
        val display = FakeAgentDisplay(displayId = 9)
        val phone =
            testPhoneTools(
                sleep = { slept += it },
                observer =
                    FakeScreenObserver(
                        apps = listOf(settingsApp),
                        snapshotProvider = { _, _, _ -> snapOf(Triple("设置", 100, 200)) },
                    ),
                createDisplay = { display },
            )
        val startNs = System.nanoTime()
        val reply = phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        val elapsedMs = (System.nanoTime() - startNs) / 1_000_000L
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertEquals(listOf(1500L), slept)
        assertTrue("注入 sleep 后应在远低于 1500ms 内完成（实际 ${elapsedMs}ms）", elapsedMs < 1_000L)
    }

    @Test
    fun wakeNoteAppearsOnceWhenBackgroundDisplayWasAsleep() {
        val display = FakeAgentDisplay(displayId = 7, asleep = false)
        val slept = ArrayList<Long>()
        val phone =
            testPhoneTools(
                sleep = { slept += it },
                observer =
                    FakeScreenObserver(
                        apps = listOf(settingsApp),
                        snapshotProvider = { _, _, _ -> snapOf(Triple("条目", 100, 200)) },
                    ),
                createDisplay = { display },
            )
        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        display.sleep()
        slept.clear()

        val wokeReply = phone.handle(mcpToolCall("screen", JsonObject(emptyMap())))
        assertFalse(toolTextOf(wokeReply), toolIsError(wokeReply))
        assertTrue(AgentDisplaySlot.WOKE_NOTE in toolTextOf(wokeReply))
        assertEquals(listOf(200L), slept)

        val nextReply = phone.handle(mcpToolCall("screen", JsonObject(emptyMap())))
        assertFalse(AgentDisplaySlot.WOKE_NOTE in toolTextOf(nextReply))
    }

    @Test
    fun waitForAppUsesInjectedClockSleepAndForegroundObserver() {
        var now = 1_000L
        var polls = 0
        val display = FakeAgentDisplay(displayId = 7)
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("设置项", 100, 200)) },
            )
        val phone =
            testPhoneTools(
                clock = { now },
                sleep = { ms ->
                    now += ms
                    polls++
                    if (polls >= 2) observer.foregroundByDisplay[7] = settingsApp.packageName
                },
                observer = observer,
                createDisplay = { display },
            )
        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        polls = 0
        observer.foregroundByDisplay[7] = "com.example.other"

        val reply =
            phone.handle(
                mcpToolCall(
                    "wait",
                    buildJsonObject {
                        put("app", "设置")
                        put("timeout_ms", 2000)
                    },
                ),
            )
        val text = toolTextOf(reply)
        assertFalse(text, toolIsError(reply))
        assertTrue("应在两次虚拟轮询后等到应用：$text", "${settingsApp.packageName} 已经在最前面" in text)
        assertEquals(2, polls)
    }

    @Test
    fun typeTextByNodeAndWaitControlAvoidRedundantRootsQueries() {
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell()
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("搜索框", 100, 200)) },
                rootsProvider = { _, _, _ -> emptyList() },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        openSettingsInBackground(phone, shell)
        phone.onReply("reply-roots")

        val typeReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("node", 0)
                        put("text", "hello")
                    },
                ),
            )
        assertFalse(toolTextOf(typeReply), toolIsError(typeReply))
        assertEquals("按 node 输入不应触发全屏 roots IPC", 0, observer.rootsCalls)
        assertTrue("input -d 7 text 'hello'" in shell.commands)

        val waitReply =
            phone.handle(
                mcpToolCall(
                    "wait",
                    buildJsonObject {
                        put("match", "加载中")
                        put("gone", true)
                    },
                ),
            )
        assertFalse(toolTextOf(waitReply), toolIsError(waitReply))
        assertEquals("wait 首轮应复用初次 roots，不重复查询", 1, observer.rootsCalls)
    }

    @Test
    fun disabledAgentDisplayOpensOnMainWithoutCreatingBackgroundDisplay() {
        var created = 0
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val phone =
            testPhoneTools(
                settings = testSettings(mapOf("backgroundScreen" to false, "phoneDisplay" to 0)),
                shell = shell,
                observer = observer,
                createDisplay = {
                    created++
                    FakeAgentDisplay(displayId = 7)
                },
            )

        for (displayArg in listOf("auto", "background")) {
            shell.commands.clear()
            val reply =
                phone.handle(
                    mcpToolCall(
                        "open_app",
                        buildJsonObject {
                            put("app", "设置")
                            put("display", displayArg)
                        },
                    ),
                )
            val text = toolTextOf(reply)
            assertFalse("display=$displayArg 不应失败：$text", toolIsError(reply))
            assertEquals("关闭后台屏开关时不应建后台虚拟屏", 0, created)
            assertFalse(phone.onAgentDisplay)
            assertTrue(
                "应在主屏启动应用：${shell.commands}",
                shell.commands.any { it.startsWith("am start --user 0 --display 0 ") },
            )
            if (displayArg == "background") {
                assertTrue("显式要求 background 时应附带提示：$text", "关掉了「在后台屏幕上操作」" in text)
            } else {
                assertFalse("默认 auto 不应附带关闭提示：$text", "关掉了「在后台屏幕上操作」" in text)
            }
        }
    }

    /** 在后台屏幕上开着设置、它下面还有 [others]，调一次 show_to_user；返回那块屏，[taskListsLeft] 是其间查得成几次任务列表。 */
    private fun showSettingsToUser(
        vararg others: String,
        taskListsLeft: Int = Int.MAX_VALUE,
    ): Pair<PhoneTools, FakeAgentDisplay> {
        val display = FakeAgentDisplay(displayId = 7)
        val system = FakePhone()
        val phone =
            testPhoneTools(
                shell = system,
                observer = FakeScreenObserver(apps = listOf(settingsApp)),
                createDisplay = { display },
            )
        others.forEach { system.open(it, display = 7) }
        val opened = phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        assertFalse(toolTextOf(opened), toolIsError(opened))
        assertEquals(
            "移走之前都在后台屏幕上",
            listOf(settingsApp.packageName, *others),
            system.tasks.filter { it.display == 7 }.map { it.packageName },
        )

        system.taskListsLeft = taskListsLeft
        val shown = phone.handle(mcpToolCall("show_to_user"))
        assertFalse(toolTextOf(shown), toolIsError(shown))
        assertEquals(
            "设置到了主屏",
            0,
            system.tasks.single { it.packageName == settingsApp.packageName }.display,
        )
        assertFalse(phone.onAgentDisplay)
        return phone to display
    }

    @Test
    fun movingTheLastAppToMainClosesTheBackgroundDisplay() {
        val (phone, display) = showSettingsToUser()
        assertEquals(1, display.closeCalls)
        assertNull(phone.screenRef)
    }

    @Test
    fun movingOneOfSeveralAppsKeepsTheBackgroundDisplay() {
        val (phone, display) = showSettingsToUser("com.example.video")
        assertEquals(0, display.closeCalls)
        assertSame(display, phone.screenRef)
    }

    @Test
    fun unreadableTaskListAfterMovingKeepsTheBackgroundDisplay() {
        val (phone, display) = showSettingsToUser("com.example.video", taskListsLeft = 1)
        assertEquals("不知道屏空没空就不能关：关了屏上的应用跟着没了", 0, display.closeCalls)
        assertSame(display, phone.screenRef)
    }
}
