package com.dzshzx.zeta.shots

import android.content.ClipboardManager
import android.content.Context
import android.os.Looper
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SessionMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.pane.ReorderHoldMillis
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf

/** 侧栏的分组（「今天 / 更早」照中枢标的 today，手动排序是「对话」一组，先后照推来的）、原地调序态以及精简后的长按菜单。不出图，合入前检查照跑。 */
class SessionPaneSortTest : ShotTest() {
    private fun session(title: String, today: Boolean, sessionLink: String = "") =
        SessionSummary(
            title,
            "/home/u/.claude/projects/-w/$title.jsonl",
            "/w",
            title,
            "",
            1,
            today = today,
            sessionLink = sessionLink,
        )

    /** 中枢推来的、已经排好的列表：前两个归「今天」。 */
    private val sessions =
        listOf(
            session(
                "昨天发起的",
                today = true,
                sessionLink = "Claude Code conversation 昨天发起的\ncwd: /w",
            ),
            session("今天发起的", today = true),
            session("三天前的", today = false),
        )

    private val reorderRowMatcher =
        SemanticsMatcher("可拖动调整顺序") {
            val actions = it.config.getOrNull(SemanticsActions.CustomActions).orEmpty()
            actions.any { action ->
                action.label == Strings.sidebarMoveUp() || action.label == Strings.sidebarMoveDown()
            }
        }

    private fun SessionSummary.toWire() =
        SessionWire(
            backend = backend,
            id = id,
            harness = harness,
            title = title,
            place = cwd,
            updated = updated,
            file = file,
            cwd = cwd,
            preview = preview,
            today = today,
            sessionLink = sessionLink,
        )

