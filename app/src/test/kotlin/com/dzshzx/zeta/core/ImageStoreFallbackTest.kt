package com.dzshzx.zeta.core

import android.graphics.Color
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class ImageStoreFallbackTest {
    @After fun clear() = ImageStore.clearMemory()

    @Test
    fun missingLocalFileDelegatesToHubImageRpcWithConvAndSubagent() = runBlocking {
        val b64 = testPicture(4, 3, Color.RED, "").substringAfter(";base64,")
        val transport =
            InMemoryHubTransport().onCall("image") {
                Json.parseToJsonElement("""{"data":"$b64"}""")
            }
        val bridge = HubBridge { transport }
        try {
            val file = FileImage("/workspace/gone/shot.png", version = "v1")
            val backend = Backends.LOCAL

            val shown =
                ImageStore.load(
                    bridge,
                    platform = null,
                    ref = file,
                    backend = backend,
                    convId = "conv-1",
                    subagentId = "sub-7",
                )
            assertNotNull(shown)
            assertEquals(4 to 3, shown!!.width to shown.height)
            val call = transport.calls("image").single().params
            assertEquals("file", call.str("kind"))
            assertEquals("/workspace/gone/shot.png", call.str("path"))
            assertEquals("conv-1", call.str("conv_id"))
            assertEquals("sub-7", call.str("subagent_id"))

            transport.clearCalls()
            assertSame(shown, ImageStore.cached(file, backend))
            assertNotNull(ImageStore.original(file, backend))
            assertSame(
                shown,
                ImageStore.load(
                    bridge,
                    platform = null,
                    ref = file,
                    backend = backend,
                    convId = "conv-1",
                    subagentId = "sub-7",
                ),
            )
            assertTrue(transport.calls("image").isEmpty())

            val updated = FileImage("/workspace/gone/shot.png", version = "v2")
            assertNull(ImageStore.cached(updated, backend))
            val refreshed =
                ImageStore.load(
                    bridge,
                    platform = null,
                    ref = updated,
                    backend = backend,
                    convId = "conv-1",
                )
            assertNotNull(refreshed)
            assertEquals(
                "/workspace/gone/shot.png",
                transport.calls("image").single().params.str("path"),
            )

            ImageStore.clearMemory()
            assertNull(ImageStore.cached(file, backend))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun hubImageFailureMeansUnavailable() = runBlocking {
        val transport = InMemoryHubTransport().failCall("image", "not found")
        val bridge = HubBridge { transport }
        try {
            val file = FileImage("/workspace/gone/other.png")
            assertNull(
                ImageStore.load(
                    bridge,
                    platform = null,
                    ref = file,
                    backend = Backends.LOCAL,
                    convId = "conv-1",
                ),
            )
            assertNull(ImageStore.cached(file, Backends.LOCAL))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
