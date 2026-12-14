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
            assertSame(
                shown,
                ImageStore.cached(ImageStore.cacheKey(file, backend, "conv-1", "sub-7")),
            )
            assertNotNull(
                ImageStore.original(ImageStore.cacheKey(file, backend, "conv-1", "sub-7")),
            )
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
            assertNull(ImageStore.cached(ImageStore.cacheKey(updated, backend, "conv-1")))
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
            assertNull(ImageStore.cached(ImageStore.cacheKey(file, backend, "conv-1", "sub-7")))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun fallbackPicturesAndFailuresStayInTheirConversationAndAgent() = runBlocking {
        val backend = Backends.LOCAL
        val file = FileImage("/shared/screen.png")
        val transport = InMemoryHubTransport().failCall("image", "gone")
        val bridge = HubBridge { transport }
        try {
            assertNull(ImageStore.load(bridge, null, file, backend, "missing"))
            val first = testPicture(4, 3, Color.RED, "").substringAfter(";base64,")
            val other = testPicture(7, 6, Color.BLUE, "").substringAfter(";base64,")
            transport.onCall("image") { params ->
                val data =
                    if (params.str("conv_id") == "one" && params.str("subagent_id").isNullOrEmpty())
                        first
                    else other
                Json.parseToJsonElement("""{"data":"$data"}""")
            }
            assertEquals(4, ImageStore.load(bridge, null, file, backend, "one")?.width)
            assertEquals(7, ImageStore.load(bridge, null, file, backend, "two")?.width)
            assertEquals(7, ImageStore.load(bridge, null, file, backend, "one", "worker")?.width)
            assertNull(ImageStore.load(bridge, null, file, backend, "missing"))
            assertEquals(4, transport.calls("image").size)
            assertEquals(4, ImageStore.cached(ImageStore.cacheKey(file, backend, "one"))?.width)
            val a = ImageStore.original(ImageStore.cacheKey(file, backend, "one"))
            val b = ImageStore.original(ImageStore.cacheKey(file, backend, "one", "worker"))
            assertTrue(a != null && b != null && !a.contentEquals(b))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun reusedHubIdCannotShareImagesBetweenConversations() = runBlocking {
        val file = FileImage("/workspace/reused.png")
        val backend = Backends.LOCAL
        val transport = InMemoryHubTransport()
        val bridge = HubBridge { transport }
        try {
            var data = testPicture(4, 3, Color.RED, "").substringAfter(";base64,")
            transport.onCall("image") { Json.parseToJsonElement("""{"data":"$data"}""") }
            suspend fun load(owner: String, id: String = "local/1") =
                ImageStore.load(bridge, null, file, backend, convId = id, conversationKey = owner)
            assertEquals(4, load("session-a")?.width)
            data = testPicture(7, 6, Color.BLUE, "").substringAfter(";base64,")
            assertEquals(7, load("session-b")?.width)
            assertEquals(2, transport.calls("image").size)
            assertTrue(transport.calls("image").all { it.params.str("conv_id") == "local/1" })
            val a =
                ImageStore.original(
                    ImageStore.cacheKey(file, backend, "local/1", conversationKey = "session-a"),
                )
            val b =
                ImageStore.original(
                    ImageStore.cacheKey(file, backend, "local/1", conversationKey = "session-b"),
                )
            assertTrue(a != null && b != null && !a.contentEquals(b))
            transport.failCall("image", "gone")
            assertNull(load("session-c"))
            assertEquals(7, load("session-b")?.width)
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun unboundImageDoesNotReadForegroundHistory() = runBlocking {
        val data = testPicture(7, 6, Color.BLUE, "").substringAfter(";base64,")
        val transport =
            InMemoryHubTransport().onCall("image") {
                Json.parseToJsonElement("""{"data":"$data"}""")
            }
        val bridge = HubBridge { transport }
        try {
            val file = FileImage("/workspace/unbound.png")
            assertNull(
                ImageStore.load(bridge, null, file, Backends.LOCAL, conversationKey = "background"),
            )
            assertTrue(transport.calls("image").isEmpty())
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
            assertNull(ImageStore.cached(ImageStore.cacheKey(file, Backends.LOCAL, "conv-1")))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
