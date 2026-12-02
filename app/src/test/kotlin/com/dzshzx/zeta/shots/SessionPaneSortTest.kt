package com.dzshzx.zeta.shots

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

/** 侧栏的分组（「今天 / 更早」照中枢标的 today，手动排序是「对话」一组，先后照推来的）、调整顺序模式以及精简后的长按菜单。不出图，合入前检查照跑。 */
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

    private fun show(sort: SessionSort): ConversationHub {
        val hub = Fixtures.readyHub(app)
        hub.sessionList.setSort(sort)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) { PaneShot(sessions) }
        }
        settle()
        return hub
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
        compose.onNodeWithText(Strings.sidebarReorderShort()).assertIsDisplayed()
    }

    @Test
    fun sortButtonSwitchesTheOrderAndEntersReorderMode() {
        val hub = show(SessionSort.Replied)
        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarSort()))
        compose.tap(Strings.sidebarSortManual())
        settle()
        assertEquals(SessionSort.Manual, hub.sessionList.sort)
        assertOrder(Strings.sidebarChats(), "昨天发起的", "今天发起的", "三天前的")

        compose.tap(Strings.sidebarReorderShort())
        settle()
        compose.onNodeWithText(Strings.sidebarReorder()).assertIsDisplayed()
        compose.onNodeWithText(Strings.commonDone()).assertIsDisplayed()
        assertEquals(
            3,
            compose
                .onAllNodesWithContentDescription(Strings.sidebarReorderHandle())
                .fetchSemanticsNodes()
                .size,
        )

        compose.tap(Strings.commonDone())
        settle()
        compose.onNodeWithText(Strings.sidebarReorderShort()).assertIsDisplayed()

        // 进入多选模式后应隐藏「调整」入口，避免无效闪烁
        compose.onNodeWithText("昨天发起的").performTouchInput { longClick() }
        settle()
        compose.tap(Strings.componentsMore())
        compose.tap(Strings.sidebarSelect())
        assertEquals(
            0,
            compose
                .onAllNodesWithContentDescription(Strings.sidebarReorderHandle())
                .fetchSemanticsNodes()
                .size,
        )
        compose.onNodeWithText(Strings.sidebarReorderShort()).assertDoesNotExist()
    }

    @Test
    fun streamlinedContextMenuAndCopyLinkInMoreSubmenu() {
        show(SessionSort.Replied)
        compose.onNodeWithText("昨天发起的").performTouchInput { longClick() }
        settle()
        // 主菜单：置顶、重命名、归档、结束 | 更多
        compose.onNodeWithText(Strings.sidebarPin()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarRename()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarArchive()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarEnd()).assertIsDisplayed()
        compose.onNodeWithText(Strings.componentsMore()).assertIsDisplayed()

        // 展开二级菜单「更多」：选择、复制链接、导出、分享 | 删除
        compose.tap(Strings.componentsMore())
        compose.onNodeWithText(Strings.sidebarSelect()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarCopyLink()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarExport()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarShare()).assertIsDisplayed()
        compose.onNodeWithText(Strings.sidebarDelete()).assertIsDisplayed()

        compose.tap(Strings.sidebarCopyLink())
        val cm = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals(
            "Claude Code conversation 昨天发起的\ncwd: /w",
            cm.primaryClip?.getItemAt(0)?.text?.toString(),
        )
    }
}
