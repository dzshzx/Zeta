package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证全屏看图双指缩放松手时消费后续单指残留移动与抬起，避免误翻页或误触发单击。 */
class ImageViewerPinchGestureTest : ComposeUiTest() {
    @Test
    fun pinchReleaseWithLingeringFingerDoesNotTapOrSwipePage() {
        var tapCount = 0
        var settledPage = 0
        val zoom = ZoomState()
        compose.setContent {
            val pager = rememberPagerState(initialPage = 0) { 3 }
            settledPage = pager.currentPage
            Box(
                modifier =
                    Modifier.fillMaxSize()
                        .pointerInput(pager) { pinchGestures { zoom } }
                        .testTag("viewer-root"),
            ) {
                HorizontalPager(
                    state = pager,
                    modifier = Modifier.fillMaxSize(),
                    userScrollEnabled = !zoom.zoomed,
                ) {
                    Box(
                        Modifier.fillMaxSize().pointerInput(Unit) {
                            detectTapGestures(onTap = { tapCount++ })
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        // 双指按下并捏合（缩放到 1.0 附近让 settle 落回原大），松开一指后另一指大幅左滑再抬起
        compose.onNodeWithTag("viewer-root").performTouchInput {
            down(0, Offset(center.x - 100f, center.y))
            down(1, Offset(center.x + 100f, center.y))
            moveTo(0, Offset(center.x - 102f, center.y))
            moveTo(1, Offset(center.x + 102f, center.y))
            up(1)
            moveTo(0, Offset(center.x - 320f, center.y))
            up(0)
        }
        compose.waitForIdle()

        assertEquals("双指缩放松手不应触发单击", 0, tapCount)
        assertEquals("双指缩放松手后的单指残留移动不应触发翻页", 0, settledPage)
    }

    @Test
    fun singleTapStillInvokesOnTap() {
        var tapCount = 0
        compose.setContent {
            val zoom = remember { ZoomState() }
            Box(
                modifier =
                    Modifier.fillMaxSize()
                        .pointerInput(Unit) { pinchGestures { zoom } }
                        .testTag("viewer-tap"),
            ) {
                Box(
                    Modifier.fillMaxSize().pointerInput(Unit) {
                        detectTapGestures(onTap = { tapCount++ })
                    },
                )
            }
        }
        compose.waitForIdle()

        compose.onNodeWithTag("viewer-tap").performTouchInput {
            down(center)
            up()
        }
        compose.waitForIdle()

        assertTrue("单指轻点仍应触发 onTap (tapCount=$tapCount)", tapCount == 1)
    }
}
