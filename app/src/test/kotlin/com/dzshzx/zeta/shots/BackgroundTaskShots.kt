package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskOutput
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.shots.Fixtures.force
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.pane.SessionPane
import com.dzshzx.zeta.ui.tasks.AllConversations
import com.dzshzx.zeta.ui.tasks.BackgroundTasksScreen
import org.junit.Test
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 后台任务：聊天页的任务条、侧栏入口、全部对话的面板、一个任务的详情。 */
class BackgroundTaskShots : ShotTest() {
    private val now = ShotNow

    /** 当前对话：一个在跑的后台命令、一个在跑的子代理、一个跑完的命令；另有一个在后台跑着监视器的对话。 */
    private fun runtimeWithTasks(): ZetaRuntime {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "给设置页加后台任务面板",
            listOf(
                UserItem("u1", "跑一遍单元测试，同时让子代理看看面板的排版"),
                AnswerItem("a1", "测试和审查都放到后台了，跑完我来汇总。", streaming = false),
            ),
        )
        val current = runtime.conversations.current
        // 对话的 Claude Code 进程在跑（后台任务跑在它里面），任务停得了
        current.core {
            it.copy(
                process = true,
                tasks =
                    listOf(
                        BackgroundTask(
                            "b3",
                            "local_bash",
                            TaskKind.Command,
                            "同步远端",
                            "git fetch -q origin && git status -sb",
                            null,
                            "t3",
                            startedAt = now - 9 * 60_000,
                            endedAt = now - 9 * 60_000 + 4_000,
                            state = TaskState.Completed,
                            summary = "Background command \"同步远端\" completed (exit code 0)",
                        ),
                        BackgroundTask(
                            "b1",
                            "local_bash",
                            TaskKind.Command,
                            "跑单元测试",
                            "tools/gradle :app:testDebugUnitTest --tests 'com.dzshzx.zeta.core.*'",
                            null,
                            "t1",
                            startedAt = now - 125_000,
                        ),
                        BackgroundTask(
                            "a2",
                            "local_agent",
                            TaskKind.Agent,
                            "审查面板排版",
                            LongPrompt,
                            "general-purpose",
                            "t2",
                            startedAt = now - 48_000,
                            progress = "Reading BackgroundTasksScreen.kt",
                            toolUses = 4,
                        ),
                    ),
            )
        }
        current.tasks.force(
            "outputs",
            mapOf(
                "b1" to
                    TaskOutput(
                        "> Task :app:compileDebugKotlin\n> Task :app:testDebugUnitTest\n\nTaskBoardTest > backgroundCommandStartsAndIsStopped PASSED\n" +
                            "TaskBoardTest > subagentProgressAndReport PASSED\nHostTasksTest > runningTasksAreReplayedWithTheirCallAndStartTime PASSED\n",
                        totalBytes = 12_640,
                        truncated = true,
                    ),
            ),
        )

        val other = Conversation(runtime.conversations, "/workspace/claude", "s-other", "盯着构建日志")
        other.core {
            it.copy(
                tasks =
                    listOf(
                        BackgroundTask(
                            "bm1",
                            "local_bash",
                            TaskKind.Monitor,
                            "构建出错时提醒",
                            "tail -f build.log | grep --line-buffered ERROR",
                            null,
                            "m1",
                            startedAt = now - 21 * 60_000,
                        ),
                    ),
            )
        }
        runtime.conversations.park(other)
        return runtime
    }

    @Test
    fun panel() {
        val runtime = runtimeWithTasks()
        shoot("tasks-all") {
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
    fun detail() {
        val runtime = runtimeWithTasks()
        shoot("tasks-detail", prepare = { onNodeWithText("跑单元测试").performClick() }) {
            ProvideAppModules(runtime) {
                BackgroundTasksScreen(
                    scope = runtime.conversations.current.key,
                    onBack = {},
                    onOpenConversation = {},
                )
            }
        }
    }

    /** 后台对话的进程已经不在（监视器还记着在跑）：停止那一行变灰，下面写原因。 */
    @Test
    fun detailProcessGone() {
        val runtime = runtimeWithTasks()
        shoot("tasks-detail-process-gone", prepare = { onNodeWithText("构建出错时提醒").performClick() }) {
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
    fun agentDetail() {
        val runtime = runtimeWithTasks()
        shoot("tasks-agent", prepare = { onNodeWithText("审查面板排版").performClick() }) {
            ProvideAppModules(runtime) {
                BackgroundTasksScreen(
                    scope = runtime.conversations.current.key,
                    onBack = {},
                    onOpenConversation = {},
                )
            }
        }
    }

    @Test
    fun chatStrip() {
        val runtime = runtimeWithTasks()
        shoot("tasks-chat-strip") {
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
    fun paneEntry() {
        val runtime = runtimeWithTasks()
        shoot("tasks-pane-entry") {
            ProvideAppModules(runtime) {
                // 侧栏右边露出的是页面：铺上页面底色，深色下不露出白底
                Box(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                    SessionPane(
                        width = 330.dp,
                        sessions = emptyList(),
                        currentSessionId = null,
                        revealed = true,
                        statusOf = { null },
                        onNewChat = {},
                        onOpen = {},
                        onDelete = {},
                        onRename = { _, _ -> },
                        onArchive = { _, _ -> },
                        onOpenSettings = {},
                        onOpenBackgroundTasks = {},
                    )
                }
            }
        }
    }
}
