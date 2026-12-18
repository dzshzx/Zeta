package com.dzshzx.zeta.ui.browser

import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.browser.AgentBrowser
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

    private fun findTakeOverFrame(view: View): FrameLayout? {
        if (view.javaClass.simpleName == "TakeOverFrame" && view is FrameLayout) return view
        if (view is ViewGroup) {
            for (i in 0 until view.childCount) {
                findTakeOverFrame(view.getChildAt(i))?.let {
                    return it
                }
            }
        }
        return null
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
        compose.onNodeWithText(Strings.browserCancelEdit()).assertIsDisplayed().performClick()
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
        compose.onNodeWithText(Strings.browserCancelEdit()).assertIsDisplayed().performClick()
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
        compose.onNodeWithText(Strings.browserCancelEdit()).assertIsDisplayed()

        val frame = findTakeOverFrame(compose.activity.window.decorView)!!
        compose.runOnIdle {
            val now = SystemClock.uptimeMillis()
            val down = MotionEvent.obtain(now, now, MotionEvent.ACTION_DOWN, 20f, 20f, 0)
            val up = MotionEvent.obtain(now, now + 20, MotionEvent.ACTION_UP, 20f, 20f, 0)
            frame.dispatchTouchEvent(down)
            frame.dispatchTouchEvent(up)
            down.recycle()
            up.recycle()
        }
        advanceUi(400)

        assertFalse("编辑态点空白退出编辑不应触发用户接管", AgentBrowser.userControlling)
        compose.onNodeWithContentDescription(Strings.browserReload()).assertIsDisplayed()
    }

    @Test
    fun nonEditingAddressExpandsAndStatusPillAvoidsIme() {
        val longHost = "very-long-subdomain.example-service.org"
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.width(360.dp)) {
                    BrowserScreen(onExit = {}, url = "https://$longHost/page")
                }
            }
        }
        advanceUi(400)

        val hostBounds = compose.onNodeWithText(longHost).getBoundsInRoot()
        val reloadBounds =
            compose.onNodeWithContentDescription(Strings.browserReload()).getBoundsInRoot()
        assertTrue(
            "非编辑态右侧不再留 38dp 占位，域名可贴近刷新按钮右侧边界：host=$hostBounds, reload=$reloadBounds",
            reloadBounds.left - hostBounds.right <= 24.dp,
        )

        compose.runOnIdle { AgentBrowser.takeOverByUser() }
        advanceUi(400)
        val beforeTop = compose.onNodeWithText(Strings.browserHandBack()).getBoundsInRoot().top

        compose.runOnIdle {
            val root = compose.activity.window.decorView
            val insets =
                WindowInsetsCompat.Builder()
                    .setInsets(WindowInsetsCompat.Type.ime(), Insets.of(0, 0, 0, 200))
                    .build()
            ViewCompat.dispatchApplyWindowInsets(root, insets)
        }
        advanceUi(400)
        val afterTop = compose.onNodeWithText(Strings.browserHandBack()).getBoundsInRoot().top
        assertTrue(
            "软键盘弹出时 StatusPill 应上移避让：before=$beforeTop, after=$afterTop",
            afterTop < beforeTop,
        )
    }
}
