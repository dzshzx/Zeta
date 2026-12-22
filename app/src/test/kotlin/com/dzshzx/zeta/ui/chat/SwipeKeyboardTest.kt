package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SwipeKeyboardTest : ComposeUiTest() {
    private lateinit var list: LazyListState
    private lateinit var keyboard: SwipeKeyboard
    private var opened = 0
    private var beforeClose = 0

    private fun show(rows: Int) = compose.setContent {
        val state = rememberLazyListState()
        list = state
        val density = LocalDensity.current
        val connection = remember {
            SwipeKeyboard(
                    openPx = with(density) { OpenDistance.toPx() },
                    onOpen = { opened++ },
                    onBeforeClose = { beforeClose++ },
                )
                .also { keyboard = it }
        }
        LazyColumn(
            state = state,
            modifier = Modifier.fillMaxSize().nestedScroll(connection).testTag("list"),
        ) {
            items((0 until rows).toList(), key = { it }) {
                Box(Modifier.fillMaxWidth().height(100.dp))
            }
        }
    }

    private fun drag(dy: Float) {
        compose.onNodeWithTag("list").performTouchInput {
            val px = dy * density
            val start = center
            down(start)
            repeat(20) { moveBy(Offset(0f, px / 20), delayMillis = 16) }
            up()
        }
        compose.waitForIdle()
    }

    @Test
    fun upAtTheEndOpens() {
        show(rows = 30)
        compose.onNodeWithTag("list").performScrollToIndex(29)
        drag(-40f)
        assertEquals("拖得不够远不调起", 0, opened)
        drag(-150f)
        assertEquals("到底后接着往上拖就调起", 1, opened)
    }

    @Test
    fun shortListOpensToo() {
        show(rows = 3)
        drag(-150f)
        assertEquals("内容不满一屏也能调起", 1, opened)
    }

    @Test
    fun scrollingUpThroughTheListDoesNotOpen() {
        show(rows = 60)
        drag(-300f)
        assertEquals("列表还在滚时不调起", 0, opened)
        assertEquals(true, list.firstVisibleItemIndex > 0)
    }

    @Test
    fun downWhileKeyboardShownDoesNotHijackImeNestedScroll() {
        show(rows = 30)
        compose.onNodeWithTag("list").performScrollToIndex(29)
        keyboard.imeVisible = true
        drag(-150f)
        assertEquals("输入法开着时往上拖不再重复调起", 0, opened)
        val preConsumed =
            keyboard.onPreScroll(
                available = Offset(0f, 120f),
                source = androidx.compose.ui.input.nestedscroll.NestedScrollSource.UserInput,
            )
        assertEquals(
            "下拉由 imeNestedScroll 逐帧接管，SwipeKeyboard 不拦截 onPreScroll",
            Offset.Zero,
            preConsumed,
        )
        assertTrue("输入法开着时下拉应通知 onBeforeClose 抑制贴底误重粘", beforeClose >= 1)
        drag(60f)
        assertEquals("输入法开着时下拉不触发额外调起", 0, opened)
    }

    @Test
    fun focusOnlyWhenTheFieldCanTakeIt() {
        val detached = FocusRequester()
        val disabled = FocusRequester()
        val enabled = FocusRequester()
        compose.setContent {
            Column {
                BasicTextField(
                    rememberTextFieldState(),
                    Modifier.focusRequester(disabled),
                    enabled = false,
                )
                BasicTextField(rememberTextFieldState(), Modifier.focusRequester(enabled))
            }
        }
        compose.runOnUiThread {
            assertFalse("输入框不在屏上时拿不到焦点", detached.requestFocus())
            assertFalse("输入框不能输入时拿不到焦点", disabled.requestFocus())
            assertTrue("能输入时拿得到", enabled.requestFocus())
        }
    }
}
