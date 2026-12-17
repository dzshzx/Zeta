package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskOutput
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.clipMonoBlockText
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf

class LiveCommandOutputTest : ComposeUiTest() {
    private data class WatchCall(val on: Boolean, val id: String)

    private class TestLifecycleOwner : LifecycleOwner {
        val registry = LifecycleRegistry(this).apply { currentState = Lifecycle.State.RESUMED }
        override val lifecycle: Lifecycle
            get() = registry
    }

    private fun outputWatchCalls(transport: InMemoryHubTransport): List<WatchCall> =
        transport
            .calls("watch")
            .filter { it.params["kind"]?.jsonPrimitive?.content == "output" }
            .map {
                WatchCall(
                    on = it.params["on"]?.jsonPrimitive?.boolean == true,
                    id = it.params["id"]?.jsonPrimitive?.content.orEmpty(),
                )
            }

    private fun settle(runtime: ZetaRuntime) {
        runtime.bridge.flush()
        shadowOf(app.mainLooper).idle()
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(app.mainLooper).idle()
        compose.waitForIdle()
    }

    @Test
    fun runningCommandStepWatchesOutputWhileExpandedAndHandsBackOnFinish() {
        val outputText = AtomicReference("building step 1\n")
        val detailText = AtomicReference("go test ./...")
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("tool.detail") { buildJsonObject { put("text", detailText.get()) } }
                .onCall("taskoutput") {
                    val text = outputText.get()
                    buildJsonObject {
                        put("got", true)
                        put("text", text)
                        put("total_bytes", text.toByteArray().size)
                        put("truncated", false)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        settle(runtime)
        awaitMain { runtime.bridge.convIdOf(conv) != null }
        conv.core { it.copy(process = true) }

        fun cmdItem(status: ToolStatus) =
            WorkItem(
                id = "w-cmd",
                steps =
                    listOf(
                        ToolStep(
                            id = "cmd-1",
                            name = "exec_command",
                            input = buildJsonObject { put("command", "go test ./...") },
                            status = status,
                            result = if (status == ToolStatus.Success) "ok final" else "",
                            look =
                                ToolLook(
                                    icon = "terminal",
                                    title = "Run unit tests",
                                    hasDetail = true,
                                    resultInDetail = status == ToolStatus.Success,
                                ),
                        ),
                    ),
            )

        runtime.showChat("实时命令输出", listOf(UserItem("u1", "跑测试"), cmdItem(ToolStatus.Running)))
        transport.clearCalls()
        val owner = TestLifecycleOwner()

        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        ChatScreen(
                            onOpenPane = {},
                            onOpenSettings = {},
                            onOpenInstall = {},
                            onOpenLogin = {},
                        )
                    }
                }
            }
        }
        settle(runtime)

        // 折叠态不订阅
        assertEquals(emptyList<WatchCall>(), outputWatchCalls(transport))

        // 展开工作组，再展开命令步骤
        val groupHeader = Strings.chatWorkRunningStep(1, "Run unit tests")
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("Run unit tests").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Run unit tests").performClick()
        settle(runtime)

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("building step 1", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(listOf(WatchCall(true, "cmd-1")), outputWatchCalls(transport))

        // 退后台自动退订且 whileStarted 停止消费更新
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(listOf(WatchCall(false, "cmd-1")), outputWatchCalls(transport))

        compose.runOnUiThread {
            conv.coreTaskOutput("cmd-1", TaskOutput("bg hidden line", 14, false))
        }
        settle(runtime)
        assertTrue(
            compose
                .onAllNodesWithText("bg hidden line", substring = true)
                .fetchSemanticsNodes()
                .isEmpty(),
        )

        // 回到前台恢复订阅并刷新最新尾日志
        transport.clearCalls()
        outputText.set("building step 2\n")
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        settle(runtime)
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("building step 2", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(listOf(WatchCall(true, "cmd-1")), outputWatchCalls(transport))

        // 折叠步骤立即退订
        transport.clearCalls()
        compose.onNodeWithText("Run unit tests").performClick()
        settle(runtime)
        assertEquals(listOf(WatchCall(false, "cmd-1")), outputWatchCalls(transport))

        // 再次展开并完成步骤：自动退订并无缝交回 tool.detail 终态结果
        transport.clearCalls()
        compose.onNodeWithText("Run unit tests").performClick()
        settle(runtime)
        assertEquals(listOf(WatchCall(true, "cmd-1")), outputWatchCalls(transport))

        transport.clearCalls()
        detailText.set("go test ./...\n\nPASS all final tests")
        runtime.showChat("实时命令输出", listOf(UserItem("u1", "跑测试"), cmdItem(ToolStatus.Success)))
        settle(runtime)
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("PASS all final tests", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(listOf(WatchCall(false, "cmd-1")), outputWatchCalls(transport))
    }

    @Test
    fun nonCommandAndPhoneShellStepsDoNotWatchTaskOutput() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                buildJsonObject { put("text", "some detail") }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        settle(runtime)
        awaitMain { runtime.bridge.convIdOf(conv) != null }
        conv.core { it.copy(process = true) }

        val work =
            WorkItem(
                id = "w-non-cmd",
                steps =
                    listOf(
                        ToolStep(
                            id = "read-1",
                            name = "read_file",
                            input = buildJsonObject { put("path", "a.go") },
                            status = ToolStatus.Running,
                            result = "",
                            look = ToolLook(icon = "file", title = "Read a.go", hasDetail = true),
                        ),
                        ToolStep(
                            id = "phone-1",
                            name = "mcp__phone__shell",
                            input = buildJsonObject { put("command", "id") },
                            status = ToolStatus.Running,
                            result = "",
                            look =
                                ToolLook(
                                    icon = "terminal",
                                    title = "Phone shell",
                                    phoneTool = "shell",
                                    hasDetail = true,
                                ),
                        ),
                    ),
            )
        runtime.showChat("非命令工具", listOf(UserItem("u1", "看文件"), work))
        transport.clearCalls()

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        settle(runtime)

        val lastStep = work.steps.last() as ToolStep
        val groupHeader = Strings.chatWorkRunningStep(2, lastStep.titleSaid())
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("Read a.go").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Read a.go").performClick()
        compose.onNodeWithText(lastStep.titleSaid()).performClick()
        settle(runtime)

        assertEquals(emptyList<WatchCall>(), outputWatchCalls(transport))
        assertFalse(
            ToolStep(
                    id = "p",
                    name = "mcp__phone__shell",
                    input = null,
                    status = ToolStatus.Running,
                    result = "",
                    look = ToolLook(icon = "terminal", phoneTool = "shell"),
                )
                .isLiveCommandStep(),
        )
    }

    @Test
    fun backgroundedCommandStepWatchesByStepIdAndStopsWhenBgTaskFinishes() {
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("tool.detail") { buildJsonObject { put("text", "npm run dev") } }
                .onCall("taskoutput") {
                    buildJsonObject {
                        put("got", true)
                        put("text", "listening on :3000\n")
                        put("total_bytes", 19)
                        put("truncated", false)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        settle(runtime)
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        fun bgTask(state: TaskState) =
            BackgroundTask(
                id = "b1",
                type = "local_bash",
                kind = TaskKind.Command,
                description = "dev server",
                command = "npm run dev",
                agentType = null,
                toolUseId = "toolu_bg1",
                startedAt = 1_700_000_000_000L,
                state = state,
            )

        conv.core { it.copy(process = true, tasks = listOf(bgTask(TaskState.Running))) }
        val work =
            WorkItem(
                id = "w-bg",
                steps =
                    listOf(
                        ToolStep(
                            id = "toolu_bg1",
                            name = "Bash",
                            input = buildJsonObject { put("command", "npm run dev") },
                            status = ToolStatus.Success,
                            result = "running in background",
                            look =
                                ToolLook(
                                    icon = "terminal",
                                    title = "npm run dev",
                                    hasDetail = true,
                                ),
                        ),
                    ),
            )
        runtime.showChat("后台命令卡片", listOf(UserItem("u1", "启动服务"), work))
        transport.clearCalls()

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        settle(runtime)

        val groupHeader = Strings.chatStepsDone(1)
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("npm run dev").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("npm run dev").performClick()
        settle(runtime)

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("listening on :3000", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(listOf(WatchCall(true, "toolu_bg1")), outputWatchCalls(transport))

        // 后台任务结束后自动退订
        transport.clearCalls()
        conv.core { it.copy(tasks = listOf(bgTask(TaskState.Completed))) }
        settle(runtime)
        assertEquals(listOf(WatchCall(false, "toolu_bg1")), outputWatchCalls(transport))
    }

    @Test
    fun clipMonoBlockTextPreservesTailAndSurrogatePairs() {
        val longHead = "a".repeat(3999)
        val emoji = "\uD83D\uDE80" // 2 UTF-16 code units
        val tail = "z".repeat(4000)
        val full = longHead + emoji + tail
        val clipped = clipMonoBlockText(full, tail = true)
        assertTrue(clipped.startsWith("…\n"))
        assertTrue(clipped.endsWith(tail))

        // 边界刚好落在低代理上时跳过低代理，避免截出孤立代理
        val onSurrogate = "a".repeat(100) + emoji + "b".repeat(3999)
        val safeTail = clipMonoBlockText(onSurrogate, tail = true)
        assertTrue(safeTail.startsWith("…\n"))
        assertFalse(Character.isLowSurrogate(safeTail[2]))
        assertEquals("…\n" + "b".repeat(3999), safeTail)

        // 非尾部截断边界刚好落在高代理上时回退 1 位，避免末尾残留孤立高代理
        val headOnSurrogate = "a".repeat(3999) + emoji + "b".repeat(100)
        val safeHead = clipMonoBlockText(headOnSurrogate, tail = false)
        assertTrue(safeHead.endsWith("\n…"))
        assertFalse(Character.isHighSurrogate(safeHead[safeHead.length - 3]))
        assertEquals("a".repeat(3999) + "\n…", safeHead)
    }
}
