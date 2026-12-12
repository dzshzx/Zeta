package com.dzshzx.zeta.assistant

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SheetRecompositionTest {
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

    private var compositions = 0
    private lateinit var sheet: SheetState

    private fun show() {
        compose.setContent {
            val state = rememberSheetState(shown = true)
            sheet = state
            SideEffect { compositions++ }
            Box(
                Modifier.size(400.dp, 800.dp).onSizeChanged { state.room = it.height },
                contentAlignment = Alignment.BottomCenter,
            ) {
                Column(Modifier.fillMaxWidth().onSizeChanged { state.panel = it.height }) {
                    Box(Modifier.fillMaxWidth().sheetHeight(state)) {
                        Box(
                            Modifier.fillMaxWidth().height(38.dp).testTag("handle").sheetDrag(
                                state,
                                null,
                            ) {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun draggingDoesNotRecomposeEveryMove() {
        show()
        val before = compositions
        val heightBefore = sheet.height
        val handle = compose.onNodeWithTag("handle")
        handle.performTouchInput { down(Offset(centerX, centerY)) }
        repeat(30) {
            handle.performTouchInput { moveBy(Offset(0f, -3f)) }
            compose.waitForIdle()
        }
        assertTrue("拖动在跟手", sheet.height > heightBefore + 50f)
        handle.performTouchInput { up() }
        compose.waitForIdle()
        assertTrue("拖动 30 步重组了 ${compositions - before} 次", compositions - before <= 2)
    }

    @Test
    fun dragStartedAndReleasedBetweenNotificationsStillSettles() {
        show()
        val rest = sheet.height
        compose.runOnIdle {
            sheet.startDrag()
            sheet.dragBy(40f, allowHandoff = false)
            sheet.finishDrag(commit = true, allowHandoff = false)
        }
        compose.waitForIdle()
        assertEquals("高度回到停靠点", rest, sheet.height, 1f)
        assertEquals("整体位移弹回 0", 0f, sheet.rubber, 0.5f)
    }

    @Test
    fun growingDoesNotRecomposeEveryFrame() {
        show()
        val before = compositions
        sheet.viewport = 100
        sheet.content = 2000
        compose.waitForIdle()
        assertEquals("长到了最大高度", sheet.max, sheet.height, 1f)
        assertEquals("长高的动画不引起重组", before, compositions)
    }
}
