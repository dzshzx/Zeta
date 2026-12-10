package com.dzshzx.zeta.ui.chat

import android.os.Looper
import android.view.View
import android.view.ViewGroup
import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.node.RootForTest
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.invalidateBackdropOnLayoutChange
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import kotlin.math.abs
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Text

/** 聊天页展开/收起工作组与任务清单条时的逐帧布局与同帧贴底回归测试。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ChatFoldFollowAnimationTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun midAndTrailingWorkGroupExpandCollapseKeepBottomAnchoredEveryFrame() {
        lateinit var listState: LazyListState
        lateinit var follow: FollowBottom
        var midExpanded by mutableStateOf(false)
        var lastExpanded by mutableStateOf(false)
        var lastCoords: LayoutCoordinates? = null

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                val state = rememberLazyListState()
                listState = state
                follow = rememberFollowBottom(state, following = true)
                LazyColumn(
                    state = state,
                    modifier = Modifier.fillMaxSize().followBottom(follow, state),
                    contentPadding = PaddingValues(bottom = 120.dp),
                ) {
                    items((0 until 12).toList(), key = { "old-$it" }) { idx ->
                        Box(Modifier.fillMaxWidth().height(90.dp)) { Text("历史消息 $idx") }
                    }
                    item(key = "mid-card") {
                        Card(Modifier.fillMaxWidth()) {
                            FoldBlock(
                                open = midExpanded,
                                level = FoldHeaderLevel.Card,
                                header = {
                                    FoldHeaderRow(
                                        icon = MiuixSymbolIcons.SelectAll,
                                        title = "已完成 8 个步骤",
                                        expanded = midExpanded,
                                        onClick = { midExpanded = !midExpanded },
                                    )
                                },
                            ) {
                                repeat(8) { s ->
                                    Box(Modifier.fillMaxWidth().height(36.dp)) { Text("步骤 $s") }
                                }
                            }
                        }
                    }
                    item(key = "after-answer") {
                        Box(Modifier.fillMaxWidth().height(80.dp)) { Text("中间回答") }
                    }
                    item(key = "last-card") {
                        Card(
                            Modifier.fillMaxWidth().onGloballyPositioned { lastCoords = it },
                        ) {
                            FoldBlock(
                                open = lastExpanded,
                                level = FoldHeaderLevel.Card,
                                header = {
                                    FoldHeaderRow(
                                        icon = MiuixSymbolIcons.SelectAll,
                                        title = "正在思考",
                                        expanded = lastExpanded,
                                        onClick = { lastExpanded = !lastExpanded },
                                    )
                                },
                            ) {
                                repeat(11) { s ->
                                    Box(Modifier.fillMaxWidth().height(36.dp)) { Text("末尾步骤 $s") }
                                }
                            }
                        }
                    }
                }
            }
        }
        advanceUi(1_000)

        val baselineBottom = lastCoords.attachedBounds().bottom.toInt()

        fun assertPinnedAcrossFrames(phase: String, frames: Int) {
            repeat(frames) { frame ->
                compose.mainClock.advanceTimeByFrame()
                val bottomBeforeLooper = lastCoords.attachedBounds().bottom.toInt()
                assertTrue(
                    "$phase 第 $frame 帧绘制前末项底边偏离基线：actual=$bottomBeforeLooper baseline=$baselineBottom",
                    abs(bottomBeforeLooper - baselineBottom) <= 1,
                )
                assertFalse(
                    "$phase 第 $frame 帧绘制前仍残留未追平的向下滚动空间",
                    listState.canScrollForward,
                )
                shadowOf(Looper.getMainLooper()).idle()
                val bottomAfterLooper = lastCoords.attachedBounds().bottom.toInt()
                assertTrue(
                    "$phase 第 $frame 帧协程后末项底边偏离基线：actual=$bottomAfterLooper baseline=$baselineBottom",
                    abs(bottomAfterLooper - baselineBottom) <= 1,
                )
            }
        }

        // 1. 展开与收起中间工作组
        compose.runOnUiThread { midExpanded = true }
        assertPinnedAcrossFrames("mid-expand", 16)
        compose.runOnUiThread { midExpanded = false }
        assertPinnedAcrossFrames("mid-collapse", 14)

        // 2. 展开与收起末尾工作组
        compose.runOnUiThread { lastExpanded = true }
        assertPinnedAcrossFrames("last-expand", 16)
        compose.runOnUiThread { lastExpanded = false }
        assertPinnedAcrossFrames("last-collapse", 14)

        // 3. 动画中途连续翻转：展开 -> 收起 -> 再展开
        compose.runOnUiThread { midExpanded = true }
        assertPinnedAcrossFrames("rapid-open-1", 4)
        compose.runOnUiThread { midExpanded = false }
        assertPinnedAcrossFrames("rapid-close", 3)
        compose.runOnUiThread { midExpanded = true }
        assertPinnedAcrossFrames("rapid-open-2", 16)
        assertTrue("连续折叠操作后仍应保持贴底跟随", follow.following)
    }

    @Test
    fun chatScreenTodoStripAndWorkGroupKeepConstantGapEveryFrame() {
        val runtime = Fixtures.readyRuntime(app)
        val history =
            buildList<ChatItem> {
                repeat(10) { idx ->
                    add(UserItem("u$idx", "历史提问 $idx：请排查界面动画跳动"))
                    add(
                        AnswerItem(
                            "a$idx",
                            "历史回答 $idx：已核对主流程与布局参数，继续往下排查剩余问题。",
                            streaming = false,
                        ),
                    )
                }
                add(
                    WorkItem(
                        id = "w-mid",
                        steps =
                            List(8) { s ->
                                ToolStep(
                                    id = "s-mid-$s",
                                    name = "Read",
                                    input = buildJsonObject { put("file_path", "ChatScreen.kt") },
                                    status = ToolStatus.Success,
                                    result = "ok",
                                    look = ToolLook("file", "读取 ChatScreen.kt #$s"),
                                )
                            },
                    ),
                )
                add(AnswerItem("a-tail", "末尾可见回答，应始终贴着任务清单条上方。", streaming = false))
            }
        val todos =
            TodoList(
                List(7) { idx ->
                    TodoEntry(
                        key = "todo-$idx",
                        content = "任务步骤 ${idx + 1}",
                        activeForm = "正在执行任务步骤 ${idx + 1}",
                        status = if (idx == 0) TodoStatus.InProgress else TodoStatus.Pending,
                    )
                },
            )
        runtime.showChat("折叠动画回归", history)
        runtime.conversations.current.core {
            it.copy(
                todos = todos,
                busy = true,
                queued =
                    listOf(
                        ConvMessage("q1", "排队追问 1：确认折叠区首帧对齐"),
                        ConvMessage("q2", "排队追问 2：确认收起后间距一致"),
                    ),
            )
        }

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = null,
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        awaitUi { staticMarkdownDocumentCache.hasContent("末尾可见回答，应始终贴着任务清单条上方。") }
        advanceUi(1_000)

        fun findLiveNodeByText(substring: String): SemanticsNode {
            val root =
                checkNotNull(findComposeRoot(compose.activity.window.decorView)) {
                        "未找到 RootForTest 视图"
                    }
                    .semanticsOwner
                    .unmergedRootSemanticsNode
            return checkNotNull(findSemanticsNode(root, substring)) { "未找到包含 \"$substring\" 的语义节点" }
        }

        fun measureGapPx(): Int {
            val tailBottom = findLiveNodeByText("末尾可见回答，应始终贴着任务清单条上方。").boundsInRoot.bottom.toInt()
            val todoTop = findLiveNodeByText("1/7").boundsInRoot.top.toInt()
            return todoTop - tailBottom
        }

        val expectedGap = measureGapPx()
        assertTrue("初始末项应在状态泳道上方留出正间距：gap=$expectedGap", expectedGap > 0)

        fun assertGapAcrossFrames(phase: String, frames: Int) {
            repeat(frames) { frame ->
                compose.mainClock.advanceTimeByFrame()
                val gapBeforeLooper = measureGapPx()
                assertTrue(
                    "$phase 第 $frame 帧绘制前末项与底栏间距跳变：actual=$gapBeforeLooper expected=$expectedGap",
                    abs(gapBeforeLooper - expectedGap) <= 2,
                )
                shadowOf(Looper.getMainLooper()).idle()
                val gapAfterLooper = measureGapPx()
                assertTrue(
                    "$phase 第 $frame 帧协程后末项与底栏间距跳变：actual=$gapAfterLooper expected=$expectedGap",
                    abs(gapAfterLooper - expectedGap) <= 2,
                )
            }
        }

        // 1. 展开与收起底栏排队条（直接位于状态泳道下方）
        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        assertGapAcrossFrames("queue-expand", 16)
        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        assertGapAcrossFrames("queue-collapse", 14)

        // 2. 点开与关闭待办半屏抽屉，底栏高度与间距保持不变
        compose
            .onNodeWithContentDescription(
                Strings.chatTodoA11y(
                    todos.done,
                    todos.total,
                    todos.current!!.activeFormSaid(),
                ),
            )
            .performClick()
        advanceUi(200)
        compose.onNodeWithText(Strings.chatStatusTabTodos(1, 7)).assertExists()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(200)
        val gapAfterSheet = measureGapPx()
        assertTrue(
            "关闭待办抽屉后末项与底栏间距跳变：actual=$gapAfterSheet expected=$expectedGap",
            abs(gapAfterSheet - expectedGap) <= 2,
        )

        // 3. 展开再收起中间工作组
        compose.onNodeWithText(Strings.chatStepsDone(8)).performClick()
        assertGapAcrossFrames("chat-work-expand", 16)
        compose.onNodeWithText(Strings.chatStepsDone(8)).performClick()
        assertGapAcrossFrames("chat-work-collapse", 14)
    }

    @Test
    fun scrolledUpExpandKeepsCardHeaderAnchoredWithoutJumpingToBottom() {
        lateinit var listState: LazyListState
        lateinit var follow: FollowBottom
        var midExpanded by mutableStateOf(false)
        var midHeaderCoords: LayoutCoordinates? = null

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                val state = rememberLazyListState()
                listState = state
                follow = rememberFollowBottom(state, following = true)
                LazyColumn(
                    state = state,
                    modifier = Modifier.fillMaxSize().followBottom(follow, state),
                ) {
                    items((0 until 10).toList(), key = { "top-$it" }) { idx ->
                        Box(Modifier.fillMaxWidth().height(90.dp)) { Text("顶部消息 $idx") }
                    }
                    item(key = "mid-card") {
                        Card(Modifier.fillMaxWidth()) {
                            FoldBlock(
                                open = midExpanded,
                                level = FoldHeaderLevel.Card,
                                header = {
                                    Box(
                                        Modifier.fillMaxWidth().onGloballyPositioned {
                                            midHeaderCoords = it
                                        },
                                    ) {
                                        FoldHeaderRow(
                                            icon = MiuixSymbolIcons.SelectAll,
                                            title = "历史工作组",
                                            expanded = midExpanded,
                                            onClick = { midExpanded = !midExpanded },
                                        )
                                    }
                                },
                            ) {
                                repeat(8) { s ->
                                    Box(Modifier.fillMaxWidth().height(36.dp)) { Text("步骤 $s") }
                                }
                            }
                        }
                    }
                    items((0 until 15).toList(), key = { "bot-$it" }) { idx ->
                        Box(Modifier.fillMaxWidth().height(90.dp)) { Text("下方消息 $idx") }
                    }
                }
            }
        }
        advanceUi(1_000)

        // 向上翻阅历史：暂停贴底跟随并停在中间工作组附近
        compose.runOnUiThread {
            follow.pause()
            listState.requestScrollToItem(8, 0)
        }
        advanceUi(200)
        assertFalse(follow.following)
        assertTrue(listState.canScrollForward)
        val headerTopBefore = midHeaderCoords.attachedBounds().top.toInt()

        compose.runOnUiThread { midExpanded = true }
        repeat(16) { frame ->
            compose.mainClock.advanceTimeByFrame()
            val top = midHeaderCoords.attachedBounds().top.toInt()
            assertTrue(
                "回看历史展开卡片第 $frame 帧标题应保持原位：actual=$top expected=$headerTopBefore",
                abs(top - headerTopBefore) <= 1,
            )
            assertTrue("回看历史展开卡片时不应跳回底部", listState.canScrollForward)
            shadowOf(Looper.getMainLooper()).idle()
        }
    }

    @Test
    fun userInputScrollPreemptionDoesNotKillFollowBottomCoroutine() {
        lateinit var listState: LazyListState
        lateinit var follow: FollowBottom
        lateinit var scope: CoroutineScope
        val rows = mutableStateListOf<Int>()

        compose.setContent {
            val state = rememberLazyListState()
            listState = state
            follow = rememberFollowBottom(state, following = true)
            scope = rememberCoroutineScope()
            LazyColumn(state = state, modifier = Modifier.fillMaxSize()) {
                items(rows, key = { it }) { Box(Modifier.fillMaxWidth().height(100.dp)) }
            }
        }
        compose.runOnUiThread { repeat(25) { rows += it } }
        compose.waitForIdle()
        assertFalse(listState.canScrollForward)

        // 模拟高优先级 UserInput 滚动正在占用 MutatorMutex 时列表继续增长，触发 Default 优先级抢占取消
        val holdStarted = CompletableDeferred<Unit>()
        val releaseHold = CompletableDeferred<Unit>()
        scope.launch {
            listState.scroll(MutatePriority.UserInput) {
                holdStarted.complete(Unit)
                releaseHold.await()
            }
        }
        awaitUi { holdStarted.isCompleted }

        compose.runOnUiThread { repeat(5) { rows += rows.size } }
        compose.waitForIdle()

        releaseHold.complete(Unit)
        compose.waitForIdle()
        assertTrue("手势抢占结束后 FollowBottom 仍应保持活跃", follow.following)
        assertFalse("手势抢占结束后即使无更多新内容也应自动补滚到底部", listState.canScrollForward)

        // 释放后再次增长：确认后续内容继续自动贴底
        compose.runOnUiThread { repeat(5) { rows += rows.size } }
        compose.waitForIdle()
        assertFalse("手势抢占结束后新增内容仍应自动滚到底部", listState.canScrollForward)
    }

    @Test
    fun firstFrameLayoutChangeInvalidatesFrozenPageBackdropWithoutAffectingIdlePulse() {
        var backdrop: PageLayerBackdrop? = null
        var pulse by mutableIntStateOf(0)
        var expanded by mutableStateOf(false)
        var showList by mutableStateOf(true)

        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val created = rememberPageBackdrop()
                backdrop = created
                FrozenBackdropFoldSample(
                    backdrop = created,
                    pulse = pulse,
                    expanded = expanded,
                    showList = showList,
                )
            }
        }
        compose.waitForIdle()

        val recorded = checkNotNull(backdrop)
        assertNotNull(recorded.backdropCoordinates)
        val countAfterInit = recorded.recordCount
        assertTrue("首帧应完成初始录制", countAfterInit >= 1)

        // 冻结态仅局部重绘（布局未变）：不应触发离屏重录
        compose.runOnUiThread { pulse++ }
        compose.waitForIdle()
        assertEquals("冻结态仅重绘时不应重录离屏背景", countAfterInit, recorded.recordCount)

        // 折叠展开导致布局变化时即使仍处冻结态也应立即重录离屏背景
        compose.runOnUiThread { expanded = true }
        compose.waitForIdle()
        val countAfterExpand = recorded.recordCount
        assertTrue("折叠展开导致布局变化时即使仍处冻结态也应立即重录离屏背景", countAfterExpand > countAfterInit)

        // 冻结态卸载列表与重新挂载列表时也应首帧失效并重录离屏背景
        compose.runOnUiThread { showList = false }
        compose.waitForIdle()
        val countAfterDetach = recorded.recordCount
        assertTrue("冻结态列表卸载时应立即重录离屏背景", countAfterDetach > countAfterExpand)

        compose.runOnUiThread { showList = true }
        compose.waitForIdle()
        assertTrue("冻结态列表首次挂载时应立即重录离屏背景", recorded.recordCount > countAfterDetach)
    }

    @androidx.compose.runtime.Composable
    private fun FrozenBackdropFoldSample(
        backdrop: PageLayerBackdrop?,
        pulse: Int,
        expanded: Boolean,
        showList: Boolean,
    ) {
        val state = rememberLazyListState()
        val follow = rememberFollowBottom(state, following = true)
        val density = LocalDensity.current
        Box(
            Modifier.fillMaxSize().pageBlurSource(backdrop, frozen = true).drawBehind {
                drawRect(if (pulse % 2 == 0) Color.Red else Color.Blue)
            },
        ) {
            if (showList) {
                LazyColumn(
                    state = state,
                    modifier =
                        Modifier.fillMaxSize()
                            .followBottom(follow, state)
                            .invalidateBackdropOnLayoutChange(backdrop, state),
                ) {
                    items((0 until 12).toList(), key = { "item-$it" }) { idx ->
                        Box(Modifier.fillMaxWidth().height(with(density) { (200 + idx).toDp() }))
                    }
                    item(key = "fold") {
                        Box(Modifier.fillMaxWidth().height(if (expanded) 320.dp else 48.dp))
                    }
                }
            }
        }
    }

    private fun LayoutCoordinates?.attachedBounds() =
        checkNotNull(this?.takeIf { it.isAttached }) { "目标节点未附着" }.boundsInRoot()

    private fun findComposeRoot(view: View): RootForTest? {
        if (view is RootForTest) return view
        if (view is ViewGroup) {
            for (i in 0 until view.childCount) {
                findComposeRoot(view.getChildAt(i))?.let {
                    return it
                }
            }
        }
        return null
    }

    private fun findSemanticsNode(node: SemanticsNode, substring: String): SemanticsNode? {
        val texts = node.config.getOrElse(SemanticsProperties.Text) { emptyList() }
        if (texts.any { it.text.contains(substring) }) return node
        for (child in node.children) {
            findSemanticsNode(child, substring)?.let {
                return it
            }
        }
        return null
    }
}
