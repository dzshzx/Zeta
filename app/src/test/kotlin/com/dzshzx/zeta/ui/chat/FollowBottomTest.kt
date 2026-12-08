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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.shots.chatTurns
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 贴底跟随（[FollowBottom]）：聊天页一开始就跟，子代理查看页拉到底才跟；往上拖就停，恢复后接着跟。借截图测试的 Robolectric 环境，不出图。 */
class FollowBottomTest : ShotTest() {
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
        // 内容还不满一屏时不算停在底部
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

    /** 编辑中间消息期间列表被裁短，取消编辑恢复全列表后不强行拉回最底端。 */
    @Test
    fun doesNotAutoResumeWhenDisallowedDuringShrinkAndRestore() {
        var editing by mutableStateOf(false)
        show(following = true, canAutoResume = { !editing })
        add(30)
        assertFalse(list.canScrollForward)

        // 向上滚到中间，停掉贴底
        compose.onNodeWithTag("list").performScrollToIndex(12)
        compose.runOnUiThread { follow.pause() }
        compose.waitForIdle()
        assertFalse(follow.following)
        assertTrue(list.canScrollForward)

        // 进入编辑：列表裁到当前位置附近（不再能往下滚），此时禁止自动恢复贴底
        compose.runOnUiThread {
            editing = true
            rows.subList(15, rows.size).clear()
        }
        compose.waitForIdle()
        assertFalse("编辑期间列表裁短不应把 following 翻回 true", follow.following)

        // 取消编辑：恢复后续消息，列表应留在原位而不是被拉到底部
        compose.runOnUiThread {
            editing = false
            repeat(15) { rows += rows.size }
        }
        compose.waitForIdle()
        assertFalse("取消编辑后不应自动恢复贴底", follow.following)
        assertTrue("取消编辑后应留在中间位置", list.canScrollForward)
    }

    /** 长对话向上翻离底部：浮出的「回到底部」圆钮与底栏圆钮同尺寸。 */
    @Test
    fun backToBottomButtonMatchesComposerBarButtonSize() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("长对话", chatTurns("b", 0 until 8))
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        settle()
        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
        settle()

        val down =
            compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).getBoundsInRoot()
        val attach =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        assertEquals("回到底部按钮宽度应与底栏圆钮一致", attach.width.value, down.width.value, 0.5f)
        assertEquals("回到底部按钮高度应与底栏圆钮一致", attach.height.value, down.height.value, 0.5f)
    }
}
