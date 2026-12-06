package com.dzshzx.zeta.core

import android.app.Application
import android.graphics.Color
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.testPicture
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 回答里写的图片文件经中枢 `image` RPC（kind="file", path, conv_id, subagent_id）取图与删图回退，以及文件版本变更刷新缓存。 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class ImageStoreFallbackTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @After fun clear() = ImageStore.clearMemory()

    @Test
    fun missingLocalFileDelegatesToHubImageRpcWithConvAndSubagent() = runBlocking {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val b64 = testPicture(4, 3, Color.RED, "").substringAfter(";base64,")
        core.respond = { call ->
            if (call.method == "image") """{"data":"$b64"}""" else core.defaultReply(call)
        }
        val file = FileImage("/workspace/gone/shot.png", version = "v1")
        val backend = Backends.LOCAL

        val shown = ImageStore.load(hub, file, backend, convId = "conv-1", subagentId = "sub-7")
        assertNotNull(shown)
        assertEquals(4 to 3, shown!!.width to shown.height)
        val call = core.next("image")
        assertEquals("file", call.str("kind"))
        assertEquals("/workspace/gone/shot.png", call.str("path"))
        assertEquals("conv-1", call.str("conv_id"))
        assertEquals("sub-7", call.str("subagent_id"))

        // 命中内存缓存后不再重发 RPC
        assertSame(shown, ImageStore.cached(file, backend))
        assertNotNull(ImageStore.original(file, backend))
        assertSame(
            shown,
            ImageStore.load(hub, file, backend, convId = "conv-1", subagentId = "sub-7"),
        )
        assertEquals(0, core.calls.size)

        // 文件版本变化后缓存键不同，会重新取图
        val updated = FileImage("/workspace/gone/shot.png", version = "v2")
        assertNull(ImageStore.cached(updated, backend))
        val refreshed = ImageStore.load(hub, updated, backend, convId = "conv-1")
        assertNotNull(refreshed)
        assertEquals("/workspace/gone/shot.png", core.next("image").str("path"))

        ImageStore.clearMemory()
        assertNull(ImageStore.cached(file, backend))
    }

    @Test
    fun hubImageFailureMeansUnavailable() = runBlocking {
        val hub = Fixtures.readyHub(app)
        FakeCore().install(hub)
        val file = FileImage("/workspace/gone/other.png")
        assertNull(ImageStore.load(hub, file, Backends.LOCAL, convId = "conv-1"))
        assertNull(ImageStore.cached(file, Backends.LOCAL))
    }
}
