package com.dzshzx.zeta.shots

import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentMeta
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.SubagentOwner
import com.dzshzx.zeta.ui.chat.SubagentPage
import com.dzshzx.zeta.ui.chat.SubagentTask
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Test

/** 子代理：聊天里发起它的那一步（点了进查看页），查看页本身在核心给的各个 state 下的样子。 */
class SubagentShots : ShotTest() {
    /** 设备的模型清单：概要里的模型照它说显示名。 */
    private val models =
        HubModelChoices(
            HubModelChoices.SOURCE_HARNESS,
            listOf(HubModelChoice("opus", "Opus", id = "claude-opus-5-5", idName = "Opus 5.5")),
        )

    private val call =
        ToolStep(
            "toolu_A",
            "Agent",
            buildJsonObject {
                put("description", "审查面板排版")
                put("prompt", "看看后台任务面板的排版，列出不对齐和文字溢出的地方。只读代码，不要改。")
                put("subagent_type", "general-purpose")
            },
            ToolStatus.Success,
            "Async agent launched successfully.",
            subagent = true,
            look = ToolLook("agent", "子代理：审查面板排版"),
        )

    private fun step(id: String, name: String, look: ToolLook, input: String, result: String?) =
        ToolStep(
            id,
            name,
            Json.parseToJsonElement(input).jsonObject,
            if (result == null) ToolStatus.Running else ToolStatus.Success,
            result,
            look = look,
        )

    /** 照核心推来的 conv.subagent 摆一份：先说一句，读文件、搜索、跑命令；不在跑时命令跑完了，完成时交回报告。 */
    private fun log(state: SubagentState): ConvSubagent {
        val done = state != SubagentState.Running
        val steps =
            listOf(
                step(
                    "s1",
                    "Read",
                    ToolLook("file", "读取 BackgroundTasksScreen.kt"),
                    """{"file_path":"/workspace/claude/zeta/app/src/main/kotlin/com/dzshzx/zeta/ui/tasks/BackgroundTasksScreen.kt"}""",
                    "（文件内容）",
                ),
                step(
                    "s2",
                    "Grep",
                    ToolLook("search", "搜索 maxLines"),
                    """{"pattern":"maxLines","path":"app/src/main/kotlin/com/dzshzx/zeta/ui/tasks"}""",
                    "BackgroundTasksScreen.kt:330: maxLines = 1",
                ),
                step(
                    "s3",
                    "Bash",
                    ToolLook("terminal", "重画后台任务面板的截图"),
                    """{"command":"tools/shots BackgroundTask","description":"重画后台任务面板的截图"}""",
                    if (done) "BUILD SUCCESSFUL in 41s" else null,
                ),
            )
        val items = buildList {
            add(AnswerItem("m1", "先读面板的代码，再对着截图看。", streaming = false))
            add(WorkItem("w-s1", steps))
            if (state == SubagentState.Completed)
                add(
                    AnswerItem(
                        "m4",
                        "**两处问题**\n\n1. 任务条第二行在长命令时没有截断到一行。\n2. 详情页「工具调用」的值和标题没有对齐。",
                        streaming = false,
                    ),
                )
        }
        return ConvSubagent(
            toolUseId = "toolu_A",
            meta =
                SubagentMeta(
                    agentId = "a1",
                    agentType = "general-purpose",
                    description = "审查面板排版",
                    model = "claude-opus-5-5",
                    effort = "high",
                    finished = state == SubagentState.Completed,
                    stopped = state == SubagentState.Stopped,
                    background = true,
                ),
            state = state,
            prompt = LongPrompt,
            toolUses = 3,
            file = "/home/u/.claude/projects/p/s/subagents/agent-a1.jsonl",
            items = items,
        )
    }

    /** 记录还没读到时：核心先用发起它的那次 Agent 调用的说明、类型和指令填上（agent_id 为空），一步都没有。 */
    private fun unread(state: SubagentState, failure: String? = null) =
        ConvSubagent(
            toolUseId = "toolu_A",
            meta =
                SubagentMeta(agentId = "", agentType = "general-purpose", description = "审查面板排版"),
            state = state,
            prompt = "看看后台任务面板的排版，列出不对齐和文字溢出的地方。只读代码，不要改。",
            failure = failure,
        )

