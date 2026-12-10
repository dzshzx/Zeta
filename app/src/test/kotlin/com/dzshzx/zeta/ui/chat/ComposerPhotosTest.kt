package com.dzshzx.zeta.ui.chat

import android.graphics.Bitmap
import android.net.Uri
import androidx.activity.ComponentDialog
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.contract.ActivityResultContract
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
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

/**
 * 输入栏里待发的图片：分享来的一张点缩略图全屏看、返回后还在输入栏；附件菜单「拍照」交给相机，取消了输入栏里不多东西、照片文件删掉，
 * 拍成了照片进输入栏；从输入栏移除时，复制进主机的那份经中枢删掉。相机由测试接手（换掉界面的 ActivityResultRegistry），真的系统相机打开、
 * 拍照在模拟器上验（devicetest 的 ComposerCameraTest）。
 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComposerPhotosTest : ComposeUiTest() {
    /** 记下经中枢 `composer.upload` / `composer.remove_upload` 上传与删除的文件路径。 */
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

    /** 接手相机：记下交给它的地址，由测试决定拍没拍成。 */
    private class Camera : ActivityResultRegistry() {
        val requests = LinkedBlockingQueue<Pair<Int, Uri>>()

        override fun <I, O> onLaunch(
            requestCode: Int,
            contract: ActivityResultContract<I, O>,
            input: I,
            options: ActivityOptionsCompat?,
        ) {
            requests.put(requestCode to input as Uri)
        }
    }

    private val camera = Camera()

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
                override val activityResultRegistry: ActivityResultRegistry = camera
            }
        compose.setContent {
            ProvideAppModules(runtime, LocalActivityResultRegistryOwner provides owner) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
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

    /** 缩略图（说明是文件名）有几张：缩小图做好之前输入栏里是带文件名的小标签，不算。 */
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

    /** 按返回键：看大图是个 Compose 的 Dialog，返回键交给它的窗口。 */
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

        // 取消：输入栏里什么也没多，交给相机的那个文件删掉了
        compose.onNodeWithContentDescription(Strings.composerAttach()).performClick()
        compose.tap(Strings.composerMenuCamera())
        val (cancelled, target) = camera.requests.poll(10, TimeUnit.SECONDS)!!
        File(photos, target.lastPathSegment!!).writeBytes(ByteArray(0))
        compose.runOnUiThread { camera.dispatchResult(cancelled, false) }
        compose.waitForIdle()
        assertFalse("取消的照片文件删掉了", File(photos, target.lastPathSegment!!).exists())
        compose.onAllNodesWithContentDescription(Strings.composerRemove()).assertCountEquals(0)
        assertTrue(recorder.uploaded.isEmpty())

        // 拍成：相机写进交给它的地址，照片的缩略图进了输入栏、复制进了主机
        compose.onNodeWithContentDescription(Strings.composerAttach()).performClick()
        compose.tap(Strings.composerMenuCamera())
        val (shot, photo) = camera.requests.poll(10, TimeUnit.SECONDS)!!
        app.contentResolver.openOutputStream(photo)!!.use { it.write(png()) }
        compose.runOnUiThread { camera.dispatchResult(shot, true) }
        awaitMain(10_000) { thumbnails(taken) == 1 }
        val path = recorder.uploaded.poll(10, TimeUnit.SECONDS)!!
        assertEquals(photo.lastPathSegment, path.substringAfterLast('/'))

        removeAndExpect(recorder, path)
        assertEquals(0, thumbnails(taken))
    }

    private companion object {
        const val NAME = "zeta-composer-view.png"
    }
}