    private fun show(
        sort: SessionSort,
        onMove: ((SessionRef, SessionRef, Boolean) -> Unit)? = null,
    ): ZetaRuntime {
        val transport =
            if (onMove != null) {
                InMemoryHubTransport()
                    .setSnapshot(
                        StateWire(
                            seq = 1L,
                            sessions = sessions.map { it.toWire() },
                            side = SideWire(sort = sort.key),
                        ),
                    )
                    .onCall("move") { params ->
                        val wire =
                            HubWireJson.decode(SessionMoveParamsWire.serializer(), params, "move")
                        onMove(
                            SessionRef(wire.backend, wire.id),
                            SessionRef(wire.target.backend, wire.target.id),
                            wire.below,
                        )
                        InMemoryHubTransport.OK_REPLY
                    }
            } else {
                null
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        if (onMove != null) {
            runtime.sessionList.listed(sessions)
        }
        runtime.sessionList.setSort(sort)
        if (onMove != null) {
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
        }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) {
                    PaneShot(if (onMove != null) runtime.sessionList.sessions else sessions)
                }
            }
        }
        settle()
        return runtime
    }

    private fun top(text: String): Dp =
        compose.onNodeWithText(text).assertIsDisplayed().getUnclippedBoundsInRoot().top

    /** 自上而下的顺序（标题和会话混在一起比）。 */
    private fun assertOrder(vararg texts: String) {
        val tops = texts.map(::top)
        assertEquals("自上而下应是 ${texts.toList()}，位置 $tops", tops.sorted(), tops)
    }

    @Test
    fun timeSortGroupsByTheHubTodayFlag() {
        show(SessionSort.Replied)
        assertOrder("今天", "昨天发起的", "今天发起的", "更早", "三天前的")
    }

    @Test
    fun manualSortShowsOneChatsGroupInPushedOrder() {
        show(SessionSort.Manual)
        assertOrder(Strings.sidebarChats(), "昨天发起的", "今天发起的", "三天前的")
        compose.onNodeWithContentDescription(Strings.sidebarReorder()).assertIsDisplayed()
    }

    @Test
    fun sortButtonSwitchesTheOrderAndTogglesInlineReorderMode() {
        val runtime = show(SessionSort.Replied)
        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarSort()))
        compose.tap(Strings.sidebarSortManual())
        settle()
        assertEquals(SessionSort.Manual, runtime.sessionList.sort)
        assertOrder(Strings.sidebarChats(), "昨天发起的", "今天发起的", "三天前的")

        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarReorder()))
        settle()
        // 原地开启调序：顶栏、底栏结构不变，调序按钮变为「完成」，可拖动行进入调序态
        compose.onNodeWithContentDescription(Strings.commonDone()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.sidebarNewConversation()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.sidebarSettings()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarSearch()).assertIsDisplayed()
        assertEquals(3, compose.onAllNodes(reorderRowMatcher).fetchSemanticsNodes().size)

        compose.tapNode(compose.onNodeWithContentDescription(Strings.commonDone()))
        settle()
        compose.onNodeWithContentDescription(Strings.sidebarReorder()).assertIsDisplayed()
        assertEquals(0, compose.onAllNodes(reorderRowMatcher).fetchSemanticsNodes().size)

        // 进入多选模式后应隐藏调序入口，避免无效闪烁
        compose.onNodeWithText("昨天发起的").performTouchInput { longClick() }
        settle()
        compose.tap(Strings.sidebarSelect())
        assertEquals(0, compose.onAllNodes(reorderRowMatcher).fetchSemanticsNodes().size)
        compose.onNodeWithContentDescription(Strings.sidebarReorder()).assertDoesNotExist()
    }

    private fun dragThirdToFirst(
        holdMillis: Long,
    ): Pair<ZetaRuntime, List<Triple<SessionRef, SessionRef, Boolean>>> {
        val moved = mutableListOf<Triple<SessionRef, SessionRef, Boolean>>()
        val runtime = show(SessionSort.Manual) { s, t, below -> moved += Triple(s, t, below) }
        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarReorder()))
        settle()

        val firstTop = compose.onNodeWithText("昨天发起的").getUnclippedBoundsInRoot().top
        val thirdTop = compose.onNodeWithText("三天前的").getUnclippedBoundsInRoot().top
        val deltaPx = with(compose.density) { (firstTop - thirdTop).toPx() }

        compose.onNodeWithText("三天前的").performTouchInput {
            down(center)
            advanceEventTime(holdMillis)
            repeat(6) { moveBy(Offset(0f, deltaPx / 6f), delayMillis = 16L) }
            up()
        }
        settle()
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()
        return runtime to moved
    }

    @Test
    fun holdingRowDirectlyDragsAndCommitsMoveWithoutHandle() {
        // 短按住满 ReorderHoldMillis 后直接拖动整行到第一条的位置
        val (runtime, moved) = dragThirdToFirst(ReorderHoldMillis + 50L)

        assertEquals(
            listOf("三天前的", "昨天发起的", "今天发起的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(1, moved.size)
        assertEquals("三天前的", moved.single().first.id)
        assertEquals("昨天发起的", moved.single().second.id)
        assertEquals(false, moved.single().third)
    }

    @Test
    fun quickSwipeDoesNotStartDragInReorderMode() {
        // 不等待满 ReorderHoldMillis 直接快滑：应留给列表滚动，不触发拖动换位
        val (runtime, moved) = dragThirdToFirst(40L)

        assertEquals(
            listOf("昨天发起的", "今天发起的", "三天前的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(0, moved.size)
    }

    @Test
    fun enteringReorderModeKeepsRowPositionsAndOmitsHint() {
        show(SessionSort.Manual)
        val before = listOf("昨天发起的", "今天发起的", "三天前的").map(::top)

        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarReorder()))
        // 首帧、中间帧及动画落稳后，每条会话行的纵向位置都不跳动，且不再显示顶部提示
        repeat(4) {
            compose.mainClock.advanceTimeByFrame()
            assertEquals(before, listOf("昨天发起的", "今天发起的", "三天前的").map(::top))
        }
        settle()
        assertEquals(before, listOf("昨天发起的", "今天发起的", "三天前的").map(::top))
        compose.onNodeWithText("长按对话拖到新位置", substring = true).assertDoesNotExist()

        compose.tapNode(compose.onNodeWithContentDescription(Strings.commonDone()))
        repeat(4) {
            compose.mainClock.advanceTimeByFrame()
            assertEquals(before, listOf("昨天发起的", "今天发起的", "三天前的").map(::top))
        }
        settle()
        assertEquals(before, listOf("昨天发起的", "今天发起的", "三天前的").map(::top))
    }

    @Test
    fun cancelGestureDoesNotCommitReorderMove() {
        val moved = mutableListOf<Triple<SessionRef, SessionRef, Boolean>>()
        val runtime = show(SessionSort.Manual) { s, t, below -> moved += Triple(s, t, below) }
        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarReorder()))
        settle()

        val firstTop = compose.onNodeWithText("昨天发起的").getUnclippedBoundsInRoot().top
        val thirdTop = compose.onNodeWithText("三天前的").getUnclippedBoundsInRoot().top
        val deltaPx = with(compose.density) { (firstTop - thirdTop).toPx() }

        compose.onNodeWithText("三天前的").performTouchInput {
            down(center)
            advanceEventTime(ReorderHoldMillis + 50L)
            repeat(6) { moveBy(Offset(0f, deltaPx / 6f), delayMillis = 16L) }
            cancel()
        }
        settle()
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf("昨天发起的", "今天发起的", "三天前的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(0, moved.size)
    }

    @Test
    fun reorderRowMergesEndedStateAndExitsWhenSwitchingSortMode() {
        val endedList =
            listOf(
                SessionSummary("a", "/p/a.jsonl", "/w", "活跃会话", "", 2, live = true),
                SessionSummary("b", "/p/b.jsonl", "/w", "已结束会话", "", 1, live = false),
            )
        val runtime = Fixtures.readyRuntime(app)
        runtime.sessionList.setSort(SessionSort.Manual)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) { PaneShot(endedList) }
            }
        }
        settle()

        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarReorder()))
        settle()
        // 合并节点保留「已结束」状态且携带调序自定义操作，不暴露空长按无障碍动作
        val endedNode = compose.onNodeWithText("已结束会话").fetchSemanticsNode()
        assertEquals(
            Strings.sidebarEnded(),
            endedNode.config.getOrNull(SemanticsProperties.StateDescription),
        )
        assertEquals(null, endedNode.config.getOrNull(SemanticsActions.OnLongClick))
        assertEquals(
            listOf(Strings.sidebarMoveUp()),
            endedNode.config.getOrNull(SemanticsActions.CustomActions)?.map { it.label },
        )

        // 切回按时间排序应同步退出调序态
        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarSort()))
        compose.tap(Strings.sidebarSortReplied())
        settle()
        assertTrue(compose.onAllNodes(reorderRowMatcher).fetchSemanticsNodes().isEmpty())
    }

    @Test
    fun streamlinedContextMenuAndCopyLinkInMoreSubmenu() {
        show(SessionSort.Replied)
        compose.onNodeWithText("昨天发起的").performTouchInput { longClick() }
        settle()
        // 主菜单：置顶、选择、结束、归档 | 更多
        assertOrder(
            Strings.sidebarPin(),
            Strings.sidebarSelect(),
            Strings.sidebarEnd(),
            Strings.sidebarArchive(),
            Strings.componentsMore(),
        )

        // 展开二级菜单「更多」：重命名、复制链接、导出、分享 | 删除
        compose.tap(Strings.componentsMore())
        assertOrder(
            Strings.sidebarRename(),
            Strings.sidebarCopyLink(),
            Strings.sidebarExport(),
            Strings.sidebarShare(),
            Strings.sidebarDelete(),
        )

        compose.tap(Strings.sidebarCopyLink())
        val cm = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals(
            "Claude Code conversation 昨天发起的\ncwd: /w",
            cm.primaryClip?.getItemAt(0)?.text?.toString(),
        )
    }

    @Test
    fun sortButtonAttachesToFirstUnpinnedGroupAndFallsBackToPinned() {
        val runtime = Fixtures.readyRuntime(app)
        val pinnedOnly = listOf(session("置顶一", today = true))
        val withUnpinned = pinnedOnly + listOf(session("普通今天", today = true))
        runtime.sessionList.replacePinnedKeys(setOf(pinnedOnly.first().pinKey))
        runtime.sessionList.setSort(SessionSort.Replied)

        // 有非置顶组时，排序按钮挂在非置顶首组（「今天」）而非「置顶」，且置顶组内不显示行尾图钉
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) { PaneShot(withUnpinned) }
            }
        }
        settle()
        val pinnedHeaderBounds =
            compose.onNodeWithText(Strings.sidebarPinned()).getUnclippedBoundsInRoot()
        val todayHeaderBounds =
            compose.onNodeWithText(Strings.sidebarToday()).getUnclippedBoundsInRoot()
        val sortBounds =
            compose.onNodeWithContentDescription(Strings.sidebarSort()).getUnclippedBoundsInRoot()
        val sortCenterY = (sortBounds.top.value + sortBounds.bottom.value) / 2f
        val pinnedCenterY = (pinnedHeaderBounds.top.value + pinnedHeaderBounds.bottom.value) / 2f
        val todayCenterY = (todayHeaderBounds.top.value + todayHeaderBounds.bottom.value) / 2f
        assertTrue(
            "排序按钮应与「今天」标题垂直对齐，实际 centerY=$sortCenterY (pinned=$pinnedCenterY, today=$todayCenterY)",
            abs(sortCenterY - todayCenterY) < abs(sortCenterY - pinnedCenterY),
        )
        compose.onNodeWithContentDescription(Strings.sidebarPinnedMark()).assertDoesNotExist()
    }

    @Test
    fun sortButtonFallsBackToPinnedWhenNoUnpinnedSessionsExist() {
        val runtime = Fixtures.readyRuntime(app)
        val pinnedOnly = listOf(session("仅置顶", today = true))
        runtime.sessionList.replacePinnedKeys(setOf(pinnedOnly.first().pinKey))
        runtime.sessionList.setSort(SessionSort.Replied)

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) { PaneShot(pinnedOnly) }
            }
        }
        settle()
        compose.onNodeWithContentDescription(Strings.sidebarSort()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.sidebarPinnedMark()).assertDoesNotExist()
    }

    @Test
    fun statusMarkIsIconOnlyAndKeepsWaitingForCurrentSession() {
        val runtime = Fixtures.readyRuntime(app)
        val item = session("待审批会话", today = true)
        runtime.sessionList.setSort(SessionSort.Replied)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) {
                    PaneShot(
                        sessions = listOf(item),
                        currentSessionId = item.id,
                        statusOf = { SessionStatus(SessionStatus.Activity.Waiting) },
                    )
                }
            }
        }
        settle()
        // 不渲染可见状态文字，通过读屏描述保留「等待确认」，且当前会话不降级为「回答中」
        compose.onNodeWithText(Strings.sidebarStatusWaiting()).assertDoesNotExist()
        compose.onNodeWithText(Strings.sidebarStatusAnswering()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.sidebarStatusWaiting()).assertIsDisplayed()
    }
}
