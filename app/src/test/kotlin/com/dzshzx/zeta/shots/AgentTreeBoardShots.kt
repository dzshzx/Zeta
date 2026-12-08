package com.dzshzx.zeta.shots

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.AgentTreeAlert
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.AgentTreeFailure
import com.dzshzx.zeta.core.conv.AgentTreeFilterChoice
import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.core.conv.BoostRound
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.tasks.AgentTreeBoardPage
import com.dzshzx.zeta.ui.tasks.AgentTreeTab
import com.dzshzx.zeta.ui.tasks.AllConversations
import com.dzshzx.zeta.ui.tasks.BackgroundTasksScreen
import com.dzshzx.zeta.ui.tasks.agentMessageKey
import org.junit.Test

/** 多代理执行树与 `/boost` 看板截图：多来源共存聊天条、后台任务总览页、总览与阶段页签、汇报与交接页签。 */
class AgentTreeBoardShots : ShotTest() {
    private fun sampleBoard(): AgentTreePage {
        val coordinator =
            AgentTreeNode(
                id = "node-coord",
                depth = 1,
                typeName = "DeepCoder",
                role = "DeepCoder 协调调度",
                label = "修复增量同步并发竞态",
                model = "gemini-3-pro",
                modelName = "Gemini 3 Pro",
                status = "running",
                statusText = "运行中",
                displayStatusText = "运行中",
                stageKind = "coordinator",
                stageLabel = "协调调度",
                displayTitle = "DeepCoder 协调调度",
                detailText = "正在复核第 2 轮测试回归结果并汇总改动",
                metaLine = "Gemini 3 Pro · 14 步 · 2 分 22 秒",
                steps = 14,
                activity = "正在复核第 2 轮测试回归结果并汇总改动",
                durationMs = 142_000L,
            )
        val round1L0 =
            AgentTreeNode(
                id = "node-r1-l0",
                parentId = "node-coord",
                depth = 2,
                typeName = "DeepCoderWorkerL0",
                role = "Layer 0 Coding Worker",
                model = "gemini-3-pro",
                modelName = "Gemini 3 Pro",
                status = "completed",
                statusText = "已完成",
                displayStatusText = "已完成",
                stageKind = "l0",
                stageLabel = "初版实现",
                displayTitle = "Layer 0 Coding Worker",
                detailText = "完成缓存锁拆分与目录 mtime 剪枝，单测 18/18 通过",
                metaLine = "Gemini 3 Pro · 22 步 · 1 分 8 秒",
                steps = 22,
                summary = "完成缓存锁拆分与目录 mtime 剪枝，单测 18/18 通过",
                durationMs = 68_000L,
            )
        val round1Improve =
            AgentTreeNode(
                id = "node-r1-imp",
                parentId = "node-coord",
                depth = 2,
                typeName = "DeepCoderImprovementWorker",
                role = "Improvement Worker",
                model = "gemini-3-pro",
                modelName = "Gemini 3 Pro",
                status = "failed",
                statusText = "出错",
                displayStatusText = "出错",
                stageKind = "improve",
                stageLabel = "复核改进",
                displayTitle = "Improvement Worker",
                detailText = "竞态测试失败（exit status 1），建议第 2 轮修正锁序",
                metaLine = "Gemini 3 Pro · 9 步 · 34 秒",
                steps = 9,
                summary = "竞态测试失败（exit status 1），建议第 2 轮修正锁序",
                failure = AgentTreeFailure(kind = "error", text = "exit status 1"),
                alertSeverity = "error",
                durationMs = 34_000L,
            )
        val round2L0 =
            AgentTreeNode(
                id = "node-r2-l0",
                parentId = "node-coord",
                depth = 2,
                typeName = "DeepCoderWorkerL0",
                role = "Layer 0 Coding Worker",
                model = "gemini-3-pro",
                modelName = "Gemini 3 Pro",
                status = "running",
                statusText = "运行中",
                displayStatusText = "运行中",
                stageKind = "l0",
                stageLabel = "初版实现",
                displayTitle = "Layer 0 Coding Worker",
                detailText = "正在运行 go test -race ./helper/agystore",
                metaLine = "Gemini 3 Pro · 7 步 · 26 秒",
                steps = 7,
                activity = "正在运行 go test -race ./helper/agystore",
                durationMs = 26_000L,
            )
        val msgDelegate =
            AgentTreeMessage(
                id = "m-1",
                nodeId = "node-r1-l0",
                fromId = "node-coord",
                fromLabel = "DeepCoder",
                toId = "node-r1-l0",
                toLabel = "初版实现 #1",
                kind = "delegate",
                kindText = "委派",
                preview = "拆分 agystore 叶子锁，为目录枚举增加 mtime 剪枝并补齐竞态单测。",
                shortTime = "21:34",
                time = "21:34:10",
            )
        val msgTruncatedReport =
            AgentTreeMessage(
                id = "m-2",
                nodeId = "node-coord",
                fromId = "node-r1-l0",
                fromLabel = "初版实现 #1",
                toId = "node-coord",
                toLabel = "DeepCoder",
                kind = "report",
                kindText = "汇报",
                preview = "已完成缓存底座重构：1) 磁盘 I/O 与内存锁分离；2) messages 改为增量摘要……",
                truncated = true,
                shortTime = "21:36",
                time = "21:36:18",
            )
        val msgExpandedReview =
            AgentTreeMessage(
                id = "m-3",
                nodeId = "node-coord",
                fromId = "node-r1-imp",
                fromLabel = "复核改进",
                toId = "node-coord",
                toLabel = "DeepCoder",
                kind = "report",
                kindText = "汇报",
                title = "第 1 轮复核报告",
                preview = "复核发现 1 处潜在锁序冲突……",
                truncated = true,
                shortTime = "21:37",
                time = "21:37:42",
            )
        val msgError =
            AgentTreeMessage(
                id = "m-4",
                nodeId = "node-coord",
                fromId = "system",
                fromLabel = "系统",
                toId = "node-r1-imp",
                toLabel = "复核改进",
                kind = "error",
                kindText = "报错",
                preview = "执行 go test -race 返回 exit status 1，已触发第 2 轮修复。",
                shortTime = "21:38",
                time = "21:38:05",
            )
        return AgentTreePage(
            watched = true,
            loaded = true,
            rev = 5,
            sessionId = "sess-boost-1",
            mode = "boost",
            boostKind = "coding",
            title = "深度编码",
            subtitle = "2 运行中 · 1 出错 · 1 已完成",
            totalNodes = 4,
            activeCount = 2,
            alertCount = 1,
            totalMessages = 4,
            filterChoices =
                listOf(
                    AgentTreeFilterChoice("node-coord", "协调调度"),
                    AgentTreeFilterChoice("node-r1-l0", "初版实现 #1"),
                    AgentTreeFilterChoice("node-r1-imp", "复核改进"),
                    AgentTreeFilterChoice("node-r2-l0", "初版实现 #2"),
                ),
            nodes = listOf(coordinator, round1L0, round1Improve, round2L0),
            pipelines =
                listOf(
                    BoostPipeline(
                        kind = "coding",
                        title = "深度编码",
                        coordinator = coordinator,
                        rounds =
                            listOf(
                                BoostRound(
                                    index = 1,
                                    label = "第 1 轮",
                                    stages = listOf(round1L0, round1Improve),
                                ),
                                BoostRound(
                                    index = 2,
                                    label = "第 2 轮",
                                    stages = listOf(round2L0),
                                ),
                            ),
                    ),
                ),
            messages = listOf(msgDelegate, msgTruncatedReport, msgExpandedReview, msgError),
            alerts =
                listOf(
                    AgentTreeAlert(
                        id = "alert-r1-imp",
                        kind = "error",
                        nodeId = "node-r1-imp",
                        label = "Improvement Worker",
                        detail = "exit status 1",
                        text = "Improvement Worker 执行出错（exit status 1）",
                        severity = "error",
                    ),
                ),
        )
    }

