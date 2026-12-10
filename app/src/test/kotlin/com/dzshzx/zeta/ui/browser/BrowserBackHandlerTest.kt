package com.dzshzx.zeta.ui.browser

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.requestFocus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import org.junit.Assert.assertEquals
import org.junit.Test

/** 验证内置浏览器系统返回键行为：先退出地址编辑态，其次网页后退，且不抢占确认弹窗。 */
class BrowserBackHandlerTest : ComposeUiTest() {
    @Test
    fun backExitsAddressEditingBeforeGoingBack() {
        var goBackCount = 0
        var outerBackCount = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                BackHandler(onBack = { outerBackCount++ })
                BrowserScreen(
                    onExit = {},
                    canGoBack = true,
                    onGoBack = { goBackCount++ },
                )
            }
        }
        advanceUi(400)

        // 点击顶栏地址提示进入编辑态（底栏收起、地址输入框展开并聚焦）
        compose.onNodeWithText(Strings.browserAddressHint()).performClick()
        advanceUi(400)
        compose.onNode(hasSetTextAction()).requestFocus()
        advanceUi(400)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertDoesNotExist()

        // 第一次按返回键：退出编辑态、恢复刷新按钮，不触发网页后退
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(400)

        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()
        assertEquals("编辑态按返回不应触发网页后退", 0, goBackCount)
        assertEquals("编辑态按返回不应穿透到外层", 0, outerBackCount)

        // 第二次按返回键：触发网页后退
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(400)

        assertEquals("非编辑态且可后退时按返回应触发网页后退", 1, goBackCount)
        assertEquals("可后退时按返回不应穿透到外层", 0, outerBackCount)
    }

    @Test
    fun backPassesThroughWhenCannotGoBackAndDoesNotStealClearDialog() {
        var canGoBack by mutableStateOf(true)
        var goBackCount = 0
        var outerBackCount = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                BackHandler(onBack = { outerBackCount++ })
                BrowserScreen(
                    onExit = {},
                    canGoBack = canGoBack,
                    onGoBack = { goBackCount++ },
                )
            }
        }
        advanceUi(400)

        // 打开清除数据确认弹窗，按返回键应先关弹窗而不触发网页后退
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.browserClearData()).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.browserClearDataSummary()).assertIsDisplayed()

        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(400)

        compose.onNodeWithText(Strings.browserClearDataSummary()).assertDoesNotExist()
        assertEquals("确认弹窗打开时按返回不应触发网页后退", 0, goBackCount)

        // 不可后退时按返回键应交给外层（Activity 退出）
        canGoBack = false
        advanceUi(200)
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(200)

        assertEquals("不可后退时按返回应穿透到外层", 1, outerBackCount)
    }
}
