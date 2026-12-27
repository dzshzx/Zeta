package com.dzshzx.zeta.ui.chat

import android.os.Looper
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.withTestDir
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.LocalScaffoldExtraDialogs
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf
import top.yukonga.miuix.kmp.basic.Text

class FilePreviewHostStackTest : ComposeUiTest(motionScale = 1f) {
    private fun stepClock(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    private fun settleClock() {
        stepClock(1200)
        stepClock(32)
    }

    private fun sampleDiff(path: String = "/srv/a.kt"): FileDiff =
        FileDiff(
            created = false,
            path = path,
            numbered = true,
            hunks =
                listOf(
                    DiffHunk(
                        listOf(
                            DiffLine(
                                kind = DiffKind.Added,
                                text = "val diffLine = 1",
                                newLine = 1,
                            ),
                        ),
                    ),
                ),
        )

    @Test
    fun reopeningSameSlotMidExitShowsNewPayloadImmediatelyAndNeverFlashesOldPayload() {
        withTestDir("preview-reopen-mid-exit") { dir ->
            val docA = File(dir, "old.txt").apply { writeText("AlphaOldContent") }
            val docB = File(dir, "new.txt").apply { writeText("BetaNewContent") }
            val targetA =
                RemoteDocumentTarget(
                    title = "old.txt",
                    backend = Fixtures.workstation.id,
                    path = "",
                    size = docA.length(),
                    kind = ArtifactKind.TEXT,
                    localFile = docA,
                )
            val targetB =
                RemoteDocumentTarget(
                    title = "new.txt",
                    backend = Fixtures.workstation.id,
                    path = "",
                    size = docB.length(),
                    kind = ArtifactKind.TEXT,
                    localFile = docB,
                )

            lateinit var host: FilePreviewHostState
            compose.mainClock.autoAdvance = false
            compose.setContent {
                ZetaTheme(darkTheme = false) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    CompositionLocalProvider(LocalFilePreviewHost provides host) {
                        Box(Modifier.fillMaxSize()) { FilePreviewOverlays(host) }
                    }
                }
            }
            stepClock(200)

            compose.runOnIdle { host.openDocument = targetA }
            awaitNodes(hasText("AlphaOldContent"))
            settleClock()
            assertTrue("进场静止后应标记遮挡底层", host.occludesUnderlying)

            // 触发关闭并推进到退场动画中段：旧载荷在 exitingPayloads 中保活，同时立即解除底层遮挡
            compose.runOnIdle { host.openDocument = null }
            stepClock(32)
            assertNull(host.openDocument)
            assertFalse(host.hasOverlayOpen)
            assertTrue("退场中段应仍处于可见覆层", host.hasVisibleOverlay)
            assertFalse("退场开始应立刻解除遮挡", host.occludesUnderlying)
            assertEquals(
                "old.txt",
                host.displayPayload<RemoteDocumentTarget>(PreviewKind.Document)?.title,
            )

            // 冗余再次置空不得抹掉退场期旧载荷
            compose.runOnIdle { host.openDocument = null }
            assertEquals(
                "old.txt",
                host.displayPayload<RemoteDocumentTarget>(PreviewKind.Document)?.title,
            )

            // 退场途中用新载荷重开同槽：立刻切换为新载荷，绝不闪旧载荷
            compose.runOnIdle { host.openDocument = targetB }
            stepClock(16)
            assertEquals(
                "new.txt",
                host.displayPayload<RemoteDocumentTarget>(PreviewKind.Document)?.title,
            )
            assertEquals(listOf(PreviewKind.Document), host.stackPages)
            awaitNodes(hasText("BetaNewContent"))
            settleClock()
            compose.onNodeWithText("BetaNewContent").assertIsDisplayed()
            compose.onNodeWithText("AlphaOldContent").assertDoesNotExist()
            assertTrue(host.occludesUnderlying)

            // 退场彻底结束后，shownPages 与 exitingPayloads 均应清空
            compose.runOnIdle { host.openDocument = null }
            settleClock()
            assertFalse(host.hasOverlayOpen)
            assertFalse(host.hasVisibleOverlay)
            assertTrue(host.shownPages.isEmpty())
            assertNull(host.displayPayload<RemoteDocumentTarget>(PreviewKind.Document))
        }
    }

