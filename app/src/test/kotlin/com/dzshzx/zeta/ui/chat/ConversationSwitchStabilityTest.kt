package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.phone.testSettings
import com.dzshzx.zeta.ui.components.CachedCornerShadowShader
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ConversationSwitchStabilityTest {
    private fun newStoreWithBridge(): Pair<ConversationStore, HubBridge> {
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = testSettings(),
                bridgeProvider = { bridge },
            )
        val transport = InMemoryHubTransport()
        bridge = HubBridge(deviceSettings = deviceSettings) { transport }
        val store = ConversationStore(deviceSettings = deviceSettings, bridgeProvider = { bridge })
        return store to bridge
    }

    @Test
    fun existingSessionNeverShowsNewChatEmptyStateOrHostSwitcherAcrossOpenPhases() {
        val (store, bridge) = newStoreWithBridge()
        try {
            val blank = store.current
            assertTrue(shouldShowNewChatEmptyState(blank))
            assertTrue(shouldShowHostSwitcher(blank, usable = true))

            store.open(
                SessionSummary(
                    id = "sess-history-1",
                    file = "/tmp/sess-history-1.jsonl",
                    cwd = "/workspace",
                    title = "历史会话标题",
                    preview = "",
                    updated = 100L,
                    backend = "r-1",
                    harness = Harnesses.AGY,
                ),
            )
            val hist = store.current
            assertTrue("点开历史会话首帧必须处于 loadingHistory", hist.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(hist))
            assertFalse(shouldShowHostSwitcher(hist, usable = true))

            hist.applyHubProjection(
                HubChatState(
                    convId = "r-1/3",
                    backend = "r-1",
                    opening = false,
                    connected = false,
                    problem = null,
                    handing = false,
                    handoffProblem = null,
                    state = ConvState(session = "sess-history-1", title = "历史会话标题"),
                    itemChanges =
                        listOf(ItemsChange(full = true, at = 0, remove = 0, items = emptyList())),
                ),
                seq = 1L,
                full = true,
            )
            assertTrue("BeforeOpen 未连上核心且无错误时必须保持 loadingHistory", hist.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(hist))
            assertFalse(shouldShowHostSwitcher(hist, usable = true))

            hist.applyHubProjection(
                HubChatState(
                    convId = "r-1/3",
                    backend = "r-1",
                    opening = false,
                    connected = true,
                    problem = null,
                    handing = false,
                    handoffProblem = null,
                    state =
                        ConvState(
                            session = "sess-history-1",
                            title = "历史会话标题",
                            loadingHistory = false,
                        ),
                    itemChanges =
                        listOf(ItemsChange(full = true, at = 0, remove = 0, items = emptyList())),
                ),
                seq = 2L,
                full = true,
            )
            assertFalse("真空历史已连上且完成加载后必须退出转圈", hist.loadingHistory)
            assertFalse("真空历史已有 sessionId，绝不回落为新建对话页", shouldShowNewChatEmptyState(hist))
            assertFalse(
                "真空历史已有 sessionId，绝不展示顶栏主机切换器",
                shouldShowHostSwitcher(hist, usable = true),
            )
        } finally {
            bridge.close()
        }
    }

    @Test
    fun failedOffOrParkedHistoricalOpenExitsLoadingWithoutShowingNewChatSetup() {
        val (store, bridge) = newStoreWithBridge()
        try {
            // 1. 带 problem 的打开失败
            store.open(
                SessionSummary(
                    id = "sess-fail-1",
                    file = "/tmp/sess-fail-1.jsonl",
                    cwd = "/workspace",
                    title = "打开失败的会话",
                    preview = "",
                    updated = 100L,
                    backend = "r-1",
                    harness = Harnesses.AGY,
                ),
            )
            val failed = store.current
            failed.applyHubProjection(
                HubChatState(
                    convId = "r-1/4",
                    backend = "r-1",
                    opening = false,
                    connected = false,
                    problem = "连接超时",
                    handing = false,
                    handoffProblem = null,
                    state = ConvState(session = "sess-fail-1", title = "打开失败的会话"),
                    itemChanges = emptyList(),
                ),
                seq = 1L,
                full = true,
            )
            assertFalse("打开失败带 problem 时必须立即退出转圈", failed.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(failed))
            assertFalse(shouldShowHostSwitcher(failed, usable = true))

            // 2. 已停用主机（off=true, problem=null）
            store.open(
                SessionSummary(
                    id = "sess-off-1",
                    file = "/tmp/sess-off-1.jsonl",
                    cwd = "/workspace",
                    title = "停用主机上的会话",
                    preview = "",
                    updated = 101L,
                    backend = "r-off",
                    harness = Harnesses.AGY,
                ),
            )
            val offConv = store.current
            offConv.applyHubProjection(
                HubChatState(
                    convId = "r-off/1",
                    backend = "r-off",
                    opening = false,
                    connected = false,
                    problem = null,
                    handing = false,
                    handoffProblem = null,
                    state = ConvState(session = "sess-off-1", title = "停用主机上的会话"),
                    itemChanges = emptyList(),
                    off = true,
                ),
                seq = 1L,
                full = true,
            )
            assertFalse("主机已停用（off=true）时不得永久卡在 loadingHistory", offConv.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(offConv))

            // 3. 首包连接前被切后台停泊（parked=true, problem=null）
            store.open(
                SessionSummary(
                    id = "sess-parked-1",
                    file = "/tmp/sess-parked-1.jsonl",
                    cwd = "/workspace",
                    title = "停泊的历史会话",
                    preview = "",
                    updated = 102L,
                    backend = "r-1",
                    harness = Harnesses.AGY,
                ),
            )
            val parkedConv = store.current
            parkedConv.applyHubProjection(
                HubChatState(
                    convId = "r-1/9",
                    backend = "r-1",
                    opening = false,
                    connected = false,
                    problem = null,
                    handing = false,
                    handoffProblem = null,
                    state = ConvState(session = "sess-parked-1", title = "停泊的历史会话"),
                    itemChanges = emptyList(),
                    parked = true,
                ),
                seq = 1L,
                full = true,
            )
            assertFalse("退后台停泊（parked=true）时不得卡在 loadingHistory", parkedConv.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(parkedConv))
        } finally {
            bridge.close()
        }
    }

    @Test
    fun forkedConversationStaysInLoadingUntilItemsOrConnectAndNeverFlashesNewChat() {
        val (store, bridge) = newStoreWithBridge()
        try {
            val parent = Conversation(store, "/workspace", "sess-parent", "父会话", backend = "r-1")
            val child =
                Conversation(
                    store = store,
                    cwd = "/workspace",
                    sessionId = null,
                    title = "分支会话",
                    backend = "r-1",
                    fork = Conversation.Fork(parent, "a1"),
                )
            assertFalse("分叉子会话绝不是空白新对话", child.notStarted)
            assertFalse("分叉子会话不可切换工具", child.canSwitchHarness)
            assertFalse("分叉子会话不可编辑新对话启动项", child.canEditLaunch)
            assertTrue("分叉子会话首包到达前必须保持 loadingHistory", child.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(child))
            assertFalse(shouldShowHostSwitcher(child, usable = true))

            // BeforeFork 预关联（opening=false, connected=false, session=null, items=[]）
            child.applyHubProjection(
                HubChatState(
                    convId = "r-1/fork-1",
                    backend = "r-1",
                    opening = false,
                    connected = false,
                    problem = null,
                    handing = false,
                    handoffProblem = null,
                    state = ConvState(session = null, title = "分支会话"),
                    itemChanges = emptyList(),
                ),
                seq = 1L,
                full = true,
            )
            assertTrue("分叉子会话未连上且无条目时继续保持 loadingHistory", child.loadingHistory)
            assertFalse(shouldShowNewChatEmptyState(child))
            assertFalse(shouldShowHostSwitcher(child, usable = true))
        } finally {
            bridge.close()
        }
    }

    @Test
    fun pendingStaticVirtualizePrioritizesTailMessagesFirst() {
        val items =
            listOf(
                UserItem("u1", "Q1"),
                AnswerItem(
                    "a1",
                    "# 一\n\n段 1 Lorem ipsum dolor sit amet, consectetur adipiscing elit.\n\n## 二\n\n段 2 Pellentesque habitant morbi tristique senectus.\n\n```kotlin\nval x = 1\n```\n\n段 3",
                    streaming = false,
                ),
                UserItem("u2", "Q2"),
                AnswerItem(
                    "a2",
                    "# 三\n\n段 A Lorem ipsum dolor sit amet, consectetur adipiscing elit.\n\n## 四\n\n段 B Pellentesque habitant morbi tristique senectus.\n\n- 1\n- 2\n- 3\n\n段 C",
                    streaming = false,
                ),
                UserItem("u3", "Q3"),
                AnswerItem(
                    "a3",
                    "# 尾部\n\n段 X Lorem ipsum dolor sit amet, consectetur adipiscing elit.\n\n## 小节\n\n段 Y Pellentesque habitant morbi tristique senectus.\n\n```go\nfunc f() {}\n```\n\n段 Z",
                    streaming = false,
                ),
            )
        val ordered =
            collectPendingStaticVirtualize(items, activeStreamingIds = emptySet()) { _, _ -> false }
        assertEquals(
            "静态虚拟化队列必须从列表尾部（首屏可见底端）倒序排向头部",
            listOf("a3", "a2", "a1"),
            ordered.map { it.first },
        )
    }

    @Test
    fun tailBlockExpansionTriggersPreLayoutReanchorOnlyWhenSafeToPin() {
        fun check(
            initialAnchored: Boolean = true,
            tailCount: Int = 25,
            sameHeadItem: Boolean = true,
            prevParsedStaticVersion: Int = 0,
            parsedStaticVersion: Int = 1,
            prevVirtualizedBlocks: Int = 0,
            virtualizedBlocks: Int = 14,
            followFollowing: Boolean = true,
            shouldPinNow: Boolean = true,
            isInitialAtZero: Boolean = false,
            isScrollInProgress: Boolean = false,
            findActive: Boolean = false,
            earlierLoading: Boolean = false,
            hasSelection: Boolean = false,
            hasTurnTopAnchor: Boolean = false,
        ) =
            shouldReanchorTailBeforeLayout(
                initialAnchored = initialAnchored,
                tailCount = tailCount,
                sameHeadItem = sameHeadItem,
                prevParsedStaticVersion = prevParsedStaticVersion,
                parsedStaticVersion = parsedStaticVersion,
                prevVirtualizedBlocks = prevVirtualizedBlocks,
                virtualizedBlocks = virtualizedBlocks,
                followFollowing = followFollowing,
                shouldPinNow = shouldPinNow,
                isInitialAtZero = isInitialAtZero,
                isScrollInProgress = isScrollInProgress,
                findActive = findActive,
                earlierLoading = earlierLoading,
                hasSelection = hasSelection,
                hasTurnTopAnchor = hasTurnTopAnchor,
            )

        // 首次挂载：列表在初始 0 位且开启跟随时同步贴底
        assertTrue(
            check(
                initialAnchored = false,
                tailCount = 12,
                parsedStaticVersion = 0,
                virtualizedBlocks = 0,
                isInitialAtZero = true,
            ),
        )
        // 静态解析版本推进且合并虚拟化块数增加（含同帧尾部新消息但首项未变）：排版前同步重锚
        assertTrue(
            check(
                prevParsedStaticVersion = 0,
                parsedStaticVersion = 1,
                prevVirtualizedBlocks = 0,
                virtualizedBlocks = 14,
            ),
        )
        assertTrue(
            check(
                prevParsedStaticVersion = 1,
                parsedStaticVersion = 2,
                prevVirtualizedBlocks = 14,
                virtualizedBlocks = 38,
            ),
        )
        // 流式结束 handoff 切入静态（parsedStaticVersion 未变，总块数 N -> N）或普通流式增长：绝不额外重测
        assertFalse(
            check(
                prevParsedStaticVersion = 1,
                parsedStaticVersion = 1,
                prevVirtualizedBlocks = 14,
                virtualizedBlocks = 14,
            ),
        )
        assertFalse(
            check(
                prevParsedStaticVersion = 1,
                parsedStaticVersion = 1,
                prevVirtualizedBlocks = 14,
                virtualizedBlocks = 16,
            ),
        )
        // 头部插入（loadEarlier 首项变化）、用户上滑暂停、滚动中、查找、分页中、选字或轮次置顶时绝不抢锚点
        assertFalse(check(sameHeadItem = false))
        assertFalse(check(shouldPinNow = false))
        assertFalse(check(isScrollInProgress = true))
        assertFalse(check(findActive = true))
        assertFalse(check(earlierLoading = true))
        assertFalse(check(hasSelection = true))
        assertFalse(check(hasTurnTopAnchor = true))
    }

    @Test
    fun cachedCornerShadowShaderReusesAcrossDrawerSweepsAndEvictsLruGracefully() {
        var created = 0
        val cache =
            CachedCornerShadowShader<Pair<Float, Int>>(
                cornerColors = intArrayOf(1, 1, 2, 3, 4, 5),
                spreadPx = 64f,
                createShader = { outer, _, stops ->
                    created++
                    outer to stops.size
                },
            )
        for (i in 30 downTo 1) {
            cache.forRadius(91f * (i / 30f))
        }
        val firstSweepCreated = created
        assertTrue("单次扫过圆角范围分配数应受分桶上限约束（实际 $firstSweepCreated）", firstSweepCreated in 1..32)

        repeat(5) {
            for (i in 1..30) cache.forRadius(91f * (i / 30f))
            for (i in 30 downTo 1) cache.forRadius(91f * (i / 30f))
        }
        assertEquals("后续抽屉开关动画帧必须零新增 Shader 分配", firstSweepCreated, created)

        // 超过 32 个分桶时按 LRU 逐个淘汰最旧分桶，而非整表清空导致最近活跃分桶全部失效
        for (b in 1..40) {
            cache.forRadius(b * 4f)
        }
        val beforeRecentCheck = created
        for (b in 15..40) {
            cache.forRadius(b * 4f)
        }
        assertEquals("超桶上限后最近使用的 26 个分桶应全部存活命中", beforeRecentCheck, created)
    }
}
