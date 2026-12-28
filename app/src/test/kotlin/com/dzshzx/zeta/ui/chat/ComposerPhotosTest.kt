package com.dzshzx.zeta.ui.chat

import android.graphics.Bitmap
import android.net.Uri
import androidx.activity.ComponentDialog
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import androidx.core.app.ActivityOptionsCompat
import com.dzshzx.zeta.core.CameraPhotos
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.io.File
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowDialog

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComposerPhotosTest : ComposeUiTest() {
    private class UploadRecorder {
        val uploaded = LinkedBlockingQueue<String>()
        val removed = LinkedBlockingQueue<String>()

        fun install(transport: InMemoryHubTransport): UploadRecorder = apply {
            transport
                .onCall("composer.upload") { params ->
                    val name = params.str("name").orEmpty()
                    val path = "/home/zeta/.cache/zeta-dev/files/${uploaded.size}/$name"
                    uploaded.put(path)
                    buildJsonObject { put("path", path) }
                }
                .onCall("composer.remove_upload") { params ->
                    removed.put(params.str("path").orEmpty())
                    InMemoryHubTransport.OK_REPLY
                }
        }
    }

    private class PickerRegistry : ActivityResultRegistry() {
        val photoRequests = LinkedBlockingQueue<Pair<Int, Uri>>()
        val mediaRequests = LinkedBlockingQueue<Pair<Int, PickVisualMediaRequest>>()

        override fun <I, O> onLaunch(
            requestCode: Int,
            contract: ActivityResultContract<I, O>,
            input: I,
            options: ActivityOptionsCompat?,
        ) {
            when (input) {
                is Uri -> photoRequests.put(requestCode to input)
                is PickVisualMediaRequest -> mediaRequests.put(requestCode to input)
                else -> error("unexpected launch input: $input")
            }
        }
    }

    private val pickers = PickerRegistry()

    private fun show(): Pair<ZetaRuntime, UploadRecorder> {
        val recorder = UploadRecorder()
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .also(InMemoryDraftServer()::install)
                .also(recorder::install)
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val owner =
            object : ActivityResultRegistryOwner {
                override val activityResultRegistry: ActivityResultRegistry = pickers
            }
        compose.setContent {
            ProvideAppModules(runtime, LocalActivityResultRegistryOwner provides owner) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        return runtime to recorder
    }

    private fun png(): ByteArray {
        val bitmap = Bitmap.createBitmap(8, 8, Bitmap.Config.ARGB_8888)
        bitmap.eraseColor(0xFF3D7BF7.toInt())
        return java.io
            .ByteArrayOutputStream()
            .also {
                bitmap.compress(Bitmap.CompressFormat.PNG, 100, it)
            }
            .toByteArray()
    }

    private fun thumbnails(name: Regex): Int =
        compose
            .onAllNodes(
                SemanticsMatcher("缩略图 $name") { node ->
                    node.config
                        .getOrElseNullable(
                            androidx.compose.ui.semantics.SemanticsProperties.ContentDescription,
                        ) {
                            null
                        }
                        ?.any { name.matches(it) } == true
                },
            )
            .fetchSemanticsNodes()
            .size

    private fun viewerOpen() =
        compose
            .onAllNodesWithContentDescription(Strings.chatSaveToGallery())
            .fetchSemanticsNodes()
            .isNotEmpty()

    private fun backInViewer() = compose.runOnUiThread {
        (ShadowDialog.getLatestDialog() as ComponentDialog).onBackPressedDispatcher.onBackPressed()
    }

    private fun removeAndExpect(recorder: UploadRecorder, path: String) {
        compose.onNodeWithContentDescription(Strings.composerRemove()).performClick()
        assertEquals(path, recorder.removed.poll(10, TimeUnit.SECONDS))
        compose.onAllNodesWithContentDescription(Strings.composerRemove()).assertCountEquals(0)
    }

    @Test
    fun sharedImageOpensInViewerAndStaysUntilRemoved() {
        val (runtime, recorder) = show()
        val file = File(app.filesDir, NAME).apply { writeBytes(png()) }
        compose.runOnUiThread {
            runtime.conversations.offerIntake(
                Intake(IntakeSource.Share, uris = listOf(Uri.fromFile(file).toString())),
            )
        }
        val shown = Regex(Regex.escape(NAME))
        awaitMain(10_000) { thumbnails(shown) == 1 }

        compose.onNodeWithContentDescription(NAME).performClick()
        awaitMain(10_000) { viewerOpen() }
        backInViewer()
        awaitMain(10_000) { !viewerOpen() }
        assertEquals("返回后缩略图还在输入栏", 1, thumbnails(shown))

        val path = recorder.uploaded.poll(10, TimeUnit.SECONDS)!!
        removeAndExpect(recorder, path)
        assertEquals(0, thumbnails(shown))
    }

    @Test
    fun cancelledPhotoLeavesNothingAndTakenPhotoIsAttached() {
        val (_, recorder) = show()
        val photos = File(app.cacheDir, CameraPhotos.DIR)
        val taken = Regex("""IMG_\d{8}_\d{6}\.jpg""")

        compose.onNodeWithContentDescription(Strings.composerAttach()).performClick()
        compose.tap(Strings.composerMenuCamera())
        val (cancelled, target) = pickers.photoRequests.poll(10, TimeUnit.SECONDS)!!
        File(photos, target.lastPathSegment!!).writeBytes(ByteArray(0))
        compose.runOnUiThread { pickers.dispatchResult(cancelled, false) }
        compose.waitForIdle()
        assertFalse("取消的照片文件删掉了", File(photos, target.lastPathSegment!!).exists())
        compose.onAllNodesWithContentDescription(Strings.composerRemove()).assertCountEquals(0)
        assertTrue(recorder.uploaded.isEmpty())

        compose.onNodeWithContentDescription(Strings.composerAttach()).performClick()
        compose.tap(Strings.composerMenuCamera())
        val (shot, photo) = pickers.photoRequests.poll(10, TimeUnit.SECONDS)!!
        app.contentResolver.openOutputStream(photo)!!.use { it.write(png()) }
        compose.runOnUiThread { pickers.dispatchResult(shot, true) }
        awaitMain(10_000) { thumbnails(taken) == 1 }
        val path = recorder.uploaded.poll(10, TimeUnit.SECONDS)!!
        assertEquals(photo.lastPathSegment, path.substringAfterLast('/'))

        removeAndExpect(recorder, path)
        assertEquals(0, thumbnails(taken))
    }

    @Test
    fun mediaMenuPicksImagesAndVideosAndPickedVideoOpensPreviewPage() {
        val (_, recorder) = show()
        val videoFile = File(app.filesDir, VIDEO_NAME).apply { writeBytes(ByteArray(32)) }
        val shown = Regex(Regex.escape(VIDEO_NAME))

        compose.onNodeWithContentDescription(Strings.composerAttach()).performClick()
        compose.tap(Strings.composerMenuMedia())
        val (requestCode, request) = pickers.mediaRequests.poll(10, TimeUnit.SECONDS)!!
        assertEquals(ActivityResultContracts.PickVisualMedia.ImageAndVideo, request.mediaType)

        compose.runOnUiThread {
            pickers.dispatchResult(requestCode, listOf(Uri.fromFile(videoFile)))
        }
        awaitMain(10_000) { thumbnails(shown) == 1 }
        val path = recorder.uploaded.poll(10, TimeUnit.SECONDS)!!
        assertEquals(VIDEO_NAME, path.substringAfterLast('/'))

        compose.onNodeWithContentDescription(VIDEO_NAME).performClick()
        awaitNodes(hasText(VIDEO_NAME))
        awaitNodes(hasText(Strings.filePreviewVideoBadge(), substring = true))
        compose
            .onNodeWithContentDescription(Strings.commonBack())
            .assertIsDisplayed()
            .performClick()
        awaitMain(10_000) {
            compose
                .onAllNodes(hasContentDescription(Strings.commonBack()))
                .fetchSemanticsNodes()
                .isEmpty()
        }
        assertEquals("返回后视频缩略图还在输入栏", 1, thumbnails(shown))

        removeAndExpect(recorder, path)
        assertEquals(0, thumbnails(shown))
    }

    @Test
    fun multipleSharedImagesSwipeAcrossFullDraftGroupInViewer() {
        val (runtime, recorder) = show()
        val files =
            (1..3).map { idx ->
                File(app.filesDir, "zeta-g$idx.png").apply { writeBytes(png()) }
            }
        compose.runOnUiThread {
            runtime.conversations.offerIntake(
                Intake(IntakeSource.Share, uris = files.map { Uri.fromFile(it).toString() }),
            )
        }
        awaitMain(10_000) { thumbnails(Regex("""zeta-g[123]\.png""")) == 3 }
        repeat(3) { org.junit.Assert.assertNotNull(recorder.uploaded.poll(10, TimeUnit.SECONDS)) }

        compose.onNodeWithContentDescription("zeta-g2.png").performClick()
        awaitMain(10_000) {
            viewerOpen() &&
                compose.onAllNodesWithText("2 / 3").fetchSemanticsNodes().isNotEmpty() &&
                compose
                    .onAllNodesWithContentDescription(Strings.chatImage())
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }

        compose.onNode(isDialog()).performTouchInput { swipeLeft() }
        awaitMain(10_000) {
            compose.onAllNodesWithText("3 / 3").fetchSemanticsNodes().isNotEmpty() &&
                compose
                    .onAllNodesWithContentDescription(Strings.chatImage())
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }

        compose.onNode(isDialog()).performTouchInput { swipeRight() }
        awaitMain(10_000) {
            compose.onAllNodesWithText("2 / 3").fetchSemanticsNodes().isNotEmpty() &&
                compose
                    .onAllNodesWithContentDescription(Strings.chatImage())
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }

        backInViewer()
        awaitMain(10_000) { !viewerOpen() }
    }

    private companion object {
        const val NAME = "zeta-composer-view.png"
        const val VIDEO_NAME = "zeta-composer-clip.mp4"
    }
}