    private fun runtimeCoexist() =
        Fixtures.readyRuntime(app).apply {
            showChat(
                "并发缓存重构与联调",
                listOf(
                    UserItem("u1", "/boost 修复 agystore 缓存竞态，同时在协同工作板同步回归进度"),
                    AnswerItem(
                        "a1",
                        "已启动深度编码流水线（第 2 轮验证中），协同工作板成员 alpha 正在跑集成检查，后台构建命令同步执行中。",
                        streaming = false,
                    ),
                ),
            )
            conversations.current.core {
                it.copy(
                    harness = Harnesses.AGY,
                    process = true,
                    activeTasks = 3,
                    tasks =
                        listOf(
                            BackgroundTask(
                                id = "node-coord",
                                type = "local_agent",
                                kind = TaskKind.Agent,
                                description = "DeepCoder 协调调度",
                                command = null,
                                agentType = "DeepCoder",
                                toolUseId = "node-coord",
                                startedAt = ShotNow - 142_000L,
                                state = TaskState.Running,
                                progress = "正在运行 go test -race",
                            ),
                            BackgroundTask(
                                id = "cmd-build-1",
                                type = "bash",
                                kind = TaskKind.Command,
                                description = "执行全仓检查与单元测试",
                                command = "go test -race ./helper/agystore/... ./hub/mobile/...",
                                agentType = null,
                                toolUseId = null,
                                startedAt = ShotNow - 48_000L,
                                state = TaskState.Running,
                                progress = "hub/mobile 测试通过，正在检查 app",
                            ),
                            BackgroundTask(
                                id = "cmd-lint-0",
                                type = "bash",
                                kind = TaskKind.Command,
                                description = "生成本地化文案表",
                                command = "tools/gradle :app:catalogResources",
                                agentType = null,
                                toolUseId = null,
                                startedAt = ShotNow - 180_000L,
                                endedAt = ShotNow - 162_000L,
                                state = TaskState.Completed,
                            ),
                        ),
                    swarm =
                        SwarmState(
                            title = "Release Verify Swarm",
                            workingCount = 1,
                            alertCount = 0,
                            members =
                                listOf(
                                    SwarmMember(
                                        name = "alpha",
                                        model = "gemini-3-pro",
                                        modelName = "Gemini 3 Pro",
                                        role = "worker",
                                        status = "working",
                                        conversationId = "conv-alpha",
                                    ),
                                    SwarmMember(
                                        name = "coordinator",
                                        model = "gemini-3-pro",
                                        modelName = "Gemini 3 Pro",
                                        role = "coordinator",
                                        status = "waiting",
                                        conversationId = "conv-coord",
                                    ),
                                ),
                        ),
                    agentTree =
                        ChatAgentTree(
                            mode = "boost",
                            boostKind = "coding",
                            title = "深度编码",
                            hasNonSwarm = true,
                            totalNodes = 4,
                            activeCount = 2,
                            alertCount = 1,
                            activeLabel = "初版实现",
                            activeAction = "正在运行 go test -race",
                            roots =
                                listOf(
                                    ChatAgentTreeRoot(
                                        id = "node-coord",
                                        typeName = "DeepCoder",
                                        role = "DeepCoder 协调调度",
                                        status = "running",
                                        statusText = "运行中",
                                        stageKind = "coordinator",
                                    ),
                                ),
                            entry =
                                AgentTreeEntrySummary(
                                    title = "深度编码",
                                    primaryRootTitle = "DeepCoder 协调调度",
                                    nodeCount = 4,
                                    running = true,
                                    activeCount = 2,
                                    alertCount = 1,
                                    activeDetail = "初版实现 · 正在运行 go test -race",
                                    idleDetail = "DeepCoder 协调调度",
                                    stripHeadline = "深度编码 · 2 项运行中",
                                    stripDetail = "初版实现 · 正在运行 go test -race · 1 条告警",
                                    stripTone = "warning",
                                    entrySummary = "共 4 个节点 · 初版实现 · 正在运行 go test -race",
                                    entryEndText = "1 条告警",
                                    entryEndTone = "warning",
                                ),
                        ),
                )
            }
        }