    @Test
    fun running() {
        val log = log(SubagentState.Running)
        shoot("subagent-running") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    /** 它在后台任务清单里、从后台任务面板进来：概要里另有用时、所属对话，在跑时最后是停止。 */
    @Test
    fun runningTask() {
        val log = log(SubagentState.Running)
        val task =
            BackgroundTask(
                "a2",
                "local_agent",
                TaskKind.Agent,
                "审查面板排版",
                null,
                "general-purpose",
                "toolu_A",
                startedAt = ShotNow - 48_000,
            )
        shoot("subagent-running-task") {
            SubagentPage(
                log,
                onBack = {},
                modelName = models::idName,
                task = SubagentTask(task, canStop = true, onStop = {}),
                owner = SubagentOwner("给设置页加后台任务面板") {},
            )
        }
    }

    @Test
    fun finished() {
        val log = log(SubagentState.Completed)
        shoot("subagent-done") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    @Test
    fun failed() {
        val log = log(SubagentState.Failed)
        shoot("subagent-failed") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    @Test
    fun stopped() {
        val log = log(SubagentState.Stopped)
        shoot("subagent-stopped") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    /** 不在跑又不知道结局：进程没等它做完就没了。 */
    @Test
    fun unfinished() {
        val log = log(SubagentState.Unfinished)
        shoot("subagent-unfinished") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    /** 协同工作板的成员等着被唤醒：状态照看板说「等待」，指令是消息板上交给它的那一帖。 */
    @Test
    fun swarmMemberWaiting() {
        val log =
            log(SubagentState.Waiting)
                .copy(
                    meta =
                        SubagentMeta(agentId = "m1", agentType = "worker", description = "alpha"),
                    prompt = "给看板加一个按成员筛选帖子的入口，做完在消息板上 @coordinator 报告。",
                    swarmStatusText = "等待",
                )
        shoot("subagent-swarm-waiting") {
            SubagentPage(log, onBack = {}, modelName = models::idName)
        }
    }

    @Test
    fun loading() {
        val log = unread(SubagentState.Loading)
        shoot("subagent-loading") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    /** 读失败：状态说读取失败（出错色），步骤处是出错行：一句说明、核心给的原因原文和重试。 */
    @Test
    fun readFailed() {
        val log =
            unread(
                SubagentState.ReadFailed,
                failure = "open agent-a1.jsonl: permission denied",
            )
        shoot("subagent-read-failed") { SubagentPage(log, onBack = {}, onRetry = {}) }
    }

    @Test
    fun missing() {
        val log = unread(SubagentState.Missing)
        shoot("subagent-missing") { SubagentPage(log, onBack = {}, modelName = models::idName) }
    }

    /** 聊天里发起子代理的那一步：右边是进入的箭头，不在原地展开。 */
    @Test
    fun chatStep() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "审查后台任务面板",
            listOf(
                UserItem("u1", "让子代理看看后台任务面板的排版"),
                WorkItem(
                    "w1",
                    listOf(
                        ToolStep(
                            "s0",
                            "Bash",
                            buildJsonObject {
                                put("command", "git status -sb")
                                put("description", "看看工作区")
                            },
                            ToolStatus.Success,
                            "## task/x",
                            look = ToolLook("terminal", "看看工作区"),
                        ),
                        call,
                    ),
                ),
                AnswerItem("a1", "已经交给子代理在后台看，结果出来我再汇总。", streaming = false),
            ),
        )
        shoot(
            "subagent-chat-step",
            prepare = { onNodeWithText(Strings.chatStepsDone(2)).performClick() },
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
}

/** 几十行的指令只露前几行：查看页默认收起，点「展开」看全。 */
internal val LongPrompt =
    listOf(
            "看看后台任务面板的排版，列出不对齐和文字溢出的地方。只读代码，不要改。",
            "1. 先读 BackgroundTasksScreen.kt，弄清每一行由哪个零件画。",
            "2. 对照截图，记下标题、数值、行尾图标没对齐的地方。",
            "3. 英文界面下再看一遍，找出被截断或挤到第二行的文字。",
            "4. 窄屏（360dp）下再看一遍。",
            "5. 每一处写清文件、行号和看到的现象。",
            "6. 最后按严重程度排个序，最多列十条。",
        )
        .joinToString("\n")
