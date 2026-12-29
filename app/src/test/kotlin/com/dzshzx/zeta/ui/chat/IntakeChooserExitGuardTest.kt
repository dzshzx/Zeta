package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.click
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/**
 * [IntakeChooser] 窗口对话框退场防重入与吞触摸回归：退场期内点击暗幕不得重入 `onDismissRequest`，点击按钮或无障碍/键盘
 * `SemanticsActions.OnClick` 均不得二次/误触发 `onPlace`。
 */
class IntakeChooserExitGuardTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun intakeChooserSwallowsCardClicksDuringExit() {
        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        var placeCount by mutableIntStateOf(0)
        var dismissCount by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    IntakeChooserDialog(
                        conversations = conversations,
                        onDismissRequest = {
                            dismissCount++
                            conversations.pendingIntake = null
                        },
                        onPlace = {
                            placeCount++
                            conversations.pendingIntake = null
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        conversations.pendingIntake = Intake(source = IntakeSource.Share, text = "待投递文本")
        advanceUi(1000)

        // 点击主操作后进入退场期
        compose.onNodeWithText(Strings.composerContinueThis()).performClick()
        advanceUi(16)
        assertNull(conversations.pendingIntake)
        assertEquals(1, placeCount)
        compose.onNodeWithText(Strings.composerContinueThis()).assertExists()

        // 退场期二次点击两颗按钮均应被 swallowAll 吞掉
        compose.onNodeWithText(Strings.composerContinueThis()).performClick()
        advanceUi(16)
        compose.onNodeWithText(Strings.composerNewConversation()).performClick()
        advanceUi(16)
        assertEquals("退场期卡内按钮二次点击应被吞掉", 1, placeCount)
        assertEquals("退场期按钮点击不应触发 dismiss", 0, dismissCount)

        advanceUi(1000)
        compose.onAllNodesWithText(Strings.composerContinueThis()).assertCountEquals(0)
    }

    @Test
    fun intakeChooserGuardsDismissReentryDuringExit() {
        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        var dismissCount by mutableIntStateOf(0)
        var placeCount by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    IntakeChooserDialog(
                        conversations = conversations,
                        onDismissRequest = {
                            dismissCount++
                            conversations.pendingIntake = null
                        },
                        onPlace = {
                            placeCount++
                            conversations.pendingIntake = null
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        conversations.pendingIntake = Intake(source = IntakeSource.Share, text = "待投递文本")
        advanceUi(1000)

        // 点击窗口对话框顶部暗幕关闭
        compose.onNode(isDialog()).performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertNull(conversations.pendingIntake)
        assertEquals(1, dismissCount)
        compose.onNodeWithText(Strings.composerContinueThis()).assertExists()

        // 退场期再次点击暗幕不得重入 onDismissRequest
        compose.onNode(isDialog()).performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场期再次点击暗幕不得重入 onDismissRequest", 1, dismissCount)

        // 退场期点击按钮同样应被吞掉
        compose.onNodeWithText(Strings.composerNewConversation()).performClick()
        advanceUi(16)
        assertEquals("退场期点击新开对话按钮应被吞掉", 0, placeCount)

        advanceUi(1000)
        compose.onAllNodesWithText(Strings.composerContinueThis()).assertCountEquals(0)
    }

    @Test
    fun intakeChooserGuardsButtonSemanticsOnClickDuringExit() {
        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        val placed = mutableListOf<Boolean>()
        var dismissCount by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    IntakeChooserDialog(
                        conversations = conversations,
                        onDismissRequest = {
                            dismissCount++
                            conversations.pendingIntake = null
                        },
                        onPlace = { intoNew ->
                            placed += intoNew
                            conversations.pendingIntake = null
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        conversations.pendingIntake = Intake(source = IntakeSource.Share, text = "待投递文本")
        advanceUi(1000)

        // show = true 期间语义 OnClick 正常触发并进入退场期（排除假绿）
        compose
            .onNodeWithText(Strings.composerContinueThis())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertNull(conversations.pendingIntake)
        assertEquals(listOf(false), placed)

        // !show 退场期两颗按钮均维持启用态（不闪灰），但无障碍/键盘 OnClick 必须被 latestShow 守卫拦截
        compose
            .onNodeWithText(Strings.composerContinueThis())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.composerNewConversation())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals("退场期两颗按钮的语义 OnClick 均不得二次触发 onPlace", listOf(false), placed)
        assertEquals("退场期按钮语义 OnClick 不得触发 onDismissRequest", 0, dismissCount)

        // 退场中途重开后，新开对话钮的语义 OnClick 应恢复可用；随后退场期两颗按钮再次被拦截
        conversations.pendingIntake = Intake(source = IntakeSource.Share, text = "再次待投递")
        advanceUi(1000)
        compose
            .onNodeWithText(Strings.composerNewConversation())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertNull(conversations.pendingIntake)
        assertEquals(listOf(false, true), placed)

        compose
            .onNodeWithText(Strings.composerContinueThis())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.composerNewConversation())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals("二次退场期语义 OnClick 不得再触发 onPlace", listOf(false, true), placed)

        // 暗幕关闭进入退场期后，按钮语义 OnClick 同样不得误触发 onPlace
        conversations.pendingIntake = Intake(source = IntakeSource.Share, text = "暗幕取消文本")
        advanceUi(1000)
        compose.onNode(isDialog()).performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertNull(conversations.pendingIntake)
        assertEquals(1, dismissCount)

        compose
            .onNodeWithText(Strings.composerContinueThis())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.composerNewConversation())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals("暗幕取消退场期语义 OnClick 不得误触发 onPlace", listOf(false, true), placed)
        assertEquals(1, dismissCount)

        advanceUi(1000)
        compose.onAllNodesWithText(Strings.composerContinueThis()).assertCountEquals(0)
    }

    @Test
    fun openTopBarMoreMenuAutoDismissesWhenIntakeChooserArrives() {
        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        ProvidePageOcclusion(
                            occluded = { false },
                            isolateNavigation = { conversations.pendingIntake != null },
                        ) {
                            TopBarMoreMenu(
                                listOf(
                                    MenuEntry(
                                        listOf(
                                            MenuItem(Strings.chatFindInChat(), onClick = {}),
                                        ),
                                    ),
                                ),
                            )
                        }
                    }
                    IntakeChooserDialog(
                        conversations = conversations,
                        onDismissRequest = { conversations.pendingIntake = null },
                    )
                }
            }
        }
        compose.waitForIdle()

        // 1. 先展开顶栏「更多」菜单
        compose.onNodeWithText(Strings.chatFindInChat()).assertDoesNotExist()
        compose.onAllNodesWithText(Strings.componentsMore()).fetchSemanticsNodes().let { nodes ->
            if (nodes.isNotEmpty()) {
                compose.onNodeWithText(Strings.componentsMore()).performClick()
            } else {
                compose
                    .onNode(
                        androidx.compose.ui.test.hasContentDescription(
                            Strings.componentsMore(),
                        ),
                    )
                    .performClick()
            }
        }
        advanceUi(500)
        compose.onNodeWithText(Strings.chatFindInChat()).assertExists()

        // 2. 外部分享到达弹出 IntakeChooser 后，残留的「更多」菜单应自动收起卸载
        conversations.pendingIntake = Intake(source = IntakeSource.Share, text = "外部分享文本")
        advanceUi(600)
        compose.onNodeWithText(Strings.composerIntakeTitle()).assertExists()
        compose.onAllNodesWithText(Strings.chatFindInChat()).assertCountEquals(0)
    }
}