    @Test
    fun agentTreeChatCoexist() {
        val runtime = runtimeCoexist()
        shoot("agent-tree-chat-coexist") {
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
    fun agentTreeTasksHub() {
        val runtime = runtimeCoexist()
        shoot("agent-tree-tasks-hub") {
            ProvideAppModules(runtime) {
                BackgroundTasksScreen(
                    scope = AllConversations,
                    onBack = {},
                    onOpenConversation = {},
                )
            }
        }
    }

    @Test
    fun agentTreeBoardOverview() {
        shoot("agent-tree-board-overview") {
            AgentTreeBoardPage(
                board = sampleBoard(),
                onBack = {},
                initialTab = AgentTreeTab.Overview,
            )
        }
    }

    @Test
    fun agentTreeBoardMessages() {
        val board = sampleBoard()
        val expandedMsg = board.messages[2]
        val expandedMap =
            mapOf(
                agentMessageKey(expandedMsg) to
                    AgentTreeMessageContent(
                        id = expandedMsg.id,
                        nodeId = expandedMsg.nodeId,
                        fromId = expandedMsg.fromId,
                        fromLabel = expandedMsg.fromLabel,
                        toId = expandedMsg.toId,
                        toLabel = expandedMsg.toLabel,
                        title = expandedMsg.title,
                        content =
                            "1. 竞态检查：并发调用 ReadTree 与 Forget 时存在锁序风险，建议先拷贝快照再释放锁。\n" +
                                "2. 回归建议：补入 t.Cleanup 关闭临时句柄，第 2 轮验证通过即可合并。",
                        time = expandedMsg.time,
                    ),
            )
        shoot("agent-tree-board-messages") {
            AgentTreeBoardPage(
                board = board,
                onBack = {},
                initialTab = AgentTreeTab.Messages,
                initialFollowingLatest = false,
                initialExpandedMessages = expandedMap,
            )
        }
    }
}
