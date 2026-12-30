package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.coreItems
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.DynamicInsetPadding
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.overlay.FakeWindowInfo
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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
        assertEquals("两者共用底栏 Medium 视觉圆尺寸 36dp", 36.dp, IconButtonSize.Medium.box)
        assertEquals("回到底部按钮宽度应为 36dp（不再外扩 48dp 透明框）", 36f, down.width.value, 0.5f)
        assertEquals("回到底部按钮高度应为 36dp（不再外扩 48dp 透明框）", 36f, down.height.value, 0.5f)
        assertEquals("回到底部按钮与底栏圆钮尺寸一致", attach.height.value, down.height.value, 0.5f)
        assertEquals("底栏圆钮宽度应为 36dp", 36f, attach.width.value, 0.5f)
    }

    @Test
    fun chatScreenReportsReadingAtBottomAcrossScrollUpAndReturn() {
        val reported = CopyOnWriteArrayList<Boolean>()
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("session.reading_bottom") {
                params ->
                params.bool("at_bottom")?.let(reported::add)
                buildJsonObject { put("ok", true) }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat("长对话已读上报", chatTurns("rb", 0 until 8))
        var occluded by mutableStateOf(false)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    com.dzshzx.zeta.ui.components.ProvidePageOcclusion(occluded = { occluded }) {
                        ChatScreen(
                            onOpenPane = {},
                            onOpenSettings = {},
                        )
                    }
                }
            }
        }
        advanceUi()
        runtime.host.flushSync()
        assertTrue("初始贴底应上报 at_bottom=true，实际=$reported", reported.lastOrNull() == true)

        occluded = true
        advanceUi()
        runtime.host.flushSync()
        assertEquals("被设置页/待办中心遮挡时应立即上报 at_bottom=false，实际=$reported", false, reported.lastOrNull())

        occluded = false
        advanceUi()
        runtime.host.flushSync()
        assertEquals("解除遮挡回到贴底聊天页应恢复上报 at_bottom=true，实际=$reported", true, reported.lastOrNull())

        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
        advanceUi()
        runtime.host.flushSync()
        assertEquals("上翻浏览历史应上报 at_bottom=false，实际=$reported", false, reported.lastOrNull())

        compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).performClick()
        advanceUi()
        runtime.host.flushSync()
        assertEquals("点击回到底部应重新上报 at_bottom=true，实际=$reported", true, reported.lastOrNull())
    }

    @Test
    fun chatScreenReportsDrawerPagesAndWindowFocusChanges() {
        val reportedBottom = CopyOnWriteArrayList<Boolean>()
        val reportedFocus = CopyOnWriteArrayList<Boolean>()
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("session.reading_bottom") { params ->
                    params.bool("at_bottom")?.let(reportedBottom::add)
                    buildJsonObject { put("ok", true) }
                }
                .onCall("session.window_focused") { params ->
                    params.bool("focused")?.let(reportedFocus::add)
                    buildJsonObject { put("ok", true) }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat("抽屉与分屏焦点上报", chatTurns("wf", 0 until 8))
        val windowInfo = FakeWindowInfo(initialFocused = true)
        val owner =
            object : LifecycleOwner {
                val registry =
                    LifecycleRegistry(this).apply { currentState = Lifecycle.State.RESUMED }

                override val lifecycle: Lifecycle
                    get() = registry
            }
        var paneOpen by mutableStateOf(false)
        var pagesOpen by mutableStateOf(false)
        compose.setContent {
            CompositionLocalProvider(
                LocalWindowInfo provides windowInfo,
                LocalLifecycleOwner provides owner,
            ) {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        ChatScreen(
                            onOpenPane = {},
                            onOpenSettings = {},
                            paneOpen = paneOpen,
                            pagesOpen = pagesOpen,
                        )
                    }
                }
            }
        }
        advanceUi()
        runtime.host.flushSync()
        assertEquals("初始贴底应上报 at_bottom=true，实际=$reportedBottom", true, reportedBottom.lastOrNull())
        assertEquals("初始获焦应上报 focused=true，实际=$reportedFocus", true, reportedFocus.lastOrNull())

        paneOpen = true
        advanceUi()
        runtime.host.flushSync()
        assertEquals(
            "侧栏抽屉遮挡时应上报 at_bottom=false，实际=$reportedBottom",
            false,
            reportedBottom.lastOrNull(),
        )

        paneOpen = false
        advanceUi()
        runtime.host.flushSync()
        assertEquals(
            "关闭侧栏抽屉后应恢复上报 at_bottom=true，实际=$reportedBottom",
            true,
            reportedBottom.lastOrNull(),
        )

        pagesOpen = true
        advanceUi()
        runtime.host.flushSync()
        assertEquals(
            "上层全屏页面打开时应上报 at_bottom=false，实际=$reportedBottom",
            false,
            reportedBottom.lastOrNull(),
        )

        pagesOpen = false
        advanceUi()
        runtime.host.flushSync()
        assertEquals(
            "关闭上层全屏页面后应恢复上报 at_bottom=true，实际=$reportedBottom",
            true,
            reportedBottom.lastOrNull(),
        )

        // 分屏操作另一应用：Activity 保持 STARTED/RESUMED，但窗口失焦
        compose.runOnUiThread {
            owner.registry.currentState = Lifecycle.State.STARTED
            windowInfo.isWindowFocused = false
        }
        advanceUi()
        runtime.host.flushSync()
        assertEquals("分屏失焦时应上报 focused=false，实际=$reportedFocus", false, reportedFocus.lastOrNull())

        compose.runOnUiThread { windowInfo.isWindowFocused = true }
        advanceUi()
        runtime.host.flushSync()
        assertEquals("重新获焦时应上报 focused=true，实际=$reportedFocus", true, reportedFocus.lastOrNull())

        // 即使窗口焦点状态仍为 true，生命周期退至 CREATED 也必须上报 focused=false
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        advanceUi()
        runtime.host.flushSync()
        assertEquals(
            "生命周期停止时应上报 focused=false，实际=$reportedFocus",
            false,
            reportedFocus.lastOrNull(),
        )

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        advanceUi()
        runtime.host.flushSync()
        assertEquals(
            "生命周期恢复且窗口获焦时应上报 focused=true，实际=$reportedFocus",
            true,
            reportedFocus.lastOrNull(),
        )
    }

    @Test
    fun dynamicBottomInsetGrowthPinsSynchronouslyInSameFrame() {
        lateinit var state: LazyListState
        lateinit var followBottom: FollowBottom
        var outerFollowEnabled by mutableStateOf(true)
        var imeBottomPx by mutableIntStateOf(0)
        val fakeImeInsets =
            object : WindowInsets {
                override fun getLeft(density: Density, layoutDirection: LayoutDirection) = 0

                override fun getTop(density: Density) = 0

                override fun getRight(density: Density, layoutDirection: LayoutDirection) = 0

                override fun getBottom(density: Density) = imeBottomPx
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            val density = LocalDensity.current
            state = rememberLazyListState()
            followBottom =
                rememberFollowBottom(
                    state,
                    following = true,
                    canAutoResume = { outerFollowEnabled },
                    active = outerFollowEnabled,
                )
            ChatBottomAwareLayout(
                modifier = Modifier.fillMaxSize(),
                topPadding = 0.dp,
                initialBottomBarHeightPx = { 0 },
                bottomInsets = fakeImeInsets,
                onBottomBarPositioned = { followBottom.pinIfFollowing(state) },
                bottomBar = {
                    Box(
                        Modifier.fillMaxWidth().windowInsetsPadding(fakeImeInsets).height(80.dp),
                    )
                },
                content = { bottomPx ->
                    val padding =
                        remember(density, bottomPx) {
                            DynamicInsetPadding(density = density, bottomPx = bottomPx)
                        }
                    LazyColumn(
                        state = state,
                        contentPadding = padding,
                        modifier = Modifier.fillMaxSize().followBottom(followBottom, state),
                    ) {
                        items(30, key = { it }) { Box(Modifier.fillMaxWidth().height(80.dp)) }
                    }
                },
            )
        }
        advanceUi(300)
        assertFalse("初始应贴底", state.canScrollForward)

        // 模拟键盘逐帧升起：ChatBottomAwareLayout 底栏高度与 LazyColumn 底留白同帧读同一 WindowInsets，
        // 底栏 onGloballyPositioned 在当帧绘制前同步贴底，零滞后且无 pending scroll 异常。
        for (step in listOf(120, 260, 420, 560)) {
            compose.runOnUiThread { imeBottomPx = step }
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            assertFalse("底栏升至 ${step}px 当帧应已同步跟底（无滞后遮字）", state.canScrollForward)
        }

        // 模拟底端上拉呼出键盘期间手指尚未离屏：默认阻断回拽，调用 resumeForKeyboardOpen() 后放行同帧同步跟底。
        val syncFollow = FollowBottom(listState = state, following = true)
        compose.runOnUiThread {
            outerFollowEnabled = false
            followBottom.pause()
            imeBottomPx = 700
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("暂停异步跟随后增大底留白应产生可滚余量", state.canScrollForward)

        compose.runOnUiThread {
            syncFollow.onPointerDown()
            syncFollow.pinIfFollowing(state)
        }
        assertTrue("未放行时手指按住应阻断布局期回拽", state.canScrollForward)

        compose.runOnUiThread {
            syncFollow.resumeForKeyboardOpen()
            syncFollow.pinIfFollowing(state)
            syncFollow.onPointerUp()
        }
        compose.waitForIdle()
        assertFalse("键盘上拉呼出期锁定跟底后应立即同帧贴底", state.canScrollForward)

        // 下一次手指按下必须立即清除键盘期锁定，恢复阻断回拽，绝不与用户主动回看历史对抗。
        compose.runOnUiThread {
            imeBottomPx = 820
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertTrue("再次增大底留白应产生可滚余量", state.canScrollForward)
        compose.runOnUiThread {
            syncFollow.onPointerDown()
            syncFollow.pinIfFollowing(state)
            syncFollow.onPointerUp()
        }
        assertTrue("新一次手指按下应解除键盘期放行并阻断回拽", state.canScrollForward)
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

    @Test
    fun pointerDownSynchronouslyBlocksPinToEndBeforeDragInteraction() {
        show(following = true)
        add(30)
        assertTrue(follow.shouldPinNow())

        follow.onPointerDown()
        assertFalse("手指按下瞬间应同步阻断布局期 pinToEndSync（P1-04）", follow.shouldPinNow())

        follow.onUserScrollUpIntent()
        assertFalse("向上拖曳意图应同步暂停 following", follow.following)

        follow.onPointerUp()
        assertFalse("抬手后仍保持暂停", follow.following)
    }

    @Test
    fun swipeKeyboardDismissSuppressesAutoResumeUntilNextUserDrag() {
        show(following = true)
        add(30)
        assertFalse(list.canScrollForward)

        compose.runOnUiThread { follow.suppressNextAutoResume() }
        compose.waitForIdle()
        assertFalse("收键盘触发抑制后暂停跟随", follow.following)

        // 模拟底栏缩矮后列表已在最底端且静止：不应误把 following 翻回 true（P1-04）
        compose.onNodeWithTag("list").performScrollToIndex(rows.lastIndex)
        compose.waitForIdle()
        assertFalse("收键盘抑制期内停在底端不应自动重粘", follow.following)

        // 显式恢复后恢复正常贴底
        compose.runOnUiThread { follow.resume() }
        compose.waitForIdle()
        assertTrue(follow.following)
    }

    @Test
    fun loadEarlierWhileFindingPausesFollowBottomBeforeLoading() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.core { it.copy(earlier = 12) }
        conversation.setEarlierState(EarlierState.Idle)
        val find = ChatFindState()
        var pausedBeforeLoad = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val state = rememberLazyListState()
                    val fb = rememberFollowBottom(state, following = true)
                    follow = fb
                    LoadEarlierWhileFinding(
                        find = find,
                        conversation = conversation,
                        onLoadEarlier = {
                            fb.pause()
                            pausedBeforeLoad++
                        },
                    )
                }
            }
        }
        compose.waitForIdle()
        assertTrue(follow.following)

        compose.runOnUiThread { find.open() }
        compose.waitForIdle()
        assertTrue("进入查找触发更早记录加载前必须同步调用 follow.pause()（P1-04）", pausedBeforeLoad > 0)
        assertFalse(follow.following)
    }

    @Test
    fun backToBottomShowsUnreadBadgeAndBreathingState() {
        var unread by mutableStateOf(3)
        var pendingApproval by mutableStateOf(false)
        compose.setContent {
            ZetaTheme {
                BackToBottomButton(
                    visible = true,
                    onClick = {},
                    streaming = true,
                    unreadCount = unread,
                    hasPendingApproval = pendingApproval,
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).assertExists()
        compose.onNodeWithText("3").assertExists()

        unread = 120
        compose.waitForIdle()
        compose.onNodeWithText("99+").assertExists()

        unread = 0
        pendingApproval = true
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).assertExists()
    }

    @Test
    fun unreadCountIgnoresPrependedEarlierHistoryAndCountsOnlyAppendedTail() {
        val base = listOf(UserItem("u2", "第 2 轮"), AnswerItem("a2", "回复 2", streaming = false))
        // 头部 prepend 更早历史记录：尾项 id 仍是 "a2"，增量未读数必须为 0
        val afterPrepend =
            listOf(UserItem("u1", "更早第 1 轮"), AnswerItem("a1", "更早回复 1", streaming = false)) + base
        assertEquals(0, countAppendedTailItems("a2", afterPrepend))

        // 尾部新增 2 条消息：精确累加 2
        val afterAppend =
            afterPrepend + listOf(UserItem("u3", "新问题"), AnswerItem("a3", "新回复", streaming = false))
        assertEquals(2, countAppendedTailItems("a2", afterAppend))

        // 列表为空或旧尾项已不存在时返回 0，避免误暴涨
        assertEquals(0, countAppendedTailItems("a2", emptyList()))
        assertEquals(0, countAppendedTailItems("missing", afterAppend))
    }

    @Test
    fun turnTopReadingScrollsNewlySentUserPromptToTopWithTrailingSpacer() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.settings.turnTopReading = true
        val flattenedAnswer =
            AnswerItem(
                id = "tt-flat",
                text =
                    (1..6).joinToString("\n\n") { n ->
                        "### 分段 $n\n\n这是用于验证块级虚拟化展平与 Turn-top 置顶索引对齐的第 $n 段长回答内容。"
                    },
                streaming = false,
            )
        runtime.showChat("Turn-top 测试", chatTurns("tt", 0 until 6) + flattenedAnswer)
        val conv = runtime.conversations.current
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
        advanceUi(400)

        val promptText = "TurnTop 置顶阅读新提问"
        compose.onNode(hasSetTextAction()).performTextInput(promptText)
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        // 模拟核心回写该用户消息条目，驱动 Turn-top 等帧插 Spacer 后滚顶
        val existing = conv.messageRows
        conv.coreItems(existing + UserItem("u-turn-top", promptText))
        advanceUi(600)

        val promptBounds = compose.onNodeWithText(promptText).getBoundsInRoot()
        assertTrue(
            "Turn-top 开启发送新消息后，提问应滚至视口上半区（靠近顶栏），实际 top=${promptBounds.top}",
            promptBounds.top < 260.dp,
        )
        runtime.settings.turnTopReading = false
    }

    @Test
    fun chatBottomAwareLayoutClipsMessagesAboveBottomSafeInset() {
        val navInsetPx = 42
        val fakeNavInsets =
            object : WindowInsets {
                override fun getLeft(density: Density, layoutDirection: LayoutDirection) = 0

                override fun getTop(density: Density) = 0

                override fun getRight(density: Density, layoutDirection: LayoutDirection) = 0

                override fun getBottom(density: Density) = navInsetPx
            }
        var reportedChromePx = -1
        compose.setContent {
            ZetaTheme {
                ChatBottomAwareLayout(
                    modifier = Modifier.fillMaxSize().testTag("chat_layout_root"),
                    topPadding = 0.dp,
                    initialBottomBarHeightPx = { 0 },
                    bottomInsets = fakeNavInsets,
                    bottomBar = {
                        Box(
                            Modifier.fillMaxWidth()
                                .windowInsetsPadding(fakeNavInsets)
                                .height(80.dp)
                                .testTag("chat_bottom_bar"),
                        )
                    },
                    content = { bottomPx ->
                        reportedChromePx = bottomPx()
                        Column(Modifier.fillMaxSize()) {
                            Box(Modifier.weight(1f))
                            top.yukonga.miuix.kmp.basic.Text(
                                "底部消息行",
                                Modifier.fillMaxWidth().height(96.dp).testTag("chat_tail_msg"),
                            )
                        }
                    },
                )
            }
        }
        compose.waitForIdle()

        val rootBounds = compose.onNodeWithTag("chat_layout_root").fetchSemanticsNode().boundsInRoot
        val barBounds = compose.onNodeWithTag("chat_bottom_bar").fetchSemanticsNode().boundsInRoot
        val msgBounds = compose.onNodeWithTag("chat_tail_msg").fetchSemanticsNode().boundsInRoot
        org.junit.Assert.assertTrue(
            "聊天内容节点底边不得跨入底部手势安全区：msg.bottom=${msgBounds.bottom}, limit=${rootBounds.bottom - navInsetPx}",
            msgBounds.bottom <= rootBounds.bottom - navInsetPx + 0.5f,
        )
        org.junit.Assert.assertEquals(
            "扣掉视口底边安全区后，下传给列表的底栏遮挡高度应精确等于浮岛净高",
            barBounds.height,
            reportedChromePx.toFloat(),
            1.5f,
        )
    }
}
