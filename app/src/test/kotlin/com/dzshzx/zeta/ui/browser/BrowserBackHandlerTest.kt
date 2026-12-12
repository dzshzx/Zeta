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

        compose.onNodeWithText(Strings.browserAddressHint()).performClick()
        advanceUi(400)
        compose.onNode(hasSetTextAction()).requestFocus()
        advanceUi(400)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertDoesNotExist()

        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(400)

        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()
        assertEquals("编辑态按返回不应触发网页后退", 0, goBackCount)
        assertEquals("编辑态按返回不应穿透到外层", 0, outerBackCount)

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

        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.browserClearData()).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.browserClearDataSummary()).assertIsDisplayed()

        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(400)

        compose.onNodeWithText(Strings.browserClearDataSummary()).assertDoesNotExist()
        assertEquals("确认弹窗打开时按返回不应触发网页后退", 0, goBackCount)

        canGoBack = false
        advanceUi(200)
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        advanceUi(200)

        assertEquals("不可后退时按返回应穿透到外层", 1, outerBackCount)
    }
}
