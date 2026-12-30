package com.dzshzx.zeta.ui.browser

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.requestFocus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.browser.AgentBrowser
import com.dzshzx.zeta.phone.browser.BrowserUrls
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class BrowserBackHandlerTest : ComposeUiTest() {
    @After
    fun resetBrowserControl() {
        AgentBrowser.handBackByUser()
    }

    @Test
    fun backExitsAddressEditingBeforeGoingBack() {
        var goBackCount = 0
        var outerBackCount = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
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
            ZetaTheme(darkTheme = false) {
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

    @Test
    fun blankUrlStartsEmptyAndClearAndCancelWork() {
        var url by mutableStateOf("about:blank")
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                BrowserScreen(onExit = {}, url = url)
            }
        }
        advanceUi(400)

        compose.onNodeWithText(Strings.browserAddressHint()).performClick()
        advanceUi(400)
        compose.onNode(hasSetTextAction()).assertTextEquals("")
        compose.onNodeWithContentDescription(Strings.browserClearAddress()).assertDoesNotExist()
        compose.onNodeWithText(Strings.commonCancel()).assertIsDisplayed().performClick()
        advanceUi(400)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()

        url = "https://example.com/path"
        advanceUi(400)
        compose.onNodeWithText("example.com").performClick()
        advanceUi(400)
        compose.onNode(hasSetTextAction()).assertTextEquals("https://example.com/path")
        compose.onNodeWithContentDescription(Strings.browserClearAddress()).performClick()
        advanceUi(400)
        compose.onNode(hasSetTextAction()).assertTextEquals("")
        compose.onNodeWithContentDescription(Strings.browserClearAddress()).assertDoesNotExist()
        compose.onNodeWithText(Strings.commonCancel()).assertIsDisplayed().performClick()
        advanceUi(400)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()
    }

    @Test
    fun tapPageWhileEditingExitsEditWithoutTakingOver() {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                BrowserScreen(onExit = {}, url = "https://example.com")
            }
        }
        advanceUi(400)

        compose.onNodeWithText("example.com").performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.commonCancel()).assertIsDisplayed()

        compose.onRoot().performTouchInput { click(Offset(centerX, height * 0.75f)) }
        advanceUi(400)

        assertFalse("编辑态点空白退出编辑不应触发用户接管", AgentBrowser.userControlling)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()
    }

    @Test
    fun uppercaseAboutBlankIsTreatedAsBlankPage() {
        assertTrue(BrowserUrls.isBlankPage("ABOUT:BLANK"))
        assertTrue(BrowserUrls.isBlankPage("About:Blank"))
        assertTrue(BrowserUrls.isBlankPage("   "))
        assertFalse(BrowserUrls.isBlankPage("https://example.com"))

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                BrowserScreen(onExit = {}, url = "ABOUT:BLANK")
            }
        }
        advanceUi(400)

        compose.onNodeWithText(Strings.browserAddressHint()).performClick()
        advanceUi(400)
        compose.onNode(hasSetTextAction()).assertTextEquals("")
        compose.onNodeWithContentDescription(Strings.browserClearAddress()).assertDoesNotExist()
        compose.onNodeWithText(Strings.commonCancel()).assertIsDisplayed().performClick()
        advanceUi(400)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()
    }
}
