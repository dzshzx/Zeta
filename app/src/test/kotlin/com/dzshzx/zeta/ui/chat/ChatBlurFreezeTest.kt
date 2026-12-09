package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.IntSize
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ItemAppend
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.phone.testSettings
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页毛玻璃静止冻结状态机与玻璃区几何判定的确定性单元测试（虚拟时钟，无 sleep）。 */
@OptIn(ExperimentalCoroutinesApi::class)
class ChatBlurFreezeTest {
    @Test
    fun freezesOnlyAfterSettleWindowAndRenderedFrame() = runTest {
        val signals = MutableSharedFlow<ChatBlurFreezeSignal>(extraBufferCapacity = 8)
        val frameGate = CompletableDeferred<Unit>()
        var frozen = false
        val job = launch {
            observeChatBlurFrozen(
                    signals = signals,
                    settleMs = CHAT_BLUR_FREEZE_SETTLE_MS,
                    awaitRenderedFrame = { frameGate.await() },
                )
                .collect { frozen = it }
        }
        runCurrent()

        signals.tryEmit(baseSignal())
        runCurrent()
        assertFalse("初始应处于活跃录制态", frozen)

        advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS - 1)
        runCurrent()
        assertFalse("未满 150ms 稳定期不应提前冻结", frozen)

        advanceTimeBy(1)
        runCurrent()
        assertFalse("满 150ms 但尚未完成首帧绘制时不应冻结", frozen)

        frameGate.complete(Unit)
        runCurrent()
        assertTrue("满 150ms 且完成渲染帧后应进入冻结态", frozen)

