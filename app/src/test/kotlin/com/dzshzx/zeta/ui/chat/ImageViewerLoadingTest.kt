package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.hasProgressBarRangeInfo
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import com.dzshzx.zeta.core.CoreImage
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.Json
import org.junit.Assert.assertTrue
import org.junit.Test

class ImageViewerLoadingTest : ComposeUiTest() {
    private val tag = UUID.randomUUID().toString().take(8)

    private fun runViewerCase(reply: String?): Unit {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCore("conv.image") {
                started.countDown()
                release.await(10, TimeUnit.SECONDS)
                Json.parseToJsonElement(reply ?: "{}")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val ref = CoreImage(conv = "c-$tag", image = "img-$tag-${reply != null}")
        ImageStore.clearMemory()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ImageViewer(refs = listOf(ref), start = 0, onDismiss = {})
                }
            }
        }
        assertTrue("应发起图片加载请求", started.await(5, TimeUnit.SECONDS))
        compose.waitForIdle()
        compose
            .onAllNodes(hasProgressBarRangeInfo(ProgressBarRangeInfo.Indeterminate))
            .assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatImageUnavailable()).assertCountEquals(0)

        release.countDown()
        if (reply != null) {
            awaitMain(10_000) {
                compose
                    .onAllNodesWithContentDescription(Strings.chatImage())
                    .fetchSemanticsNodes()
                    .isNotEmpty()
            }
            compose
                .onAllNodes(hasProgressBarRangeInfo(ProgressBarRangeInfo.Indeterminate))
                .assertCountEquals(0)
            compose.onAllNodesWithText(Strings.chatImageUnavailable()).assertCountEquals(0)
        } else {
            awaitMain(10_000) {
                compose
                    .onAllNodesWithText(Strings.chatImageUnavailable())
                    .fetchSemanticsNodes()
                    .isNotEmpty()
            }
            compose
                .onAllNodes(hasProgressBarRangeInfo(ProgressBarRangeInfo.Indeterminate))
                .assertCountEquals(0)
        }
    }

    @Test
    fun addingAnImageKeepsCurrentExportAvailable() {
        val transport =
            InMemoryHubTransport().onCore("conv.image") {
                Json.parseToJsonElement("""{"media_type":"image/png","data":"$PNG"}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val first = CoreImage(conv = "c-$tag", image = "first-$tag")
        val refs = mutableStateOf(listOf(first))
        ImageStore.clearMemory()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ImageViewer(refs = refs.value, start = 0, onDismiss = {})
                }
            }
        }
        awaitMain(10_000) {
            compose
                .onAllNodesWithContentDescription(Strings.chatImage())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.waitForIdle()
        fun checkExport() {
            compose.onNodeWithContentDescription(Strings.chatSaveToGallery()).assertIsEnabled()
            compose.onNodeWithContentDescription(Strings.chatShare()).assertIsEnabled()
        }
        checkExport()
        ImageStore.clearMemory()
        refs.value = listOf(first, first.copy(image = "second-$tag"))
        compose.waitForIdle()
        compose.onAllNodesWithText("1 / 2").assertCountEquals(1)
        checkExport()
    }

    @Test
    fun showsLoadingIndicatorThenImageWhenLoaded() {
        runViewerCase("""{"media_type":"image/png","data":"$PNG"}""")
    }

    @Test
    fun showsLoadingIndicatorThenUnavailableWhenFailed() {
        runViewerCase(null)
    }

    private companion object {
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
