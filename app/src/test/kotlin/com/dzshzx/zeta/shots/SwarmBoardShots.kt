package com.dzshzx.zeta.shots

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmFailure
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmPlan
import com.dzshzx.zeta.core.conv.SwarmPlanGoal
import com.dzshzx.zeta.core.conv.SwarmPlanThread
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.tasks.AllConversations
import com.dzshzx.zeta.ui.tasks.BackgroundTasksScreen
import com.dzshzx.zeta.ui.tasks.SwarmBoardPage
import com.dzshzx.zeta.ui.tasks.SwarmTab
import org.junit.Test

/** 协同工作板（`/swarm`）看板截图：总览与成员页（含展开的已终止成员）、消息板页、多机不支持态、后台任务入口与聊天任务条。 */
class SwarmBoardShots : ShotTest() {
    private fun sampleBoard(): SwarmPage {
        val alpha =
            SwarmBoardMember(
                name = "alpha",
                role = "worker",
                roleText = "执行成员",
                model = "Gemini 4 Neon (High)",
                status = "working",
                statusText = "工作中",
                displayStatusText = "工作中",
                conversationId = "conv-alpha",
                steps = 8,
                activity = "正在运行命令：echo alpha-ok",
                activityKind = "tool",
                posts = 1,
                unread = 0,
            )
        val coordinator =
            SwarmBoardMember(
                name = "coordinator",
                role = "coordinator",
                roleText = "协调者",
                model = "Gemini 4 Neon (High)",
                status = "waiting",
                statusText = "等待",
                displayStatusText = "等待",
                conversationId = "conv-coord",
                steps = 20,
                posts = 2,
                unread = 0,
            )
        val beta =
            SwarmBoardMember(
                name = "beta",
                role = "worker",
                roleText = "执行成员",
                model = "Gemini 4 Neon (High)",
                status = "waiting",
                statusText = "等待",
                displayStatusText = "出错",
                conversationId = "conv-beta",
                steps = 6,
                posts = 1,
                unread = 1,
                failure = SwarmFailure(kind = "error", text = "exit status 1"),
                alertSeverity = "error",
            )
        val scout =
            SwarmBoardMember(
                name = "scout",
                role = "worker",
                roleText = "执行成员",
                model = "Gemini 4 Flash",
                status = "killed",
                statusText = "已终止",
                displayStatusText = "已终止",
                conversationId = "conv-scout",
                steps = 4,
                posts = 1,
                unread = 0,
                terminated = true,
            )
        return SwarmPage(
            watched = true,
            loaded = true,
            rev = 4,
            id = "sw-sample",
            title = "Sample Swarm",
            subtitle = "1 工作中 · 1 等待 · 1 出错 · 1 已终止 · 最新消息 21:53",
            backend = "local",
            head = 16,
            boardEpoch = 1,
            workingCount = 1,
            alertCount = 1,
            omitted = 12,
            total = 16,
            lastPostTime = "21:53:00",
            plan =
                SwarmPlan(
                    goal =
                        SwarmPlanGoal(
                            title = "Run Sample Swarm verification test",
                            line =
                                "Dispatch alpha and beta commands, confirm board posts, and clean up.",
                        ),
                    tasks =
                        mapOf(
                            "alpha" to "Run echo alpha-ok and report to coordinator",
                            "beta" to "Run echo beta-ok, reference #1, and report",
                        ),
                    threads =
                        listOf(
                            SwarmPlanThread(
                                id = "t1",
                                title = "Minimal echo verification",
                                tasks = listOf("alpha", "beta"),
                            ),
                        ),
                ),
            alerts =
                listOf(
                    SwarmAlertView(
                        id = "alert-beta",
                        kind = "error",
                        member = "beta",
                        conversationId = "conv-beta",
                        detail = "exit status 1",
                        text = "beta 最后一步执行出错（已停留 68 秒）",
                        severity = "error",
                    ),
                ),
            members = listOf(alpha, coordinator, beta, scout),
            activeMembers = listOf(alpha, coordinator, beta),
            terminatedMembers = listOf(scout),
            messages =
                listOf(
                    SwarmMessage(
                        seq = 13,
                        agent = "coordinator",
                        text =
                            "@alpha Run `echo alpha-ok` using `run_command`. Then use `post_message` to report with @coordinator [done] alpha-ok.",
                        time = "21:53:00",
                        shortTime = "21:53",
                        kind = "brief",
                        mentions = listOf("alpha"),
                        tokens =
                            listOf(
                                SwarmTextToken(SwarmTextToken.MENTION, "@alpha"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " Run "),
                                SwarmTextToken(SwarmTextToken.CODE, "echo alpha-ok"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " using "),
                                SwarmTextToken(SwarmTextToken.CODE, "run_command"),
                                SwarmTextToken(SwarmTextToken.PLAIN, ". Then use "),
                                SwarmTextToken(SwarmTextToken.CODE, "post_message"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " to report with "),
                                SwarmTextToken(SwarmTextToken.MENTION, "@coordinator"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " [done] alpha-ok."),
                            ),
                    ),
                    SwarmMessage(
                        seq = 14,
                        agent = "coordinator",
                        text = "@beta Run `echo beta-ok`, reference #13, and mention @coordinator.",
                        time = "21:53:00",
                        shortTime = "21:53",
                        kind = "brief",
                        mentions = listOf("beta"),
                        seqRefs = listOf(13),
                        tokens =
                            listOf(
                                SwarmTextToken(SwarmTextToken.MENTION, "@beta"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " Run "),
                                SwarmTextToken(SwarmTextToken.CODE, "echo beta-ok"),
                                SwarmTextToken(SwarmTextToken.PLAIN, ", reference "),
                                SwarmTextToken(SwarmTextToken.SEQ_REF, "#13", seq = 13),
                                SwarmTextToken(SwarmTextToken.PLAIN, ", and mention "),
                                SwarmTextToken(SwarmTextToken.MENTION, "@coordinator"),
                                SwarmTextToken(SwarmTextToken.PLAIN, "."),
                            ),
                    ),
                    SwarmMessage(
                        seq = 15,
                        agent = "alpha",
                        text = "@coordinator [done] alpha-ok",
                        time = "21:53:00",
                        shortTime = "21:53",
                        mentions = listOf("coordinator"),
                        tokens =
                            listOf(
                                SwarmTextToken(SwarmTextToken.MENTION, "@coordinator"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " [done] alpha-ok"),
                            ),
                    ),
                    SwarmMessage(
                        seq = 16,
                        agent = "beta",
                        text = "@coordinator [done] beta-ok (ref #13)",
                        time = "21:53:00",
                        shortTime = "21:53",
                        mentions = listOf("coordinator"),
                        seqRefs = listOf(13),
                        tokens =
                            listOf(
                                SwarmTextToken(SwarmTextToken.MENTION, "@coordinator"),
                                SwarmTextToken(SwarmTextToken.PLAIN, " [done] beta-ok (ref "),
                                SwarmTextToken(SwarmTextToken.SEQ_REF, "#13", seq = 13),
                                SwarmTextToken(SwarmTextToken.PLAIN, ")"),
                            ),
                    ),
                ),
        )
    }

