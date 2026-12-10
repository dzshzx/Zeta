package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 排队条 3 态权限与可点性，以及折叠态工作组思考 1 行动态预览的 Robolectric 行为验证。 */
class QueueStripAndThinkingPreviewTest : ComposeUiTest() {
    @Test
    fun nonCancellableSingleItemHidesDeleteAndDisablesRecall() {
        var steers = 0
        var recalls = 0
        var removes = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q1",
                                    text = "已注入队列的追问",
                                    waitMode = "after_step",
                                    canCancel = false,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待当前步骤完成后发送" },
                        onSteer = { steers++ },
                        onRecall = { recalls++ },
                        onRemove = { removes++ },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("已注入队列的追问").assertHasNoClickAction()
        compose.onNodeWithText("等待当前步骤完成后发送").assertExists()
        compose.onNodeWithContentDescription(Strings.chatRemoveQueued()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.chatSteerNow()).performClick()
        assertEquals(1, steers)
        assertEquals(0, recalls)
        assertEquals(0, removes)
    }

    @Test
    fun expandedMixedQueueSeparatesCancellableAndNonCancellableRows() {
        val recalled = mutableListOf<String>()
        val removed = mutableListOf<String>()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q1",
                                    text = "不可撤回的第一条",
                                    waitMode = "after_step",
                                    canCancel = false,
                                ),
                                ConvMessage(
                                    uuid = "q2",
                                    text = "可撤回的第二条",
                                    waitMode = "after_turn",
                                    canCancel = true,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待整轮回复完成后发送" },
                        onSteer = {},
                        onRecall = { recalled += it.uuid },
                        onRemove = { removed += it.uuid },
                    )
                }
            }
        }
        compose.waitForIdle()
        // 折叠态首条不可撤回：预览无点击、× 隐藏、waitNote 展示
        compose.onNodeWithText("不可撤回的第一条").assertHasNoClickAction()
        compose.onNodeWithText("等待整轮回复完成后发送").assertExists()
        compose.onNodeWithContentDescription(Strings.chatRemoveQueued()).assertDoesNotExist()

        // 展开多条队列
        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        advanceUi(400)
        // 第 1 行不可撤回：行不可点且仅第 2 行有删除键
        compose.onNodeWithText("不可撤回的第一条").assertHasNoClickAction()
        compose.onNodeWithText("可撤回的第二条").performClick()
        assertEquals(listOf("q2"), recalled)

        compose.onNodeWithContentDescription(Strings.chatRemoveQueued()).performClick()
        assertEquals(listOf("q2"), removed)
    }

    @Test
    fun steeringHidesWaitNoteAndBoltButton() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q1",
                                    text = "正在打断中的消息",
                                    waitMode = "after_turn",
                                    canCancel = true,
                                ),
                            ),
                        steering = true,
                        waitNote = { "等待整轮回复完成后发送" },
                        onSteer = {},
                        onRecall = {},
                        onRemove = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatSteering()).assertExists()
        compose.onNodeWithText("等待整轮回复完成后发送").assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.chatSteerNow()).assertDoesNotExist()
    }

    @Test
    fun collapsedWorkGroupSubscribesToLiveThinkingPreviewAndSwitchesWhenExpanded() {
        var liveText by mutableStateOf("")
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w1",
                                listOf(ThinkingStep("t1", "占位", running = true, seconds = null)),
                            ),
                        liveThinkingText = { liveText },
                    )
                }
            }
        }
        compose.waitForIdle()
        // 空白思考正文回落默认「思考中」
        compose.onNodeWithText(Strings.chatThinking()).assertExists()

        // 更新思考文本后折叠标题实时刷新为单行摘要
        liveText = "### **先检查** `QueueStrip.kt` 里的权限控制逻辑。"
        compose.waitForIdle()
        compose.onNodeWithText("先检查 QueueStrip.kt 里的权限控制逻辑。").assertExists()

        // 展开工作组后卡片头切回「思考中」
        compose.onNodeWithText("先检查 QueueStrip.kt 里的权限控制逻辑。").performClick()
        advanceUi(400)
        compose.onNodeWithText("先检查 QueueStrip.kt 里的权限控制逻辑。").assertDoesNotExist()
    }

    @Test
    fun toolAndCompletedWorkGroupKeepExistingHeaderText() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w-tool",
                                listOf(
                                    ThinkingStep("t1", "思考过程摘要", running = false, seconds = 2),
                                    ToolStep(
                                        id = "s1",
                                        name = "Read",
                                        input = null,
                                        status = ToolStatus.Running,
                                        result = null,
                                        look = ToolLook("file", "读取 ChatItems.kt"),
                                    ),
                                ),
                            ),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatWorkRunningStep(1, "读取 ChatItems.kt")).assertExists()
    }
}
