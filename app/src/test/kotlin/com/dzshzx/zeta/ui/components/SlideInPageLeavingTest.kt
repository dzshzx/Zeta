package com.dzshzx.zeta.ui.components

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/** 页面退场动画期间：还画着，但点按不再生效，页面里的焦点清掉，内容从 LocalPageLeaving 读到真。动画按真实时长走，时钟手动推。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SlideInPageLeavingTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private var visible by mutableStateOf(true)
    private var clicks = 0
    private val leavingSeen = mutableListOf<Boolean>()

    private fun show() {
        compose.setContent {
            SlideInPage(visible = visible) {
                leavingSeen += LocalPageLeaving.current
                Column {
                    Box(Modifier.size(100.dp).testTag("button").clickable { clicks++ })
                    BasicTextField(TextFieldState("字"), Modifier.testTag("field"))
                }
            }
        }
        compose.waitForIdle()
    }

    private fun frame() {
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
    }

    @Test
    fun tapsDuringTheExitDoNothing() {
        show()
        compose.onNodeWithTag("button").performClick()
        assertEquals("打开时能点", 1, clicks)
        compose.mainClock.autoAdvance = false
        visible = false
        frame()
        compose.onNodeWithTag("button").performClick()
        frame()
        assertEquals("退场途中点了不算", 1, clicks)
        assertEquals(true, leavingSeen.last())
    }

    @Test
    fun theExitClearsFocusInsideThePage() {
        show()
        compose.onNodeWithTag("field").performClick()
        compose.onNodeWithTag("field").assertIsFocused()
        compose.mainClock.autoAdvance = false
        visible = false
        frame()
        frame()
        compose.onNodeWithTag("field").assertIsNotFocused()
    }

    @Test
    fun reopeningMidExitTakesInputAgain() {
        show()
        compose.mainClock.autoAdvance = false
        visible = false
        frame()
        visible = true
        frame()
        compose.onNodeWithTag("button").performClick()
        frame()
        assertEquals(1, clicks)
        assertEquals(false, leavingSeen.last())
    }
}
