package com.dzshzx.zeta.ui.pane

import android.content.ClipboardManager
import android.content.Context
import android.os.Looper
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SessionMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.robolectric.Shadows.shadowOf

class SessionPaneSortTest : ComposeUiTest() {
    private fun session(title: String, pinned: Boolean = false, sessionLink: String = "") =
        SessionSummary(
            title,
            "/home/u/.claude/projects/-w/$title.jsonl",
            "/w",
            title,
            "",
            1,
            pinned = pinned,
            sessionLink = sessionLink,
        )

    private val yesterdayLink = "Claude Code session 昨天发起的 | cwd: /w"

    private val defaultSessions =
        listOf(
            session("昨天发起的", sessionLink = yesterdayLink),
            session("今天发起的"),
            session("三天前的"),
        )

    private fun SessionSummary.toWire() =
        SessionWire(
            backend = backend,
            id = id,
            harness = harness,
            title = title,
            place = cwd,
            updated = updated,
            pinned = pinned,
            file = file,
            cwd = cwd,
            preview = preview,
            sessionLink = sessionLink,
        )

    private fun show(
        items: List<SessionSummary> = defaultSessions,
        onMove: ((SessionMoveParamsWire) -> Unit)? = null,
    ): ZetaRuntime {
        val pinnedKeys = items.filter { it.pinned }.mapTo(LinkedHashSet()) { it.pinKey }
        val transport =
            if (onMove != null) {
                InMemoryHubTransport()
                    .setSnapshot(
                        StateWire(
                            seq = 1L,
                            sessions = items.map { it.toWire() },
                            side = SideWire(),
                        ),
                    )
                    .onCall("move") { params ->
                        onMove(
                            HubWireJson.decode(SessionMoveParamsWire.serializer(), params, "move"),
                        )
                        InMemoryHubTransport.OK_REPLY
                    }
            } else {
                null
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        if (onMove != null) {
            runtime.sessionList.listed(items)
        }
        runtime.sessionList.replacePinnedKeys(pinnedKeys)
        if (onMove != null) {
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
        }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) {
                    TestSessionPane(if (onMove != null) runtime.sessionList.sessions else items)
                }
            }
        }
        advanceUi()
        return runtime
    }

    private fun top(text: String): Dp =
        compose.onNodeWithText(text).assertIsDisplayed().getUnclippedBoundsInRoot().top

    private fun assertOrder(vararg texts: String) {
        val tops = texts.map(::top)
        assertEquals("自上而下应是 ${texts.toList()}，位置 $tops", tops.sorted(), tops)
    }

    private fun holdAndDrag(
        fromText: String,
        deltaPx: Float,
        holdMillis: Long = 650L,
        commit: Boolean = true,
    ) {
        val bounds = compose.onNodeWithText(fromText).getUnclippedBoundsInRoot()
        val start =
            with(compose.density) {
                Offset(
                    ((bounds.left + bounds.right) / 2).toPx(),
                    ((bounds.top + bounds.bottom) / 2).toPx(),
                )
            }
        compose.onRoot().performTouchInput { down(start) }
        compose.mainClock.advanceTimeBy(holdMillis)
        compose.waitForIdle()
        repeat(10) {
            compose.onRoot().performTouchInput {
                moveBy(Offset(0f, deltaPx / 10f), delayMillis = 16L)
            }
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
        }
        compose.onRoot().performTouchInput { if (commit) up() else cancel() }
        advanceUi()
    }

    @Test
    fun unifiedManualSortShowsOnlyChatsGroupWithoutSortOrReorderButtons() {
        show()
        assertOrder(Strings.sidebarChats(), "昨天发起的", "今天发起的", "三天前的")
        compose.onNodeWithText("今天").assertDoesNotExist()
        compose.onNodeWithText("更早").assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.sidebarPinnedMark()).assertDoesNotExist()
    }

    @Test
    fun longPressAndDragSameGroupCommitsMove() {
        val moves = mutableListOf<SessionMoveParamsWire>()
        val runtime = show { moves += it }

        val firstTop = compose.onNodeWithText("昨天发起的").getUnclippedBoundsInRoot().top
        val thirdTop = compose.onNodeWithText("三天前的").getUnclippedBoundsInRoot().top
        val deltaPx = with(compose.density) { (firstTop - thirdTop).toPx() }

        holdAndDrag("三天前的", deltaPx)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf("三天前的", "昨天发起的", "今天发起的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(1, moves.size)
        assertEquals("三天前的", moves.single().id)
        assertEquals("昨天发起的", moves.single().target?.id)
        assertEquals(false, moves.single().targetPinned)
        assertEquals(false, moves.single().below)
    }

    @Test
    fun fastJumpToLowerHalfOfFirstRowPlacesBelowFirst() {
        val moves = mutableListOf<SessionMoveParamsWire>()
        val runtime = show { moves += it }

        val firstBounds = compose.onNodeWithText("昨天发起的").getUnclippedBoundsInRoot()
        val thirdBounds = compose.onNodeWithText("三天前的").getUnclippedBoundsInRoot()
        val start =
            with(compose.density) {
                Offset(
                    ((thirdBounds.left + thirdBounds.right) / 2).toPx(),
                    ((thirdBounds.top + thirdBounds.bottom) / 2).toPx(),
                )
            }
        val targetY =
            with(compose.density) {
                (firstBounds.top + (firstBounds.bottom - firstBounds.top) * 0.75f).toPx()
            }
        compose.onRoot().performTouchInput { down(start) }
        compose.mainClock.advanceTimeBy(650L)
        compose.waitForIdle()
        compose.onRoot().performTouchInput {
            moveBy(Offset(0f, targetY - start.y), delayMillis = 16L)
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        compose.onRoot().performTouchInput { up() }
        advanceUi()
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf("昨天发起的", "三天前的", "今天发起的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(1, moves.size)
        assertEquals("三天前的", moves.single().id)
        assertEquals("昨天发起的", moves.single().target?.id)
        assertEquals(false, moves.single().targetPinned)
        assertEquals(true, moves.single().below)
    }

    @Test
    fun dragPastChatsHeaderWhenPinnedEmptyPinsSession() {
        val moves = mutableListOf<SessionMoveParamsWire>()
        val runtime = show { moves += it }

        val headerBounds = compose.onNodeWithText(Strings.sidebarChats()).getUnclippedBoundsInRoot()
        val secondBounds = compose.onNodeWithText("今天发起的").getUnclippedBoundsInRoot()
        val secondCenterY = (secondBounds.top + secondBounds.bottom) / 2
        val deltaPx = with(compose.density) { (headerBounds.top - secondCenterY).toPx() }

        holdAndDrag("今天发起的", deltaPx)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(setOf("今天发起的"), runtime.sessionList.pinnedKeys)
        assertEquals(1, moves.size)
        assertEquals("今天发起的", moves.single().id)
        assertNull(moves.single().target)
        assertEquals(true, moves.single().targetPinned)
    }

    @Test
    fun dragIntoExistingPinnedSectionAndDragOutToUnpin() {
        val items =
            listOf(
                session("置顶一", pinned = true),
                session("普通一"),
                session("普通二"),
            )
        val moves = mutableListOf<SessionMoveParamsWire>()
        val runtime = show(items) { moves += it }
        assertOrder(Strings.sidebarPinned(), "置顶一", Strings.sidebarChats(), "普通一", "普通二")

        val pinnedTop = compose.onNodeWithText("置顶一").getUnclippedBoundsInRoot().top
        val normalTwoTop = compose.onNodeWithText("普通二").getUnclippedBoundsInRoot().top
        val upDelta = with(compose.density) { (pinnedTop - normalTwoTop).toPx() } - 12f
        holdAndDrag("普通二", upDelta)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(setOf("置顶一", "普通二"), runtime.sessionList.pinnedKeys)
        assertEquals(1, moves.size)
        assertEquals("普通二", moves.single().id)
        assertEquals("置顶一", moves.single().target?.id)
        assertEquals(true, moves.single().targetPinned)
        assertEquals(false, moves.single().below)

        val pinOneTop = compose.onNodeWithText("置顶一").getUnclippedBoundsInRoot().top
        val normalOneBounds = compose.onNodeWithText("普通一").getUnclippedBoundsInRoot()
        val downDelta = with(compose.density) { (normalOneBounds.bottom - pinOneTop).toPx() } + 12f
        holdAndDrag("置顶一", downDelta)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(setOf("普通二"), runtime.sessionList.pinnedKeys)
        assertEquals(2, moves.size)
        assertEquals("置顶一", moves.last().id)
        assertEquals(false, moves.last().targetPinned)
    }

    @Test
    fun quickSwipeDoesNotStartDrag() {
        val moves = mutableListOf<SessionMoveParamsWire>()
        val runtime = show { moves += it }

        val firstTop = compose.onNodeWithText("昨天发起的").getUnclippedBoundsInRoot().top
        val thirdTop = compose.onNodeWithText("三天前的").getUnclippedBoundsInRoot().top
        val deltaPx = with(compose.density) { (firstTop - thirdTop).toPx() }

        holdAndDrag("三天前的", deltaPx, holdMillis = 40L)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf("昨天发起的", "今天发起的", "三天前的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(0, moves.size)
    }

    @Test
    fun cancelGestureDoesNotCommitReorderMove() {
        val moves = mutableListOf<SessionMoveParamsWire>()
        val runtime = show { moves += it }

        val firstTop = compose.onNodeWithText("昨天发起的").getUnclippedBoundsInRoot().top
        val thirdTop = compose.onNodeWithText("三天前的").getUnclippedBoundsInRoot().top
        val deltaPx = with(compose.density) { (firstTop - thirdTop).toPx() }

        holdAndDrag("三天前的", deltaPx, commit = false)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf("昨天发起的", "今天发起的", "三天前的"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(0, moves.size)
    }

    @Test
    fun streamlinedContextMenuAndCopyLinkInMoreSubmenu() {
        show()
        compose.onNodeWithText("昨天发起的").performTouchInput { longClick() }
        advanceUi()
        assertOrder(
            Strings.sidebarPin(),
            Strings.sidebarSelect(),
            Strings.sidebarEnd(),
            Strings.sidebarArchive(),
            Strings.componentsMore(),
        )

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
            yesterdayLink,
            cm.primaryClip?.getItemAt(0)?.text?.toString(),
        )
    }

    @Test
    fun pinnedGroupOmitsRowPinIcon() {
        val items = listOf(session("置顶一", pinned = true), session("普通对话"))
        show(items)
        assertOrder(Strings.sidebarPinned(), "置顶一", Strings.sidebarChats(), "普通对话")
        compose.onNodeWithContentDescription(Strings.sidebarPinnedMark()).assertDoesNotExist()
    }

    @Test
    fun statusMarkIsIconOnlyAndKeepsWaitingForCurrentSession() {
        val runtime = Fixtures.readyRuntime(app)
        val item = session("待审批会话")
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) {
                    TestSessionPane(
                        sessions = listOf(item),
                        currentSessionId = item.id,
                        statusOf = { SessionStatus(SessionStatus.Activity.Waiting) },
                    )
                }
            }
        }
        advanceUi()
        compose.onNodeWithText(Strings.sidebarStatusWaiting()).assertDoesNotExist()
        compose.onNodeWithText(Strings.sidebarStatusAnswering()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.sidebarStatusWaiting()).assertIsDisplayed()
    }
}
