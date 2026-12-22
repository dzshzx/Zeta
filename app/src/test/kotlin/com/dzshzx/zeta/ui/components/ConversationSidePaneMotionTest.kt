package com.dzshzx.zeta.ui.components

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.PhoneQualifiers
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
@Config(sdk = [37], qualifiers = PhoneQualifiers)
class ConversationSidePaneMotionTest {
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

    private var visible by mutableStateOf(false)
    private var backEnabled by mutableStateOf(true)
    private var opened by mutableIntStateOf(0)
    private var dismissed by mutableIntStateOf(0)
    private var chatLeftPx by mutableFloatStateOf(-1f)
    private var paneWidth: Dp = Dp.Unspecified

    private var revealed = false

    private fun show(initiallyVisible: Boolean = false, settleMs: Long = 300) {
        visible = initiallyVisible
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = backEnabled,
                    onOpen = {
                        opened++
                        visible = true
                    },
                    onDismiss = {
                        dismissed++
                        visible = false
                    },
                    pane = { width, isRevealed, modifier ->
                        paneWidth = width
                        revealed = isRevealed
                        Box(modifier.width(width).fillMaxSize())
                    },
                    content = {
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                chatLeftPx = it.positionInRoot().x
                            },
                        )
                    },
                )
            }
        }
        if (settleMs > 0) advance(settleMs)
    }

    private fun advance(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }

    private fun paneWidthPx(): Float = with(compose.density) { paneWidth.toPx() }

    @Test
    fun openAtFirstFrameWithoutAnimation() {
        show(initiallyVisible = true, settleMs = 0)
        compose.mainClock.advanceTimeByFrame()
        val containerDp =
            with(compose.density) { compose.onRoot().fetchSemanticsNode().size.width.toDp() }
        assertEquals(minOf(containerDp * 0.84f, 340.dp).value, paneWidth.value, 0.5f)
        assertEquals(paneWidthPx(), chatLeftPx, 1f)
        assertTrue(revealed)
        assertEquals(0, opened + dismissed)
    }

    private fun dragStartX(): Float = with(compose.density) { 40.dp.toPx() }

    @Test
    fun flingBackFromFullyOpenedDragCallsNothing() {
        show()
        val width = paneWidthPx()
        compose.onRoot().performTouchInput {
            down(Offset(dragStartX(), center.y))
            repeat(30) { moveBy(Offset(width * 1.2f / 30, 0f), delayMillis = 30) }
            moveBy(Offset.Zero, delayMillis = 60)
            moveBy(Offset(-0.45f, 0f), delayMillis = 1)
            up()
        }
        repeat(60) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
        }
        assertEquals("甩回收起处不该先报打开", 0, opened)
        assertEquals(0, dismissed)
        assertTrue("停在收起处 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
    }

    @Test
    fun disablingDragPastHalfWithoutLiftingSettlesToTheVisibleStop() {
        show()
        val width = paneWidthPx()
        compose.onRoot().performTouchInput {
            down(Offset(dragStartX(), center.y))
            repeat(20) { moveBy(Offset(width * 0.7f / 20, 0f), delayMillis = 30) }
        }
        advance(16)
        assertTrue("拖过一半 (chatLeftPx=$chatLeftPx)", chatLeftPx > width * 0.5f)
        backEnabled = false
        advance(1000)
        assertTrue("不抬手也要归位 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
        compose.onRoot().performTouchInput { up() }
        advance(1000)
        assertTrue("抬手后仍停在收起处 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
        assertFalse(revealed)
        assertEquals(0, opened + dismissed)
    }
}
