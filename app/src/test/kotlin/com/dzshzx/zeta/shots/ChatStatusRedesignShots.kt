package com.dzshzx.zeta.shots

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Test

/** 手机端「去 Eta 化」状态泳道与统一半屏抽屉真实整屏截图（1220×2656）：跟底双胶囊态、上滑退让回底态、半屏抽屉态。 */
class ChatStatusRedesignShots : ShotTest() {
    private fun stressRuntime(): ZetaRuntime {
        val transport =
            InMemoryHubTransport().onCore("system.cpu") {
                buildJsonObject {
                    put("percent", 4)
                    put("cores", 8)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat(
            "Fixing Tailscale Background Tunnel Drops",
            listOf(
                UserItem(
                    "u1",
                    "排查 Android 退后台 15 分钟后 Tailscale 隧道断连的根因，分三路对抗代理并行核查：Doze 生命周期、本地转发与心跳、Go 中枢与 SSH 传输。",
                ),
                WorkItem(
                    "w1",
                    listOf(
                        ToolStep(
                            id = "s1",
                            name = "Agent",
                            input = buildJsonObject { put("description", "Android 生命周期与闹钟") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("agent", "派生对抗代理 · Android Doze"),
                        ),
                        ToolStep(
                            id = "s2",
                            name = "Agent",
                            input = buildJsonObject { put("description", "本地转发与心跳") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("agent", "派生对抗代理 · 本地端口与心跳"),
                        ),
                        ToolStep(
                            id = "s3",
                            name = "Agent",
                            input = buildJsonObject { put("description", "Go 中枢与 SSH 传输") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("agent", "派生对抗代理 · Go Hub & SSH"),
                        ),
                    ),
                ),
                AnswerItem(
                    "a1",
                    "三路对抗代理已各自交卷：\n\n" +
                        "- 第 1 路（Android 生命周期与闹钟）交回 7 条带实跑测试的发现，指出部分场景未在休眠唤醒窗补齐状态同步。\n" +
                        "- 第 2 路（本地端口转发与心跳）回报 6 条发现，核心指向 `keepalive` 在息屏延迟唤醒后未触发主动重建。\n" +
                        "- 第 3 路（Go Hub & SSH Transport Adversary）正在做最后一轮 SSH 断流探针复核。",
                    streaming = false,
                ),
                UserItem(
                    "u2",
                    "按 /interrogate 的核验要求，先在主会话逐条复跑三路探针命令核对输出，剔除不成立条目并合并同源发现。",
                ),
                ThoughtItem(
                    "t2",
                    "先逐条复跑第 1、2 路给出的回归测试，核对日志时间戳与状态机边界，再把第 3 路 Go 中枢与 SSH 传输的发现并入最终根因清单。",
                    streaming = false,
                ),
                WorkItem(
                    "w2",
                    listOf(
                        ToolStep(
                            id = "s4",
                            name = "Read",
                            input = buildJsonObject { put("file_path", "hub/chat/tunnel.go") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("file", "读取 hub/chat/tunnel.go"),
                        ),
                        ToolStep(
                            id = "s5",
                            name = "Bash",
                            input =
                                buildJsonObject { put("command", "go test ./client/sshlink/...") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("terminal", "复跑 go test ./client/sshlink/..."),
                        ),
                        ToolStep(
                            id = "s6",
                            name = "Bash",
                            input = buildJsonObject { put("command", "go test ./hub/chat/...") },
                            status = ToolStatus.Running,
                            result = null,
                            startedAt = ShotNow - 42_000L,
                            look = ToolLook("terminal", "复跑 go test ./hub/chat/..."),
                        ),
                    ),
                ),
                AnswerItem(
                    "a2",
                    "第 1、2 路共 13 条原始发现已完成主会话实跑核验（确认 9 条有效、剔除 4 条假阳性）。正在复跑第 3 路 `./hub/chat/...` 探针并合并同源根因。",
                    streaming = true,
                ),
            ),
        )
        runtime.conversations.current.core {
            it.copy(
                harness = Harnesses.AGY,
                process = true,
                busy = true,
                canEnd = true,
                lastActivity = ShotNow - 42_000L,
                mode = ConvMode(user = "auto", shown = "auto"),
                effort = "high",
                appliedEffort = "high",
                usage =
                    UsageView(
                        fraction = 148_000f / 400_000f,
                        level = ContextLevel.Normal,
                        context = "148K / 400K · 37.0%",
                        contextKnown = true,
                    ),
                turnActivity =
                    TurnActivity(
                        kind = "tool",
                        prominent = true,
                        text = "正在复跑探针",
                        startedAt = ShotNow - 42_000L,
                        workRow = 5,
                        target = "work",
                    ),
                todos = sampleTodos,
                activeTasks = 1,
                agentTree =
                    ChatAgentTree(
                        mode = "tree",
                        title = "多代理执行树",
                        hasNonSwarm = true,
                        totalNodes = 3,
                        activeCount = 1,
                        alertCount = 0,
                        activeLabel = "Go Hub & SSH Transport Adversary",
                        activeAction = "正在复跑 ./hub/chat 与 SSH 重连探针",
                        roots =
                            listOf(
                                ChatAgentTreeRoot(
                                    id = "node-go-hub-ssh",
                                    typeName = "Adversary",
                                    role = "Go Hub & SSH Transport Adversary",
                                    label = "Go Hub & SSH Transport Adversary",
                                    status = "running",
                                    statusText = "运行中",
                                ),
                            ),
                        entry =
                            AgentTreeEntrySummary(
                                title = "多代理执行树",
                                primaryRootTitle = "Go Hub & SSH Transport Adversary",
                                running = true,
                                activeDetail = "Go Hub & SSH Transport Adversary · 正在复跑探针",
                                idleDetail = "Go Hub & SSH Transport Adversary",
                                stripHeadline = "多代理执行树 · 1 项运行中",
                                stripDetail = "Go Hub & SSH Transport Adversary · 正在复跑探针",
                                stripTone = "running",
                                entrySummary = "共 3 个节点 · Go Hub & SSH Transport Adversary",
                            ),
                    ),
            )
        }
        return runtime
    }

    @Test
    fun following() {
        val runtime = stressRuntime()
        shoot(
            "mobile-redesign-following",
            prepare = {
                onNodeWithText("3/4", substring = true).assertIsDisplayed()
                onNodeWithText("正在复跑探针", substring = true).assertIsDisplayed()
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    @Test
    fun scrolled() {
        val runtime = stressRuntime()
        shoot(
            "mobile-redesign-scrolled",
            prepare = {
                mainClock.autoAdvance = true
                try {
                    onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
                } finally {
                    mainClock.autoAdvance = false
                }
                settle()
                onAllNodesWithText("3/4").assertCountEquals(0)
                onNodeWithContentDescription(Strings.chatScrollToBottom()).assertIsDisplayed()
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    @Test
    fun sheet() {
        val runtime = stressRuntime()
        shoot(
            "mobile-redesign-sheet",
            prepare = {
                onNodeWithContentDescription(
                        Strings.chatTodoA11y(
                            sampleTodos.done,
                            sampleTodos.total,
                            sampleTodos.current!!.activeFormSaid(),
                        ),
                    )
                    .performClick()
                settle()
                onNodeWithText(Strings.chatStatusOpenAgentTree()).assertIsDisplayed()
                onNodeWithText("汇总三路对抗代理原始发现").assertIsDisplayed()
                onNodeWithText("合并同源根因并输出终稿").assertIsDisplayed()
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    private companion object {
        val sampleTodos =
            TodoList(
                listOf(
                    TodoEntry(
                        key = "todo-1",
                        content = "汇总三路对抗代理原始发现",
                        activeForm = "正在汇总三路对抗代理原始发现",
                        status = TodoStatus.Completed,
                    ),
                    TodoEntry(
                        key = "todo-2",
                        content = "复跑第 1、2 路探针核对输出",
                        activeForm = "正在复跑第 1、2 路探针核对输出",
                        status = TodoStatus.Completed,
                    ),
                    TodoEntry(
                        key = "todo-3",
                        content = "主会话逐条复跑核验发现",
                        activeForm = "主会话逐条复跑核验发现",
                        status = TodoStatus.InProgress,
                    ),
                    TodoEntry(
                        key = "todo-4",
                        content = "合并同源根因并输出终稿",
                        activeForm = "正在合并同源根因并输出终稿",
                        status = TodoStatus.Pending,
                    ),
                ),
            )
    }
}