    @Test
    fun overview() {
        shoot("swarm-overview") {
            SwarmBoardPage(board = sampleBoard(), onBack = {}, initialTab = SwarmTab.Overview)
        }
    }

    /** 点开名册底部的「已终止成员」：开关行的箭头朝下，下面列出已终止的成员。 */
    @Test
    fun terminatedOpen() {
        val toggle = Strings.swarmTerminatedGroup(1)
        shoot(
            "swarm-terminated-open",
            prepare = {
                scrollListTo(toggle)
                tap(toggle)
                scrollListTo("scout")
            },
        ) {
            SwarmBoardPage(board = sampleBoard(), onBack = {}, initialTab = SwarmTab.Overview)
        }
    }

    /** 名字很长的成员：成员行和帖子标题里名字自己省略，角色词、状态词、标签、序号和时间都留着。 */
    private fun longNameBoard(): SwarmPage {
        val long = "integration-regression-runner-for-the-android-client"
        val base = sampleBoard()
        val members =
            listOf(
                base.members[0].copy(name = long, conversationId = "conv-long"),
                base.members[1].copy(name = "coordinator-of-the-nightly-verification-swarm"),
            )
        return base.copy(
            subtitle = "1 工作中 · 1 等待 · 最新消息 22:04",
            alerts = emptyList(),
            plan = null,
            members = members,
            activeMembers = members,
            terminatedMembers = emptyList(),
            messages =
                listOf(
                    SwarmMessage(
                        seq = 21,
                        agent = "coordinator-of-the-nightly-verification-swarm",
                        text = "@$long Run the full regression suite.",
                        time = "21:58:00",
                        shortTime = "21:58",
                        kind = "brief",
                        channel = "release",
                        mentions = listOf(long),
                        tokens =
                            listOf(
                                SwarmTextToken(SwarmTextToken.MENTION, "@$long"),
                                SwarmTextToken(
                                    SwarmTextToken.PLAIN,
                                    " Run the full regression suite.",
                                ),
                            ),
                    ),
                    SwarmMessage(
                        seq = 22,
                        agent = long,
                        text = "[done] 312 passed",
                        time = "22:04:00",
                        shortTime = "22:04",
                        mentions = listOf("coordinator-of-the-nightly-verification-swarm"),
                    ),
                ),
        )
    }

