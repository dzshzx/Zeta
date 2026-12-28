package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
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
}
