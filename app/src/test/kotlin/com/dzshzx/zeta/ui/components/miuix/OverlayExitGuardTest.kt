package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.click
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text

/**
 * 轻弹层（[PageBottomSheet] 双分支、[PageDialog]/[ConfirmDialog]/[NoticeDialog]、[AnchoredMenu]、
 * [AnchoredCardPopup]）退场防重入与吞触摸回归：
 * - `!show` 退场期间再次点击暗幕不得重入 `onDismissRequest`，也不得穿透到底层页面；
 * - `!show` 退场期间卡内按钮与菜单项不得通过指针点击或无障碍/键盘 `SemanticsActions.OnClick` 触发二次/误触发回调；
 * - 退场中途重新打开（`!show -> show`）应解除 `swallowAll` 与回调守卫并恢复正常交互；
 * - 轻弹层 `BackHandler(enabled = show)` 与 Miuix `0.9.5-rc06` 上游一致。
 */
class OverlayExitGuardTest : ComposeUiTest(motionScale = 1f) {
    private fun pressBackStep(ms: Long = 16) {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(ms)
    }

    @Test
    fun pageBottomSheetWithDragHandleGuardsDismissReentryAndSwallowsCardTouchesWhileExiting() {
        var show by mutableStateOf(false)
        var dismissCount by mutableIntStateOf(0)
        var actionClicks by mutableIntStateOf(0)
        var underlayClicks by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.fillMaxSize().clickable { underlayClicks++ })
                        PageBottomSheet(
                            show = show,
                            onDismissRequest = {
                                dismissCount++
                                show = false
                            },
                            title = "带拖拽条底卡",
                            showDragHandle = true,
                        ) {
                            Box(
                                Modifier.size(width = 160.dp, height = 48.dp).clickable {
                                    actionClicks++
                                },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text("底卡操作")
                            }
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)
        compose.onNodeWithText("底卡操作").performClick()
        advanceUi(16)
        assertEquals(1, actionClicks)

        // 点击顶部暗幕触发收起
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertFalse("点击暗幕后应进入退场态", show)
        assertEquals(1, dismissCount)
        assertEquals(0, underlayClicks)
        compose.onNodeWithText("底卡操作").assertExists()

        // 退场途中再次点击暗幕：不得重入 onDismissRequest，也不得点穿底层
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场期再次点击暗幕不得重入 onDismissRequest", 1, dismissCount)
        assertEquals("退场期暗幕不得点穿到底层", 0, underlayClicks)

        // 退场途中点击卡内按钮：应被 swallowAll 吞掉
        compose.onNodeWithText("底卡操作").performClick()
        advanceUi(16)
        assertEquals("退场期卡内二次点击应被吞掉", 1, actionClicks)

        // 退场中途重开应解除吞触摸并恢复点击
        show = true
        advanceUi(1000)
        compose.onNodeWithText("底卡操作").performClick()
        advanceUi(16)
        assertEquals("退场中途重开后应恢复卡内点击", 2, actionClicks)

