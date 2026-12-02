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
import java.util.Calendar
import org.junit.Assert.assertEquals
import org.junit.Test

/** 侧栏的三种排法（「最新回答」「发起时间」「手动排序」）、调整顺序模式以及精简后的长按菜单。不出图，合入前检查照跑。 */
class SessionPaneSortTest : ShotTest() {
    private val todayStart =
        Calendar.getInstance()
            .apply {
                set(Calendar.HOUR_OF_DAY, 0)
                set(Calendar.MINUTE, 0)
                set(Calendar.SECOND, 0)
                set(Calendar.MILLISECOND, 0)
            }
            .timeInMillis

    private val day = 86_400_000L
    private val minute = 60_000L

    private fun session(
        title: String,
        created: Long,
        replied: Long,
        updated: Long,
        rank: Double = created.toDouble(),
        sessionLink: String = "",
    ) =
        SessionSummary(
            title,
            "/home/u/.claude/projects/-w/$title.jsonl",
            "/w",
            title,
            "",
            updated,
            created = created,
            replied = replied,
            rank = rank,
            sessionLink = sessionLink,
        )

    /** 昨天发起、今天才回答；今天发起、回答得比它早；三天前发起和回答、但工具结果今天刚写过（updated 最新）且手动 rank 最高。 */
    private val sessions =
        listOf(
            session(
                "昨天发起的",
                created = todayStart - day,
                replied = todayStart + 30 * minute,
                updated = todayStart + 31 * minute,
                rank = 200.0,
                sessionLink = "Claude Code conversation 昨天发起的\ncwd: /w",
            ),
            session(
                "今天发起的",
                created = todayStart + 5 * minute,
                replied = todayStart + 10 * minute,
                updated = todayStart + 10 * minute,
                rank = 100.0,
            ),
            session(
                "三天前的",
                created = todayStart - 3 * day,
                replied = todayStart - 3 * day,
                updated = todayStart + 40 * minute,
                rank = 300.0,
            ),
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
    fun latestReplyGroupsByReplyTime() {
        show(SessionSort.Replied)
        assertOrder("今天", "昨天发起的", "今天发起的", "更早", "三天前的")
    }

    @Test
    fun dateCreatedGroupsByCreationTime() {
        show(SessionSort.Created)
        assertOrder("今天", "今天发起的", "更早", "昨天发起的", "三天前的")
    }

    @Test
    fun manualSortGroupsIntoChatsAndOrdersByRank() {
        show(SessionSort.Manual)
        assertOrder(Strings.sidebarChats(), "三天前的", "昨天发起的", "今天发起的")
        compose.onNodeWithText(Strings.sidebarReorderShort()).assertIsDisplayed()
    }

    @Test
    fun sortButtonSwitchesTheOrderAndEntersReorderMode() {
        val hub = show(SessionSort.Replied)
        compose.tapNode(compose.onNodeWithContentDescription(Strings.sidebarSort()))
        compose.tap(Strings.sidebarSortManual())
        settle()
        assertEquals(SessionSort.Manual, hub.sessionList.sort)
        assertOrder(Strings.sidebarChats(), "三天前的", "昨天发起的", "今天发起的")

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
