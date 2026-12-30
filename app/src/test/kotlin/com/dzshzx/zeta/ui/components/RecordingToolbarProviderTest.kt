package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.text.contextmenu.data.TextContextMenuData
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuItem
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuKeys
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuDataProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.LayoutCoordinates
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestCoroutineScheduler
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class RecordingToolbarProviderTest {
    @Test
    fun delayedCancellationOfPreviousSessionDoesNotClearUndispatchedReplacementWithSameProvider() {
        val scheduler = TestCoroutineScheduler()
        val scope = CoroutineScope(SupervisorJob() + StandardTestDispatcher(scheduler))
        val toolbar = RecordingToolbarProvider()
        var copied = 0
        val menuData =
            TextContextMenuData(
                listOf(
                    TextContextMenuItem(
                        key = TextContextMenuKeys.CopyKey,
                        label = "复制",
                        leadingIcon = 0,
                        onClick = {
                            copied++
                            close()
                        },
                    ),
                ),
            )
        // Compose 的 TextContextMenuToolbarHandlerNode 每次 show() 都传入同一个 this 实例并以 UNDISPATCHED 启动。
        val reusedNodeProvider =
            object : TextContextMenuDataProvider {
                override fun position(destinationCoordinates: LayoutCoordinates): Offset =
                    Offset.Zero

                override fun contentBounds(destinationCoordinates: LayoutCoordinates): Rect =
                    Rect.Zero

                override fun data(): TextContextMenuData = menuData
            }

        val firstJob =
            scope.launch(start = CoroutineStart.UNDISPATCHED) {
                toolbar.showTextContextMenu(reusedNodeProvider)
            }
        assertTrue(toolbar.hasCopy)

        // 同帧内 SelectionManager 先 hide() 异步取消旧任务，紧接着 Final 阶段重新 show() 同步进入新会话。
        firstJob.cancel()
        val secondJob =
            scope.launch(start = CoroutineStart.UNDISPATCHED) {
                toolbar.showTextContextMenu(reusedNodeProvider)
            }
        assertTrue(toolbar.hasCopy)

        // 调度器排空 firstJob 的取消恢复与 finally 清理，不得误清空已生效的 secondJob 会话。
        scheduler.runCurrent()
        assertTrue("旧会话延迟执行的 finally 不得误清复用同一 provider 的新会话", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        scheduler.runCurrent()
        assertFalse(secondJob.isActive)
        assertFalse(toolbar.hasCopy)
        assertTrue(copied == 1)
    }
}
