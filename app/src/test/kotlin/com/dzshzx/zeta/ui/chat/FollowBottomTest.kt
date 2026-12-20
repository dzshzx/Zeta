package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class FollowBottomTest : ComposeUiTest() {
    private lateinit var list: LazyListState
    private lateinit var follow: FollowBottom
    private val rows = mutableStateListOf<Int>()

    private fun show(
        following: Boolean,
        canAutoResume: () -> Boolean = { true },
    ) = compose.setContent {
        val state = rememberLazyListState()
        list = state
        follow = rememberFollowBottom(state, following, canAutoResume = canAutoResume)
        LazyColumn(state = state, modifier = Modifier.fillMaxSize().testTag("list")) {
            items(rows, key = { it }) { Box(Modifier.fillMaxWidth().height(100.dp)) }
        }
    }

    private fun add(count: Int) {
        compose.runOnUiThread { repeat(count) { rows += rows.size } }
        compose.waitForIdle()
    }

    @Test
    fun followsGrowthUntilDraggedUp() {
        show(following = true)
        add(3)
        add(30)
        assertFalse("内容长出屏幕就滚到底", list.canScrollForward)

        compose.onNodeWithTag("list").performTouchInput { swipeDown() }
        compose.waitForIdle()
        assertFalse("往上拖就不跟了", follow.following)
        add(5)
        assertTrue(list.canScrollForward)

        compose.runOnUiThread { follow.resume() }
        compose.waitForIdle()
        assertFalse("恢复后马上滚到底", list.canScrollForward)
        add(5)
        assertFalse(list.canScrollForward)
    }

    @Test
    fun startsStillUntilScrolledToTheEnd() {
        show(following = false)
        add(3)
        assertFalse(follow.following)
        add(30)
        assertEquals("一开始停在顶上", 0, list.firstVisibleItemIndex)

        compose.onNodeWithTag("list").performScrollToIndex(rows.size - 1)
        compose.waitForIdle()
        assertTrue("滚到底以后跟上", follow.following)
        add(5)
        assertFalse(list.canScrollForward)
    }

    @Test
    fun copyingAtBottomRestoresFollowingWithoutAnotherScroll() {
        show(following = true)
        add(30)
        compose.runOnUiThread { follow.onSelectionChange(true) }
        compose.waitForIdle()
        assertFalse(follow.following)
        compose.runOnUiThread { follow.onSelectionChange(false) }
        add(5)
        assertFalse("原地复制后应继续跟随新内容", list.canScrollForward)

        compose.runOnUiThread {
            follow.pause()
            follow.onSelectionChange(true)
            follow.onSelectionChange(false)
        }
        assertFalse("原先暂停时不应自动跟随", follow.following)
    }

    @Test
    fun settlingAtEndDuringSelectionDoesNotResumeFollowing() {
        show(following = true)
        add(30)
        compose.runOnUiThread { follow.onSelectionChange(true) }
        val node = compose.onNodeWithTag("list")
        node.performScrollToIndex(0)
        compose.waitForIdle()
        node.performScrollToIndex(rows.lastIndex)
        compose.waitForIdle()
        assertFalse("选区仍在时即使滚到底也不能恢复跟随", follow.following)
        add(5)
        assertTrue("新内容不应挤走选区", list.canScrollForward)
        compose.runOnUiThread { follow.onSelectionChange(false) }
        node.performScrollToIndex(rows.lastIndex)
        compose.waitForIdle()
        assertTrue("清空选区后再滚到底可恢复跟随", follow.following)
    }

    @Test
    fun returningToTheEndDuringSelectionFollowsAfterItIsCleared() {
        show(following = true)
        add(30)
        compose.runOnUiThread { follow.onSelectionChange(true) }
        val node = compose.onNodeWithTag("list")
        node.performTouchInput { swipeDown() }
        compose.waitForIdle()
        assertTrue(list.canScrollForward)
        repeat(3) { node.performTouchInput { swipeUp() } }
        compose.waitForIdle()
        assertFalse("拖回底端", list.canScrollForward)
        assertFalse("选区还在时不跟", follow.following)
        compose.runOnUiThread { follow.onSelectionChange(false) }
        add(5)
        assertFalse("取消选区后接着跟", list.canScrollForward)
    }

    @Test
    fun scrollStateFollowsOnlyWhileActiveAndFollowing() {
        lateinit var scroll: ScrollState
        var active by mutableStateOf(true)
        compose.setContent {
            val state = rememberScrollState()
            scroll = state
            follow = rememberFollowBottom(state, active = active)
            Column(Modifier.fillMaxSize().verticalScroll(state).testTag("scroll")) {
                rows.forEach { _ -> Box(Modifier.fillMaxWidth().height(100.dp)) }
            }
        }
        add(3)
        add(30)
        assertFalse("active 且跟随时内容长高自动滚底", scroll.canScrollForward)

        compose.onNodeWithTag("scroll").performTouchInput { swipeDown() }
        compose.waitForIdle()
        assertFalse("往上拖后暂停跟随", follow.following)
        add(5)
        assertTrue(scroll.canScrollForward)

        compose.runOnUiThread { follow.resume() }
        compose.waitForIdle()
        assertFalse("恢复后立即滚到底", scroll.canScrollForward)

        compose.runOnUiThread { active = false }
        compose.waitForIdle()
        add(5)
        assertTrue("active 为假时内容长高不自动滚底", scroll.canScrollForward)
    }

    @Test
    fun lazyListStateFollowsOnlyWhileActiveAndFollowing() {
        var active by mutableStateOf(true)
        compose.setContent {
            val state = rememberLazyListState()
            list = state
            follow = rememberFollowBottom(state, following = true, active = active)
            LazyColumn(state = state, modifier = Modifier.fillMaxSize().testTag("list")) {
                items(rows, key = { it }) { Box(Modifier.fillMaxWidth().height(100.dp)) }
            }
        }
        add(3)
        add(30)
        assertFalse("active 且跟随时 LazyColumn 长高自动滚底", list.canScrollForward)

        compose.runOnUiThread { active = false }
        compose.waitForIdle()
        add(5)
        assertTrue("active 为假时 LazyColumn 长高不自动滚底", list.canScrollForward)

        compose.runOnUiThread { active = true }
        compose.waitForIdle()
        assertFalse("active 恢复为真时 LazyColumn 重新滚底", list.canScrollForward)
    }

    @Test
    fun doesNotAutoResumeWhenDisallowedDuringShrinkAndRestore() {
        var editing by mutableStateOf(false)
        show(following = true, canAutoResume = { !editing })
        add(30)
        assertFalse(list.canScrollForward)

        compose.onNodeWithTag("list").performScrollToIndex(12)
        compose.runOnUiThread { follow.pause() }
        compose.waitForIdle()
        assertFalse(follow.following)
        assertTrue(list.canScrollForward)

        compose.runOnUiThread {
            editing = true
            rows.subList(15, rows.size).clear()
        }
        compose.waitForIdle()
        assertFalse("编辑期间列表裁短不应把 following 翻回 true", follow.following)

        compose.runOnUiThread {
            editing = false
            repeat(15) { rows += rows.size }
        }
        compose.waitForIdle()
        assertFalse("取消编辑后不应自动恢复贴底", follow.following)
        assertTrue("取消编辑后应留在中间位置", list.canScrollForward)
    }

    @Test
    fun backToBottomButtonMatchesComposerBarButtonSize() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("长对话", chatTurns("b", 0 until 8))
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        advanceUi()
        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
        advanceUi()

        val down =
            compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).getBoundsInRoot()
        val attach =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        assertEquals("回到底部按钮宽度应与底栏圆钮一致", attach.width.value, down.width.value, 0.5f)
        assertEquals("回到底部按钮高度应与底栏圆钮一致", attach.height.value, down.height.value, 0.5f)
    }

    @Test
    fun tallTrailingItemPinsDirectlyToBottomWithoutFlashingTop() {
        val heights = mutableStateListOf<Int>()
        lateinit var state: LazyListState
        lateinit var followBottom: FollowBottom
        compose.mainClock.autoAdvance = false
        compose.setContent {
            state = rememberLazyListState()
            followBottom = rememberFollowBottom(state, following = true)
            LazyColumn(
                state = state,
                modifier = Modifier.fillMaxSize().followBottom(followBottom, state),
            ) {
                items(heights.indices.toList(), key = { it }) { idx ->
                    Box(Modifier.fillMaxWidth().height(heights[idx].dp))
                }
            }
        }
        compose.runOnUiThread { repeat(12) { heights += 120 } }
        advanceUi(500)
        assertFalse("初始内容应贴底", state.canScrollForward)

        // 追加多个条目后再接一个远超单屏高的末项，逐帧推进时不应先闪到末项顶部（scrollOffset = 0）再拉回底部。
        compose.runOnUiThread {
            repeat(8) { heights += 120 }
            heights += 2400
        }
        repeat(6) { frame ->
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            if (state.firstVisibleItemIndex == heights.lastIndex) {
                assertTrue(
                    "第 $frame 帧超长末项不应闪停在顶部：offset=${state.firstVisibleItemScrollOffset}",
                    state.firstVisibleItemScrollOffset > 0,
                )
            }
        }
        assertFalse("超长末项追加后应稳稳停在底端", state.canScrollForward)
    }
}