        job.cancel()
    }

    @Test
    fun blockingConditionsPreventFreezeUntilClearedAndSettled() = runTest {
        val blockers =
            listOf(
                "isScrolling" to baseSignal(isScrolling = true),
                "overlayOpen" to baseSignal(overlayOpen = true),
                "loadingHistory" to baseSignal(loadingHistory = true),
                "revealingMarkdown" to baseSignal(revealingMarkdown = true),
                "indicatorInGlassBand" to baseSignal(indicatorInGlassBand = true),
            )
        for ((name, blockedSignal) in blockers) {
            val signals = MutableSharedFlow<ChatBlurFreezeSignal>(extraBufferCapacity = 8)
            var frozen = false
            val job = launch {
                observeChatBlurFrozen(signals, awaitRenderedFrame = {}).collect { frozen = it }
            }
            runCurrent()

            signals.tryEmit(blockedSignal)
            advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS * 4)
            runCurrent()
            assertFalse("阻断条件 $name 生效期间绝不应冻结", frozen)

            signals.tryEmit(baseSignal())
            advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS - 1)
            runCurrent()
            assertFalse("阻断条件 $name 解除后未满稳定期不应冻结", frozen)

            advanceTimeBy(1)
            runCurrent()
            assertTrue("阻断条件 $name 解除且稳定 150ms 后应进入冻结态", frozen)

            job.cancel()
        }
    }

    @Test
    fun visualChangesImmediatelyUnfreezeAndRefreezeAfterSettle() = runTest {
        val initial = baseSignal()
        val mutations =
            listOf(
                "layoutOffset" to
                    initial.copy(
                        layout =
                            initial.layout.copy(
                                visibleItems =
                                    listOf(
                                        VisibleItemGeometry(
                                            "u1",
                                            index = 0,
                                            offset = 24,
                                            size = 120,
                                        ),
                                    ),
                            ),
                    ),
                "layoutItemSize" to
                    initial.copy(
                        layout =
                            initial.layout.copy(
                                visibleItems =
                                    listOf(
                                        VisibleItemGeometry(
                                            "u1",
                                            index = 0,
                                            offset = 0,
                                            size = 240,
                                        ),
                                    ),
                            ),
                    ),
                "layoutBottomPadding" to
                    initial.copy(
                        layout = initial.layout.copy(afterContentPadding = 640),
                    ),
                "streamingItems" to
                    initial.copy(
                        items = initial.items + AnswerItem("a1", "新字流入", streaming = true),
                        shown = initial.shown + AnswerItem("a1", "新字流入", streaming = true),
                    ),
                "busyFlip" to initial.copy(busy = true),
                "showEmptyFlip" to initial.copy(showEmpty = true),
                "darkThemeSwitch" to initial.copy(surfaceColor = Color.Black, isDark = true),
                "containerResize" to initial.copy(containerSize = IntSize(1220, 2000)),
                "bottomBarResize" to initial.copy(bottomBarHeightPx = 520),
                "findHighlight" to initial.copy(findQuery = "关键词", findIndex = 0),
                "editingBubble" to initial.copy(editingUserId = "u1"),
                "lifecycleResume" to initial.copy(resumeToken = 1),
            )

        for ((name, changed) in mutations) {
            val signals = MutableSharedFlow<ChatBlurFreezeSignal>(extraBufferCapacity = 8)
            var frozen = false
            val job = launch {
                observeChatBlurFrozen(signals, awaitRenderedFrame = {}).collect { frozen = it }
            }
            runCurrent()

            signals.tryEmit(initial)
            advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS)
            runCurrent()
            assertTrue("前置应已进入冻结态（$name）", frozen)

            // 相同信号重复到达不打断冻结态
            signals.tryEmit(initial.copy())
            runCurrent()
            assertTrue("无视觉变化的重复信号不应解冻（$name）", frozen)

            // 触发变化：必须立刻解冻
            signals.tryEmit(changed)
            runCurrent()
            assertFalse("触发 $name 变化时必须立刻解冻", frozen)

            // 稳定满 150ms 后重新冻结
            advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS - 1)
            runCurrent()
            assertFalse("$name 变化后未满 150ms 不应提前重冻结", frozen)

            advanceTimeBy(1)
            runCurrent()
            assertTrue("$name 变化稳定满 150ms 后应重新冻结", frozen)

            job.cancel()
        }
    }

    @Test
    fun rapidChangesResetSettleTimer() = runTest {
        val signals = MutableSharedFlow<ChatBlurFreezeSignal>(extraBufferCapacity = 16)
        var frozen = false
        val job = launch {
            observeChatBlurFrozen(signals, awaitRenderedFrame = {}).collect { frozen = it }
        }
        runCurrent()

        val base = baseSignal()
        repeat(5) { step ->
            val item = AnswerItem("a1", "字".repeat(step + 1), streaming = true)
            signals.tryEmit(base.copy(items = base.items + item, shown = base.shown + item))
            advanceTimeBy(100)
            runCurrent()
            assertFalse("持续流式更新（每 100ms 一次）期间绝不应冻结", frozen)
        }

        advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS - 100)
        runCurrent()
        assertTrue("停止更新满 150ms 后应进入冻结态", frozen)

        job.cancel()
    }

    @Test
    fun indicatorInGlassBandDetectsTopAndBottomOverlap() {
        val keys = setOf<Any>(CHAT_WAITING_ITEM_KEY)
        val baseLayout =
            ChatLayoutSnapshot(
                totalItemsCount = 2,
                viewportStartOffset = -200,
                viewportEndOffset = 2200,
                viewportWidth = 1220,
                viewportHeight = 2400,
                beforeContentPadding = 200,
                afterContentPadding = 300,
                visibleItems = emptyList(),
            )

        // 安全区范围 [0, 1900]：新对话顶部下方或贴底等待都不重叠玻璃区
        assertFalse(
            isIndicatorItemInGlassBand(
                baseLayout.copy(
                    visibleItems =
                        listOf(
                            VisibleItemGeometry("u1", 0, offset = 0, size = 120),
                            VisibleItemGeometry(CHAT_WAITING_ITEM_KEY, 1, offset = 120, size = 80),
                        ),
                ),
                keys,
            ),
        )
        assertFalse(
            isIndicatorItemInGlassBand(
                baseLayout.copy(
                    visibleItems =
                        listOf(
                            VisibleItemGeometry(CHAT_WAITING_ITEM_KEY, 1, offset = 1820, size = 80),
                        ),
                ),
                keys,
            ),
        )

        // 滚进顶栏毛玻璃区（offset < 0）
        assertTrue(
            isIndicatorItemInGlassBand(
                baseLayout.copy(
                    visibleItems =
                        listOf(
                            VisibleItemGeometry(CHAT_WAITING_ITEM_KEY, 1, offset = -12, size = 80),
                        ),
                ),
                keys,
            ),
        )

        // 滚进底栏毛玻璃区（offset + size > safeBottom）
        assertTrue(
            isIndicatorItemInGlassBand(
                baseLayout.copy(
                    visibleItems =
                        listOf(
                            VisibleItemGeometry(CHAT_WAITING_ITEM_KEY, 1, offset = 1850, size = 80),
                        ),
                ),
                keys,
            ),
        )
    }

    @Test
    fun activeIndicatorKeysIncludesBlankStreamingTailItem() {
        val user = UserItem("u1", "你好")
        assertEquals(emptySet<Any>(), activeIndicatorKeys(listOf(user), busy = false))
        assertEquals(
            setOf<Any>(CHAT_WAITING_ITEM_KEY),
            activeIndicatorKeys(listOf(user), busy = true),
        )
        assertEquals(
            setOf<Any>(CHAT_WAITING_ITEM_KEY, "a1"),
            activeIndicatorKeys(listOf(user, AnswerItem("a1", "", streaming = true)), busy = true),
        )
        assertEquals(
            setOf<Any>(CHAT_WAITING_ITEM_KEY, "t1"),
            activeIndicatorKeys(
                listOf(user, ThoughtItem("t1", "   ", streaming = true)),
                busy = true,
            ),
        )
        assertEquals(
            setOf<Any>(CHAT_WAITING_ITEM_KEY),
            activeIndicatorKeys(
                listOf(user, AnswerItem("a1", "已有内容", streaming = true)),
                busy = true,
            ),
        )
        // 运行中的 WorkItem 与加载更早记录时的顶部行也要纳入防穿帮集合
        val runningWork =
            WorkItem("w1", listOf(ThinkingStep("s1", "思考中", running = true, seconds = 3)))
        val doneWork =
            WorkItem("w2", listOf(ThinkingStep("s2", "已完成", running = false, seconds = 2)))
        assertEquals(
            setOf<Any>(EarlierRowKey, "w1", CHAT_WAITING_ITEM_KEY),
            activeIndicatorKeys(
                listOf(user, doneWork, runningWork),
                busy = true,
                earlierState = EarlierState.Loading,
            ),
        )
    }

    private fun baseSignal(
        isScrolling: Boolean = false,
        overlayOpen: Boolean = false,
        loadingHistory: Boolean = false,
        revealingMarkdown: Boolean = false,
        indicatorInGlassBand: Boolean = false,
    ): ChatBlurFreezeSignal {
        val initialItems: List<ChatItem> = listOf(UserItem("u1", "测试消息"))
        return ChatBlurFreezeSignal(
            isScrolling = isScrolling,
            overlayOpen = overlayOpen,
            loadingHistory = loadingHistory,
            revealingMarkdown = revealingMarkdown,
            indicatorInGlassBand = indicatorInGlassBand,
            layout =
                ChatLayoutSnapshot(
                    totalItemsCount = 1,
                    viewportStartOffset = -200,
                    viewportEndOffset = 2200,
                    viewportWidth = 1220,
                    viewportHeight = 2400,
                    beforeContentPadding = 200,
                    afterContentPadding = 300,
                    visibleItems =
                        listOf(VisibleItemGeometry("u1", index = 0, offset = 0, size = 120)),
                ),
            items = initialItems,
            shown = initialItems,
            busy = false,
            showEmpty = false,
            earlier = null,
            earlierState = EarlierState.Idle,
            status = null,
            surfaceColor = Color.White,
            isDark = false,
            containerSize = IntSize(1220, 2656),
            bottomBarHeightPx = 300,
            findQuery = "",
            findIndex = -1,
            editingUserId = null,
            resumeToken = 0,
        )
    }

    @Test
    fun collapsedThinkingAppendsKeepBlurFrozenUntilCardExpanded() = runTest {
        val conv =
            Conversation(
                ConversationStore(DeviceSettingsStore(testSettings())),
                "/workspace",
                null,
                "",
            )
        val initialItems =
            listOf<ChatItem>(
                UserItem("u1", "你好"),
                WorkItem("w1", listOf(ThinkingStep("t1", "开始思考", running = true, seconds = null))),
            )
        conv.applyHubProjection(
            HubChatState(
                convId = "c-1",
                backend = Backends.LOCAL,
                opening = false,
                connected = true,
                problem = null,
                handing = false,
                handoffProblem = null,
                state = ConvState(session = "s-1", busy = true),
                itemChanges =
                    listOf(ItemsChange(full = true, at = 0, remove = 0, items = initialItems)),
            ),
            seq = 1L,
            full = true,
        )
        val expandedWork = ExpandedWorkTracker()
        val base = baseSignal()
        val signals = snapshotFlow {
            val activeItems = if (expandedWork.hasAnyExpanded) conv.items else conv.listItems
            base.copy(items = activeItems, shown = activeItems, busy = true)
        }
        var frozen = false
        val job = launch {
            observeChatBlurFrozen(signals, awaitRenderedFrame = {}).collect { frozen = it }
        }
        runCurrent()
        advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS)
        runCurrent()
        assertTrue("思考卡片折叠且界面布局稳定后应进入冻结态", frozen)

        fun pushThinkingDelta(seq: Long, text: String) {
            conv.applyHubProjection(
                HubChatState(
                    convId = "c-1",
                    backend = Backends.LOCAL,
                    opening = false,
                    connected = true,
                    problem = null,
                    handing = false,
                    handoffProblem = null,
                    state = ConvState(session = "s-1", busy = true),
                    itemChanges =
                        listOf(
                            ItemsChange(
                                full = false,
                                at = 1,
                                remove = 0,
                                items = emptyList(),
                                append = ItemAppend(id = "w1", stepId = "t1", text = text),
                            ),
                        ),
                ),
                seq = seq,
                full = false,
            )
            Snapshot.sendApplyNotifications()
        }

        // 折叠状态下每 80ms 到思考文本增量：不得打断冻结态
        repeat(3) { idx ->
            pushThinkingDelta(seq = 2L + idx, text = "段落$idx")
            advanceTimeBy(80)
            runCurrent()
            assertTrue("折叠思考第 $idx 次追加期间必须保持冻结态", frozen)
        }

        // 用户展开工作卡片：必须立即切换为订阅 live items 并解冻
        expandedWork.setExpanded("w1", true)
        Snapshot.sendApplyNotifications()
        runCurrent()
        assertFalse("展开思考卡片后必须立刻解冻", frozen)

        // 展开状态下继续追加思考文本（不足 150ms）：持续保持活跃不冻结
        pushThinkingDelta(seq = 10L, text = "展开后续写")
        advanceTimeBy(100)
        runCurrent()
        assertFalse("卡片展开且思考持续流出时不应冻结", frozen)

        // 收起卡片并稳定满 150ms 后恢复冻结
        expandedWork.setExpanded("w1", false)
        Snapshot.sendApplyNotifications()
        runCurrent()
        assertFalse("收起瞬间未满 150ms 稳定窗口不应提前冻结", frozen)
        advanceTimeBy(CHAT_BLUR_FREEZE_SETTLE_MS)
        runCurrent()
        assertTrue("收起后稳定满 150ms 应恢复冻结态", frozen)

        job.cancel()
    }
}