        // 完全退场卸载后，同一坐标应能点中底层验证前序断言非假绿
        show = false
        advanceUi(1000)
        compose.onAllNodesWithText("底卡操作").assertCountEquals(0)
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场卸载后底层应恢复可点击", 1, underlayClicks)
    }

    @Test
    fun pageBottomSheetWithoutDragHandleGuardsDismissReentrySwallowsTouchesAndMatchesUpstreamBack() {
        var show by mutableStateOf(false)
        var dismissCount by mutableIntStateOf(0)
        var actionClicks by mutableIntStateOf(0)
        var underlayClicks by mutableIntStateOf(0)
        var pageBacks by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                BackHandler { pageBacks++ }
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.fillMaxSize().clickable { underlayClicks++ })
                        PageBottomSheet(
                            show = show,
                            onDismissRequest = {
                                dismissCount++
                                show = false
                            },
                            title = "无拖拽条底卡",
                            showDragHandle = false,
                        ) {
                            Box(
                                Modifier.size(width = 160.dp, height = 48.dp).clickable {
                                    actionClicks++
                                },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text("悬浮操作")
                            }
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)
        compose.onNodeWithText("悬浮操作").performClick()
        advanceUi(16)
        assertEquals(1, actionClicks)

        // 首次返回收起底卡，不落到宿主页面
        pressBackStep(16)
        assertFalse("返回键应将无拖拽条底卡切为退场态", show)
        assertEquals(1, dismissCount)
        assertEquals(0, pageBacks)
        compose.onNodeWithText("悬浮操作").assertExists()

        // 退场途中点暗幕与卡内按钮均被吞掉、不重入 onDismissRequest
        compose.onRoot().performTouchInput { click(Offset(width / 2f, height * 0.4f)) }
        advanceUi(16)
        assertEquals("退场期点暗幕不得重入 onDismissRequest", 1, dismissCount)
        assertEquals("退场期暗幕不得点穿到底层", 0, underlayClicks)

        compose.onNodeWithText("悬浮操作").performClick()
        advanceUi(16)
        assertEquals("退场期卡内二次点击应被吞掉", 1, actionClicks)

        // 退场期 BackHandler(enabled = show) 已禁用，与 Miuix 0.9.5-rc06 上游一致且不重入 dismiss
        pressBackStep(16)
        assertEquals("退场期再次按返回不得重入 onDismissRequest", 1, dismissCount)
        assertEquals("退场期轻弹层 BackHandler(enabled = show) 应已释放给外层", 1, pageBacks)

        advanceUi(1000)
        compose.onAllNodesWithText("悬浮操作").assertCountEquals(0)
        compose.onRoot().performTouchInput { click(Offset(width / 2f, height * 0.4f)) }
        advanceUi(16)
        assertEquals("退场卸载后底层应恢复可点击", 1, underlayClicks)
    }

    @Test
    fun pageDialogGuardsDismissReentryAndSwallowsCardTouchesWhileExiting() {
        var show by mutableStateOf(false)
        var dismissCount by mutableIntStateOf(0)
        var confirmClicks by mutableIntStateOf(0)
        var underlayClicks by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.fillMaxSize().clickable { underlayClicks++ })
                        ConfirmDialog(
                            show = show,
                            title = "确认删除",
                            summary = "删除后无法撤销。",
                            confirmText = "删除",
                            onConfirm = { confirmClicks++ },
                            onDismissRequest = {
                                dismissCount++
                                show = false
                            },
                            destructive = true,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)

        // 点击顶部暗幕关闭对话框
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertFalse(show)
        assertEquals(1, dismissCount)
        assertEquals(0, underlayClicks)
        compose.onNodeWithText("删除").assertExists()

        // 退场期再点暗幕不得重入 onDismissRequest 或点穿底层
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场期再点暗幕不得重入 onDismissRequest", 1, dismissCount)
        assertEquals("退场期暗幕不得点穿到底层", 0, underlayClicks)

        // 退场期点击卡内确定/取消按钮均应被吞掉
        compose.onNodeWithText("删除").performClick()
        advanceUi(16)
        assertEquals("退场期点击确认按钮应被 swallowAll 吞掉", 0, confirmClicks)

        compose.onNodeWithText(Strings.commonCancel()).performClick()
        advanceUi(16)
        assertEquals("退场期点击取消按钮不得再次触发 onDismissRequest", 1, dismissCount)

        // 退场结束后底层恢复可点
        advanceUi(1000)
        compose.onAllNodesWithText("删除").assertCountEquals(0)
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场卸载后底层应恢复可点击", 1, underlayClicks)
    }

    @Test
    fun confirmDialogGuardsButtonSemanticsOnClickDuringExit() {
        var show by mutableStateOf(false)
        var allowSecondary by mutableStateOf(false)
        var confirmClicks by mutableIntStateOf(0)
        var secondaryClicks by mutableIntStateOf(0)
        var dismissCount by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    ConfirmDialog(
                        show = show,
                        title = "确认删除",
                        summary = "删除后无法撤销。",
                        confirmText = "删除",
                        onConfirm = {
                            confirmClicks++
                            show = false
                        },
                        onDismissRequest = {
                            dismissCount++
                            show = false
                        },
                        secondaryText = "移入归档",
                        onSecondary = if (allowSecondary) ({ secondaryClicks++ }) else null,
                        destructive = true,
                    )
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)

        // onSecondary 为 null 时不得渲染次要按钮（保留可空语义）
        compose.onAllNodesWithText("移入归档").assertCountEquals(0)

        // 启用次要按钮后，show = true 期间语义 OnClick 正常派发（排除假绿）
        allowSecondary = true
        advanceUi(16)
        compose
            .onNodeWithText("移入归档")
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals(1, secondaryClicks)

        // 通过语义 OnClick 触发破坏性确认并进入 !show 退场期
        compose
            .onNodeWithText("删除")
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertFalse("确认后应进入退场态", show)
        assertEquals(1, confirmClicks)
        assertEquals(0, dismissCount)

        // 退场期按钮维持原启用态（不闪灰），但无障碍/键盘 OnClick 均被 latestShow 守卫拦截
        compose
            .onNodeWithText("删除")
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText("移入归档")
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.commonCancel())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals("退场期语义 OnClick 不得二次触发 onConfirm", 1, confirmClicks)
        assertEquals("退场期语义 OnClick 不得触发 onSecondary", 1, secondaryClicks)
        assertEquals("退场期语义 OnClick 不得触发 onDismissRequest", 0, dismissCount)

        // 退场中途重开后，语义 OnClick 应恢复可用；通过取消进入退场后破坏性 onConfirm 不得被误触发
        show = true
        advanceUi(1000)
        compose
            .onNodeWithText(Strings.commonCancel())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertFalse("取消后应进入退场态", show)
        assertEquals(1, dismissCount)
        compose.onNodeWithText("删除").assertIsEnabled()

        compose.onNodeWithText("删除").performSemanticsAction(SemanticsActions.OnClick)
        compose.onNodeWithText("移入归档").performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.commonCancel())
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals("取消退场期语义 OnClick 不得误触发破坏性 onConfirm", 1, confirmClicks)
        assertEquals("取消退场期语义 OnClick 不得误触发 onSecondary", 1, secondaryClicks)
        assertEquals("取消退场期语义 OnClick 不得重入 onDismissRequest", 1, dismissCount)

        advanceUi(1000)
        compose.onAllNodesWithText("删除").assertCountEquals(0)
    }

    @Test
    fun noticeDialogGuardsCloseSemanticsOnClickDuringExit() {
        var show by mutableStateOf(false)
        var dismissCount by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    NoticeDialog(
                        show = show,
                        title = "提示",
                        summary = "部分附件未能导入。",
                        onDismissRequest = {
                            dismissCount++
                            show = false
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)

        // show = true 期间关闭钮语义 OnClick 正常触发并进入退场态（排除假绿）
        compose
            .onNodeWithText(Strings.commonClose())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertFalse("点击关闭后应进入退场态", show)
        assertEquals(1, dismissCount)

        // !show 退场期关闭钮保持启用态（不闪灰），但无障碍/键盘 OnClick 必须被 latestShow 守卫拦截
        compose
            .onNodeWithText(Strings.commonClose())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertEquals("退场期语义 OnClick 不得重入 NoticeDialog 的 onDismissRequest", 1, dismissCount)

        // 退场中途重开后关闭钮应恢复正常派发
        show = true
        advanceUi(1000)
        compose
            .onNodeWithText(Strings.commonClose())
            .assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16)
        assertFalse(show)
        assertEquals("退场中途重开后关闭钮语义 OnClick 应恢复派发", 2, dismissCount)

        advanceUi(1000)
        compose.onAllNodesWithText(Strings.commonClose()).assertCountEquals(0)
    }

    @Test
    fun anchoredMenuBlocksBackdropPassThroughDismissReentryAndCardClicksWhileExiting() {
        var show by mutableStateOf(false)
        var dismissCount by mutableIntStateOf(0)
        var itemClicks by mutableIntStateOf(0)
        var underlayClicks by mutableIntStateOf(0)
        var pageBacks by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                BackHandler { pageBacks++ }
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.fillMaxSize().clickable { underlayClicks++ })
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 240.dp)) {
                            Box(Modifier.size(width = 120.dp, height = 36.dp))
                            AnchoredMenu(
                                show = show,
                                entries =
                                    listOf(
                                        MenuEntry(
                                            listOf(MenuItem("菜单操作", onClick = { itemClicks++ })),
                                        ),
                                    ),
                                onDismiss = {
                                    dismissCount++
                                    show = false
                                },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)

        // 点击暗幕触发菜单退场
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertFalse(show)
        assertEquals(1, dismissCount)
        assertEquals(0, underlayClicks)
        compose.onNodeWithText("菜单操作").assertExists()

        // 退场期再次点击暗幕：不得点穿到底层页面，也不得重入 onDismissRequest
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场期菜单暗幕不得点穿到底层", 0, underlayClicks)
        assertEquals("退场期再点暗幕不得重入 onDismissRequest", 1, dismissCount)

        // 退场期点击菜单项应被吞掉
        compose.onNodeWithText("菜单操作").performClick()
        advanceUi(16)
        assertEquals("退场期点击菜单项应被吞掉", 0, itemClicks)

        // 退场期 BackHandler(enabled = show) 已禁用，不重入 dismiss 且与 Miuix 上游一致
        pressBackStep(16)
        assertEquals("退场期再按返回不得重入 onDismissRequest", 1, dismissCount)
        assertEquals("退场期菜单 BackHandler(enabled = show) 应已释放给外层", 1, pageBacks)

        // 退场完全卸载后，同一坐标应恢复点中底层
        advanceUi(500)
        compose.onAllNodesWithText("菜单操作").assertCountEquals(0)
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场卸载后底层页面应恢复可点击", 1, underlayClicks)
    }

    @Test
    fun anchoredCardPopupSwallowsCardClicksAndBackdropPassThroughWhileExiting() {
        var show by mutableStateOf(false)
        var dismissCount by mutableIntStateOf(0)
        var cardClicks by mutableIntStateOf(0)
        var underlayClicks by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.fillMaxSize().clickable { underlayClicks++ })
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 240.dp)) {
                            Box(Modifier.size(width = 120.dp, height = 36.dp))
                            AnchoredCardPopup(
                                show = show,
                                onDismiss = {
                                    dismissCount++
                                    show = false
                                },
                            ) {
                                Box(
                                    Modifier.size(width = 140.dp, height = 48.dp).clickable {
                                        cardClicks++
                                        show = false
                                    },
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text("弹卡操作")
                                }
                            }
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        show = true
        advanceUi(1000)

        // 点击弹卡按钮后进入退场期
        compose.onNodeWithText("弹卡操作").performClick()
        advanceUi(16)
        assertFalse(show)
        assertEquals(1, cardClicks)
        compose.onNodeWithText("弹卡操作").assertExists()

        // 退场期二次点击弹卡按钮应被吞掉
        compose.onNodeWithText("弹卡操作").performClick()
        advanceUi(16)
        assertEquals("退场期弹卡按钮二次点击应被吞掉", 1, cardClicks)

        // 退场期点击暗幕不得点穿底层、也不得触发 onDismissRequest
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场期弹卡暗幕不得点穿底层", 0, underlayClicks)
        assertEquals("退场期点暗幕不得触发 onDismissRequest", 0, dismissCount)

        // 退场卸载后底层恢复可点击
        advanceUi(500)
        compose.onAllNodesWithText("弹卡操作").assertCountEquals(0)
        compose.onRoot().performTouchInput { click(Offset(width / 2f, 24f)) }
        advanceUi(16)
        assertEquals("退场卸载后底层页面应恢复可点击", 1, underlayClicks)
    }
}