    @Test
    fun longNamesOverview() {
        shoot("swarm-long-names-overview") {
            SwarmBoardPage(board = longNameBoard(), onBack = {}, initialTab = SwarmTab.Overview)
        }
    }

    @Test
    fun longNamesFeed() {
        shoot("swarm-long-names-feed") {
            SwarmBoardPage(board = longNameBoard(), onBack = {}, initialTab = SwarmTab.Feed)
        }
    }

    @Test
    fun feed() {
        shoot("swarm-feed") {
            SwarmBoardPage(board = sampleBoard(), onBack = {}, initialTab = SwarmTab.Feed)
        }
    }

    @Test
    fun remoteUnsupported() {
        val remote =
            SwarmPage(
                watched = true,
                loaded = true,
                rev = 1,
                title = "Cloud Swarm",
                backend = "remote-box",
                remoteUnsupported = true,
                remoteNotice = "这个协同工作板的成员在远端环境 remote-box 上，Zeta 暂时只能查看本机的协同工作板",
            )
        shoot("swarm-remote-unsupported") { SwarmBoardPage(board = remote, onBack = {}) }
    }

    private fun runtimeWithSwarm() =
        Fixtures.readyRuntime(app).apply {
            showChat(
                "验证协同工作板",
                listOf(
                    UserItem("u1", "/swarm 跑一下最小验证"),
                    AnswerItem("a1", "已经派出 alpha 与 beta，在协同工作板同步进展。", streaming = false),
                ),
            )
            conversations.current.core {
                it.copy(
                    process = true,
                    swarm =
                        SwarmState(
                            title = "Sample Swarm",
                            workingCount = 1,
                            alertCount = 1,
                            members =
                                listOf(
                                    SwarmMember(
                                        "alpha",
                                        "Gemini 4 Neon",
                                        "worker",
                                        "working",
                                        "conv-alpha",
                                    ),
                                    SwarmMember(
                                        "coordinator",
                                        "Gemini 4 Neon",
                                        "coordinator",
                                        "waiting",
                                        "conv-coord",
                                    ),
                                    SwarmMember(
                                        "beta",
                                        "Gemini 4 Neon",
                                        "worker",
                                        "waiting",
                                        "conv-beta",
                                    ),
                                ),
                        ),
                )
            }
        }

    @Test
    fun tasksEntry() {
        val runtime = runtimeWithSwarm()
        shoot("swarm-tasks-entry") {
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
    fun chatStrip() {
        val runtime = runtimeWithSwarm()
        shoot("swarm-chat-strip") {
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
