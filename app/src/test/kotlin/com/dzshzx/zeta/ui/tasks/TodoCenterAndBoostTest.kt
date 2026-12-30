package com.dzshzx.zeta.ui.tasks

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.ActiveChatCounts
import com.dzshzx.zeta.core.ActiveChatItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.core.conv.BoostRound
import com.dzshzx.zeta.core.hub.HubSessionPatch
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TodoCenterAndBoostTest : ComposeUiTest() {
    @Test
    fun todoCenterPinsApprovalsShowsSwarmAlertsAndUnreadSummaryAcrossAgents() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("当前对话", listOf(UserItem("u1", "开始")))
        val activeItems =
            listOf(
                ActiveChatItem(
                    backend = "local",
                    id = "s-codex-approve",
                    title = "Codex 重构鉴权",
                    harness = Harnesses.CODEX,
                    activity = SessionStatus.Activity.Waiting,
                    pendingCount = 2,
                    pendingSummary = "运行单元测试",
                ),
                ActiveChatItem(
                    backend = "local",
                    id = "s-agy-swarm",
                    title = "Antigravity 协同排障",
                    harness = Harnesses.AGY,
                    activity = SessionStatus.Activity.Background,
                    swarmAlertKind = "stuck",
                    swarmAlertDetail = "alpha 停滞 9m",
                ),
                ActiveChatItem(
                    backend = "local",
                    id = "s-agy-done",
                    title = "接口联调收尾",
                    harness = Harnesses.AGY,
                    unread = true,
                    unreadOutcome = "completed",
                    unreadPreview = "全部 12 项回归用例已通过",
                ),
                ActiveChatItem(
                    backend = "local",
                    id = "s-codex-fail",
                    title = "数据库迁移脚本",
                    harness = Harnesses.CODEX,
                    unread = true,
                    unreadOutcome = "failed",
                    unreadPreview = "SQL 语法校验失败",
                ),
            )
        val counts =
            ActiveChatCounts(
                waiting = 1,
                swarmAlerts = 1,
                unreadDone = 1,
                unreadFailed = 1,
            )
        compose.runOnUiThread {
            runtime.sessionList.applyHubPatch(
                HubSessionPatch(
                    full = true,
                    sideUpdated = true,
                    activeChats = activeItems,
                    activeChatCounts = counts,
                ),
            )
        }

        val opened = mutableListOf<String>()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackgroundTasksScreen(
                        scope = AllConversations,
                        onBack = {},
                        onOpenConversation = { opened += it },
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("Codex 重构鉴权").assertIsDisplayed()
        compose.onNodeWithText("运行单元测试", substring = true).assertIsDisplayed()
        compose.onNodeWithText("Antigravity 协同排障").assertIsDisplayed()
        compose.onNodeWithText("alpha 停滞 9m", substring = true).assertIsDisplayed()
        compose.onNodeWithText("接口联调收尾").assertIsDisplayed()
        compose.onNodeWithText("全部 12 项回归用例已通过", substring = true).assertIsDisplayed()
        compose.onNodeWithText("数据库迁移脚本").assertIsDisplayed()
        compose.onNodeWithText("SQL 语法校验失败", substring = true).assertIsDisplayed()

        // 待审批置顶在协同提醒和未读完工之前
        val approveTop = compose.onNodeWithText("Codex 重构鉴权").getUnclippedBoundsInRoot().top
        val swarmTop = compose.onNodeWithText("Antigravity 协同排障").getUnclippedBoundsInRoot().top
        val unreadTop = compose.onNodeWithText("接口联调收尾").getUnclippedBoundsInRoot().top
        assertTrue(approveTop < swarmTop && swarmTop < unreadTop)

        // 点击未读行主体仅打开对话，不提前清未读（避免离线打开时误消未读）
        compose.onNodeWithText("接口联调收尾").performClick()
        compose.waitForIdle()
        assertEquals(listOf("s-agy-done"), opened)
        assertTrue(runtime.sessionList.activeChats.any { it.id == "s-agy-done" })

        // 点击显式「标已读」勾号按钮才乐观清除该未读项
        compose.onAllNodesWithContentDescription(Strings.todoCenterMarkRead())[0].performClick()
        compose.waitForIdle()
        assertTrue(runtime.sessionList.activeChats.none { it.id == "s-agy-done" })
        assertTrue(runtime.sessionList.activeChats.any { it.id == "s-codex-fail" })
    }

    @Test
    fun boostBoardDisplaysInlineApprovalsRoundTokensAndCodingBadge() {
        val runtime = Fixtures.readyRuntime(app)
        val coord =
            AgentTreeNode(
                id = "coord-1",
                depth = 0,
                displayTitle = "DeepCoder",
                displayStatusText = "运行中",
                tokens = 12_500,
                tokensText = "12.5K Token",
                branchActive = true,
            )
        val stage =
            AgentTreeNode(
                id = "stage-1",
                parentId = "coord-1",
                depth = 1,
                displayTitle = "实现阶段",
                ongoing = true,
                displayStatusText = "运行中",
                tokens = 60_000,
                tokensText = "60K Token",
                branchActive = true,
            )
        val board =
            AgentTreePage(
                loaded = true,
                mode = "boost",
                boostKind = "coding",
                title = "深度编码",
                subtitle = "编码进行中",
                pipelines =
                    listOf(
                        BoostPipeline(
                            kind = "coding",
                            title = "编码流水线",
                            coordinator = coord,
                            tokens = 72_500,
                            tokensText = "72.5K Token",
                            rounds =
                                listOf(
                                    BoostRound(
                                        index = 1,
                                        label = "第 1 轮",
                                        tokens = 60_000,
                                        tokensText = "60K Token",
                                        stages = listOf(stage),
                                    ),
                                ),
                        ),
                    ),
                nodes = listOf(coord, stage),
            )
        val prompt =
            PermissionRequest(
                requestId = "req-boost-1",
                toolName = "Bash",
                input = JsonObject(emptyMap()),
                agentId = "stage-1",
                agentLabel = "实现阶段",
                notice = "允许运行 go test ./...",
            )

        var replied: Pair<String, PermissionReply>? = null
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AgentTreeBoardPage(
                        board = board,
                        onBack = {},
                        prompts = listOf(prompt),
                        onReplyPrompt = { req, reply -> replied = req.requestId to reply },
                    )
                }
            }
        }
        compose.waitForIdle()

        // 验证 /boost 编码徽章、轮次 Token 标题与内联审批卡片
        compose.onNodeWithText(Strings.agentTreeBoostCodingBadge()).assertIsDisplayed()
        compose.onNodeWithText("第 1 轮 · 60K Token").assertIsDisplayed()
        compose.onNodeWithText("允许运行 go test ./...", substring = true).assertIsDisplayed()

        // 点击内联「允许」直接触发审批回传
        compose.onNodeWithText(Strings.composerAllow()).performClick()
        compose.waitForIdle()
        assertEquals("req-boost-1" to PermissionReply.Allow, replied)
    }
}