    @Test
    fun firstOpenAnimatesBecauseSlideInPageStackStaysMounted() {
        lateinit var host: FilePreviewHostState
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                host = rememberFilePreviewHost(Fixtures.workstation.id)
                Box(Modifier.fillMaxSize()) { FilePreviewOverlays(host) }
            }
        }
        stepClock(200)

        compose.runOnIdle { host.openDiff = sampleDiff() }
        stepClock(16)
        assertTrue(host.hasOverlayOpen)
        assertTrue(host.hasVisibleOverlay)
        assertFalse("常驻 SlideInPageStack 首次打开应进入滑入动画而非跳过直达静止态", host.occludesUnderlying)

        settleClock()
        assertTrue("滑入动画结束后应落定并遮挡底层", host.occludesUnderlying)
    }

    @Test
    fun closingNeverShownSlotDoesNotLeakExitingPayloadAndDisposeClearsTracking() {
        withTestDir("preview-dispose-tracking") { dir ->
            val docFile = File(dir, "doc.txt").apply { writeText("ActiveDoc") }
            val docTarget =
                RemoteDocumentTarget(
                    title = "doc.txt",
                    backend = Fixtures.workstation.id,
                    path = "",
                    size = docFile.length(),
                    kind = ArtifactKind.TEXT,
                    localFile = docFile,
                )
            lateinit var host: FilePreviewHostState
            var overlaysMounted by mutableStateOf(true)
            compose.mainClock.autoAdvance = false
            compose.setContent {
                ZetaTheme(darkTheme = false) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    Box(Modifier.fillMaxSize()) {
                        if (overlaysMounted) FilePreviewOverlays(host)
                    }
                }
            }
            stepClock(200)

            // 从未进入 shownPages 的槽位开关不得残留 exitingPayloads
            compose.runOnIdle {
                host.openDiff = sampleDiff("/srv/never-shown.kt")
                host.openDiff = null
            }
            assertNull(host.displayPayload<FileDiff>(PreviewKind.Diff))
            assertFalse(host.hasVisibleOverlay)

            // 宿主离树（DisposableEffect.onDispose）应清空 shownPages、exitingPayloads 与
            // settledOpaquePages
            compose.runOnIdle {
                host.openDiff = sampleDiff("/srv/active.kt")
                host.openDocument = docTarget
            }
            awaitNodes(hasText("ActiveDoc"))
            settleClock()
            assertTrue(host.occludesUnderlying)

            compose.runOnIdle { host.openDocument = null }
            stepClock(32)
            assertEquals(
                "doc.txt",
                host.displayPayload<RemoteDocumentTarget>(PreviewKind.Document)?.title,
            )
            assertTrue("下层 Diff 仍静止可见，应继续遮挡底层", host.occludesUnderlying)

            compose.runOnIdle { overlaysMounted = false }
            stepClock(32)
            assertTrue(host.shownPages.isEmpty())
            assertNull(host.displayPayload<RemoteDocumentTarget>(PreviewKind.Document))
            assertFalse("离树后应清空 settledOpaquePages，即使 openDiff 仍在状态对象中", host.occludesUnderlying)
        }
    }

    @Test
    fun nestedMiuixPageScaffoldConsumesLocalScaffoldExtraDialogsOnce() {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalScaffoldExtraDialogs provides { Text("ScopedExtraDialogMarker") },
                ) {
                    MiuixPageScaffold(title = "Outer", onBack = {}) {
                        MiuixPageScaffold(title = "Inner", onBack = {}) {
                            Text("InnerContent")
                        }
                    }
                }
            }
        }
        stepClock(200)
        compose.onNodeWithText("InnerContent").assertIsDisplayed()
        assertEquals(
            "嵌套 MiuixPageScaffold 不得重复渲染 LocalScaffoldExtraDialogs",
            1,
            compose.onAllNodes(hasText("ScopedExtraDialogMarker")).fetchSemanticsNodes().size,
        )
    }
}
