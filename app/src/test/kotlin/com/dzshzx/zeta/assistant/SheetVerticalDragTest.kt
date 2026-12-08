package com.dzshzx.zeta.assistant

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.TouchInjectionScope
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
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

/** 回答面板的竖直拖动识别：判方向、越过 slop 的补偿、按差值跟手、干净抬起与取消时各只结束一次。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SheetVerticalDragTest {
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

    /** 按顺序记下识别器调用的每个方法。 */
    private class Recorder(var accept: Boolean = true) : VerticalDragSink {
        val calls = mutableListOf<String>()

        override fun shouldStart(totalDy: Float): Boolean {
            calls += "shouldStart($totalDy)"
            return accept
        }

        override fun start() {
            calls += "start"
        }

        override fun drag(delta: Float) {
            calls += "drag($delta)"
        }

        override fun end(commit: Boolean) {
            calls += "end($commit)"
        }
    }

    private var slop = 0f
    private var attached by mutableStateOf(true)

    private fun show(sink: Recorder, pass: PointerEventPass = PointerEventPass.Main) {
        compose.setContent {
            slop = LocalViewConfiguration.current.touchSlop
            if (attached) {
                val anchor = remember { RootAnchor() }
                Box(
                    Modifier.size(300.dp)
                        .testTag("area")
                        .onGloballyPositioned { anchor.coords = it }
                        .pointerInput(Unit) { detectRootVerticalDrag(anchor, pass, sink) },
                )
            }
        }
        compose.waitForIdle()
    }

    private fun gesture(block: TouchInjectionScope.() -> Unit) {
        compose.onNodeWithTag("area").performTouchInput(block)
        compose.waitForIdle()
    }

    @Test
    fun horizontalDragIsIgnored() {
        val sink = Recorder()
        show(sink)
        gesture {
            down(Offset(100f, 100f))
            moveBy(Offset(slop + 20f, 5f))
            moveBy(Offset(0f, 60f))
            up()
        }
        assertEquals(emptyList<String>(), sink.calls)
    }

    @Test
    fun verticalDragStartsOnceCatchesUpSlopAndFollowsDeltas() {
        val sink = Recorder()
        show(sink)
        gesture {
            down(Offset(100f, 100f))
            // slop 以内什么都不报
            moveBy(Offset(0f, slop / 2))
            moveBy(Offset(0f, slop / 2 + 30f))
            moveBy(Offset(0f, 12f))
            moveBy(Offset(3f, 0f))
            moveBy(Offset(0f, -5f))
            up()
        }
        assertEquals(
            listOf(
                "shouldStart(${slop + 30f})",
                "start",
                "drag(30.0)",
                "drag(12.0)",
                "drag(-5.0)",
                "end(true)",
            ),
            sink.calls,
        )
    }

    @Test
    fun upwardDragCatchesUpWithTheSameSign() {
        val sink = Recorder()
        show(sink, PointerEventPass.Initial)
        gesture {
            down(Offset(100f, 200f))
            moveBy(Offset(0f, -(slop + 18f)))
            up()
        }
        assertEquals(
            listOf("shouldStart(${-(slop + 18f)})", "start", "drag(-18.0)", "end(true)"),
            sink.calls,
        )
    }

    @Test
    fun refusedDragCallsNothingElse() {
        val sink = Recorder(accept = false)
        show(sink)
        gesture {
            down(Offset(100f, 100f))
            moveBy(Offset(0f, slop + 30f))
            moveBy(Offset(0f, 20f))
            up()
        }
        assertEquals(listOf("shouldStart(${slop + 30f})"), sink.calls)
    }

    @Test
    fun removingTheCompositionMidDragEndsOnceUncommitted() {
        val sink = Recorder()
        show(sink)
        gesture {
            down(Offset(100f, 100f))
            moveBy(Offset(0f, slop + 10f))
        }
        attached = false
        compose.waitForIdle()
        assertEquals(
            listOf("shouldStart(${slop + 10f})", "start", "drag(10.0)", "end(false)"),
            sink.calls,
        )
    }
}
