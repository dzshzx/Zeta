package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SwarmDockAvatarSlotsTest {
    // 1220px @ 520dpi (density = 3.25f) 扣除左右 16dp 外边距后行宽为 1116px（或 12dp 外边距为 1142px）：
    // 单枚右侧待办圆标（8dp 间距 + 40dp 圆标 = 156px）使折叠态头像区净宽落入 6 槽（5 头像 + "+14"），
    // 而展开态全宽落入 7 槽（6 头像 + "+13"）。
    private val phoneDensity = Density(3.25f)

    @Test
    fun avatarCountStaysLockedAcrossExpandAndCollapseWidthFrames() {
        val laneWidthPx = 1142
        val singleBadgeSlotPx =
            with(phoneDensity) {
                (com.dzshzx.zeta.ui.components.ZetaSpacing.Sm.roundToPx() + 40.dp.roundToPx())
            }
        val collapsedDockWidthPx = laneWidthPx - singleBadgeSlotPx
        val collapsedContentMaxPx =
            collapsedSwarmContentMaxWidthPx(
                density = phoneDensity,
                collapsedDockMaxWidthPx = collapsedDockWidthPx,
            )
        val expandedContentPx =
            collapsedSwarmContentMaxWidthPx(
                density = phoneDensity,
                collapsedDockMaxWidthPx = laneWidthPx,
            )

        // 未加折叠上限时，全宽 868px 会多排 1 个头像（从 5 跳到 6，对应 "+14" -> "+13"）
        assertEquals(
            5,
            swarmAvatarShownCount(
                memberCount = 19,
                availableWidthPx = collapsedContentMaxPx,
                density = phoneDensity,
            ),
        )
        assertEquals(
            6,
            swarmAvatarShownCount(
                memberCount = 19,
                availableWidthPx = expandedContentPx,
                density = phoneDensity,
            ),
        )

        // 传入折叠态净宽上限后，展开/收起过渡全程每一帧均稳定保持 5 个头像（"+14"），零跳变
        for (liveContentPx in collapsedContentMaxPx..expandedContentPx step 13) {
            assertEquals(
                "liveContentPx=$liveContentPx",
                5,
                swarmAvatarShownCount(
                    memberCount = 19,
                    availableWidthPx = liveContentPx,
                    density = phoneDensity,
                    collapsedContentMaxWidthPx = collapsedContentMaxPx,
                ),
            )
        }
    }

    @Test
    fun badgeDisappearingWhileCollapsedOnlyAddsAvatarAfterSpaceOpens() {
        val laneWidthPx = 1142
        val singleBadgeSlotPx =
            with(phoneDensity) {
                (com.dzshzx.zeta.ui.components.ZetaSpacing.Sm.roundToPx() + 40.dp.roundToPx())
            }
        val narrowContentPx =
            collapsedSwarmContentMaxWidthPx(
                density = phoneDensity,
                collapsedDockMaxWidthPx = laneWidthPx - singleBadgeSlotPx,
            )
        val fullContentPx =
            collapsedSwarmContentMaxWidthPx(
                density = phoneDensity,
                collapsedDockMaxWidthPx = laneWidthPx,
            )

        // 待办完成退场后目标折叠上限放宽为全宽，但当前帧宽度尚未撑开前仍按实时可用宽裁剪不溢出
        assertEquals(
            5,
            swarmAvatarShownCount(
                memberCount = 19,
                availableWidthPx = narrowContentPx,
                density = phoneDensity,
                collapsedContentMaxWidthPx = fullContentPx,
            ),
        )
        assertEquals(
            6,
            swarmAvatarShownCount(
                memberCount = 19,
                availableWidthPx = fullContentPx,
                density = phoneDensity,
                collapsedContentMaxWidthPx = fullContentPx,
            ),
        )
    }

    @Test
    fun allMembersFitWithoutOverflowCounterWhenCountWithinSlots() {
        val contentPx = with(phoneDensity) { 220.dp.roundToPx() } // 6 槽
        assertEquals(
            6,
            swarmAvatarShownCount(
                memberCount = 6,
                availableWidthPx = contentPx,
                density = phoneDensity,
            ),
        )
        assertEquals(
            4,
            swarmAvatarShownCount(
                memberCount = 4,
                availableWidthPx = contentPx,
                density = phoneDensity,
            ),
        )
        assertEquals(
            0,
            swarmAvatarShownCount(
                memberCount = 0,
                availableWidthPx = contentPx,
                density = phoneDensity,
            ),
        )
    }

    @Test
    fun completedBadgesWhileCrewActiveDoNotReviveOnCrewExit() {
        val retainer = LaneSummaryRetainer()
        val activeTodos =
            TodoList(
                listOf(
                    TodoEntry("1", "阶段一", "正在做阶段一", TodoStatus.InProgress),
                ),
            )
        val withTodo =
            ComposerStatusSummary(
                agents = null,
                background = null,
                todos = activeTodos,
                todoPosition = 1,
                todoSummary = "正在做阶段一",
            )
        val empty =
            ComposerStatusSummary(
                agents = null,
                background = null,
                todos = null,
                todoPosition = 0,
                todoSummary = "",
            )

        // 1. 协同与待办同时活跃
        assertEquals(
            activeTodos,
            retainer.resolve(withTodo, laneVisible = true).todos,
        )
        // 2. 待办先完成，协同仍活跃（laneVisible = true）
        assertNull(retainer.resolve(empty, laneVisible = true).todos)
        // 3. 协同随后结束进入退场过渡（laneVisible = false）：不得复活已完成的旧待办圆标
        assertNull(retainer.resolve(empty, laneVisible = false).todos)
        // 4. 若待办与整条状态栏同帧结束（laneVisible 直接从 true 变 false），则保留最后一帧摘要供退场淡出
        assertEquals(
            activeTodos,
            retainer.resolve(withTodo, laneVisible = true).todos,
        )
        assertEquals(
            activeTodos,
            retainer.resolve(empty, laneVisible = false).todos,
        )
    }
}
