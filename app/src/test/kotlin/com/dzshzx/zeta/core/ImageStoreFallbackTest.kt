package com.dzshzx.zeta.core

import android.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.sun.net.httpserver.HttpServer
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.InetSocketAddress
import java.time.LocalDateTime
import java.util.Base64
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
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
    fun thumbnailDecodesAtDisplaySizeAndOpensTheOriginalWithoutRefetching() = runBlocking {
        ImageStore.clearMemory()
        val data = testPicture(1600, 1200, Color.RED).substringAfter(";base64,")
        val transport =
            InMemoryHubTransport().onCall("image") {
                Json.parseToJsonElement("""{"data":"$data"}""")
            }
        val bridge = HubBridge { transport }
        val file = FileImage("/workspace/photo.png")
        val key = ImageStore.cacheKey(file, "r-1", "conv")
        try {
            suspend fun load(cropPx: Int) =
                checkNotNull(
                    ImageStore.load(bridge, file, "r-1", "conv", cropPx = cropPx),
                )
            val thumb = load(240)
            assertEquals(320 to 240, thumb.bitmap.width to thumb.bitmap.height)
            assertSame(thumb, load(160))
            assertNull(ImageStore.cached(key))
            val source = checkNotNull(ImageStore.original(key))
            assertArrayEquals(Base64.getDecoder().decode(data), source.bytes)
            assertEquals(320L * 240 * 4 + source.memoryBytes, ImageStore.memoryBytes())

            val full = load(0)
            assertEquals(1600 to 1200, full.bitmap.width to full.bitmap.height)
            assertTrue(
                thumb.bitmap.asAndroidBitmap().allocationByteCount * 20 <
                    full.bitmap.asAndroidBitmap().allocationByteCount,
            )
            assertSame(full, load(240))
            assertSame(source, ImageStore.original(key))
            assertEquals(1, transport.calls("image").size)
            ImageStore.clearMemory()
            assertNull(ImageStore.original(key))
            assertSame(source, full.original)
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun failedDecodeIsScopedToTheRequestedSizeAndClearedWithMemory() = runBlocking {
        val backend = "r-1"
        val data = testPicture(32, 32, Color.RED).substringAfter(";base64,")
        val broken = InlineImage("broken", "AAAA")
        val repaired = InlineImage("broken", data)
        assertNull(ImageStore.load(null, broken, backend))
        assertNull(ImageStore.load(null, repaired, backend))
        assertEquals(8, ImageStore.load(null, repaired, backend, cropPx = 8)?.bitmap?.width)
        assertEquals(32, ImageStore.load(null, repaired, backend)?.bitmap?.width)
        ImageStore.clearMemory()
        assertNull(ImageStore.load(null, broken, backend))
        ImageStore.clearMemory()
        assertEquals(32, ImageStore.load(null, repaired, backend)?.bitmap?.width)
    }

    @Test
    fun allowingRemoteImageAgainFetchesFreshBytesAfterDecodeFailure() = runBlocking {
        val png =
            Base64.getDecoder().decode(testPicture(32, 32, Color.RED).substringAfter(";base64,"))
        val hits = AtomicInteger()
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { exchange ->
            val body = if (hits.incrementAndGet() == 1) "invalid".toByteArray() else png
            exchange.sendResponseHeaders(200, body.size.toLong())
            exchange.responseBody.use { it.write(body) }
        }
        server.start()
        try {
            val image = RemoteImage("http://127.0.0.1:${server.address.port}/")
            suspend fun load() = ImageStore.load(null, image, "r-1")
            assertNull(load())
            assertNull(load())
            assertEquals(1, hits.get())
            ImageStore.allow(image)
            val retried = load()
            assertEquals(2, hits.get())
            assertArrayEquals(png, retried?.original?.bytes)
        } finally {
            server.stop(0)
        }
    }

    /** 手机上已有的图片直接从文件解码：按目标大小取样，缓存里不留原图内容；文件换了内容是另一个缓存键。 */
    @Test
    fun localFileDecodesFromDiskWithoutKeepingItsBytes() =
        withTestDir("local-image") { dir ->
            runBlocking {
                ImageStore.clearMemory()
                val file = File(dir, "arc-1-photo.png")
                file.writeBytes(pictureBytes(3000, 1500, Color.RED))
                val ref = LocalImage(file, "photo.png")
                val full = checkNotNull(ImageStore.load(null, ref, "r-1"))
                assertEquals(2048 to 1024, full.bitmap.width to full.bitmap.height)
                assertTrue(full.original is ImageOriginal.LocalFile)
                assertTrue(full.original.memoryBytes <= SvgDecoder.HEAD_BYTES)
                assertEquals(
                    full.bitmap.asAndroidBitmap().allocationByteCount +
                        full.original.memoryBytes.toLong(),
                    ImageStore.memoryBytes(),
                )
                assertSame(full, ImageStore.load(null, ref, "r-2", "conv", cropPx = 100))

                val export = checkNotNull(ImageExport.of(ref, full.original, LocalDateTime.now()))
                assertEquals("image/png", export.mime)
                assertEquals("photo.png", export.fileName)
                val out = ByteArrayOutputStream()
                export.original.writeTo(out)
                assertArrayEquals(file.readBytes(), out.toByteArray())

                file.writeBytes(pictureBytes(40, 30, Color.BLUE))
                val replaced = LocalImage(file, "photo.png")
                assertNotEquals(ref.key, replaced.key)
                assertEquals(40, ImageStore.load(null, replaced, "r-1")?.bitmap?.width)

                file.writeText(
                    "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"8\" height=\"6\"/>",
                )
                val vector = checkNotNull(ImageStore.load(null, LocalImage(file, "v.svg"), "r-1"))
                assertEquals("image/svg+xml", ImageExport.mimeOf(vector.original.head))

                file.delete()
                assertNull(ImageStore.load(null, LocalImage(file, "gone.png"), "r-1"))
            }
        }

    private fun pictureBytes(width: Int, height: Int, color: Int): ByteArray =
        Base64.getDecoder().decode(testPicture(width, height, color).substringAfter(";base64,"))

    private val ImageOriginal.bytes: ByteArray
        get() = (this as ImageOriginal.Bytes).bytes

    @Test
    fun oversizedPreviewDoesNotEvictOtherThumbnails() = runBlocking {
        val backend = "r-1"
        val small = InlineImage("thumb", testPicture(8, 8, Color.BLUE).substringAfter(";base64,"))
        val retained = checkNotNull(ImageStore.load(null, small, backend))
        val svg =
            """<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>""".toByteArray()
        val data = Base64.getEncoder().encodeToString(svg)
        val transport =
            InMemoryHubTransport().onCore("sessions.image") {
                Json.parseToJsonElement("""{"data":"$data"}""")
            }
        val bridge = HubBridge { transport }
        val image = SessionImage("/test", "large", minEdge = 4096)
        try {
            val full = checkNotNull(ImageStore.load(bridge, image, backend))
            assertEquals(4096, full.bitmap.width)
            assertSame(retained, ImageStore.cached(ImageStore.cacheKey(small, backend)))
            assertArrayEquals(
                svg,
                ImageStore.original(ImageStore.cacheKey(image, backend))?.bytes,
            )
            ImageStore.clearMemory()
            assertArrayEquals(svg, full.original.bytes)
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun fullImageJoiningAnInflightThumbnailGetsItsOwnResolution() = runBlocking {
        val data = testPicture(400, 300, Color.BLUE).substringAfter(";base64,")
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCall("image") {
                started.countDown()
                check(release.await(10, TimeUnit.SECONDS))
                Json.parseToJsonElement("""{"data":"$data"}""")
            }
        val bridge = HubBridge { transport }
        val file = FileImage("/workspace/inflight.png")
        try {
            fun load(cropPx: Int) =
                async(start = CoroutineStart.UNDISPATCHED) {
                    ImageStore.load(bridge, file, "r-1", "conv", cropPx = cropPx)
                }
            val thumb = load(120)
            assertTrue(started.await(5, TimeUnit.SECONDS))
            val full = load(0)
            release.countDown()
            assertEquals(160, thumb.await()?.bitmap?.width)
            assertEquals(400, full.await()?.bitmap?.width)
            assertEquals(1, transport.calls("image").size)
        } finally {
            release.countDown()
            bridge.close()
            transport.shutdown()
        }
    }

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
            val backend = "r-1"

            val shown =
                ImageStore.load(
                    bridge,
                    ref = file,
                    backend = backend,
                    convId = "conv-1",
                    subagentId = "sub-7",
                )
            assertNotNull(shown)
            assertEquals(4 to 3, shown!!.bitmap.width to shown.bitmap.height)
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
        val backend = "r-1"
        val file = FileImage("/shared/screen.png")
        val transport = InMemoryHubTransport().failCall("image", "gone")
        val bridge = HubBridge { transport }
        try {
            assertNull(ImageStore.load(bridge, file, backend, "missing"))
            val first = testPicture(4, 3, Color.RED, "").substringAfter(";base64,")
            val other = testPicture(7, 6, Color.BLUE, "").substringAfter(";base64,")
            transport.onCall("image") { params ->
                val data =
                    if (params.str("conv_id") == "one" && params.str("subagent_id").isNullOrEmpty())
                        first
                    else other
                Json.parseToJsonElement("""{"data":"$data"}""")
            }
            assertEquals(4, ImageStore.load(bridge, file, backend, "one")?.bitmap?.width)
            assertEquals(7, ImageStore.load(bridge, file, backend, "two")?.bitmap?.width)
            assertEquals(
                7,
                ImageStore.load(bridge, file, backend, "one", "worker")?.bitmap?.width,
            )
            assertNull(ImageStore.load(bridge, file, backend, "missing"))
            assertEquals(4, transport.calls("image").size)
            assertEquals(
                4,
                ImageStore.cached(ImageStore.cacheKey(file, backend, "one"))?.bitmap?.width,
            )
            val a = ImageStore.original(ImageStore.cacheKey(file, backend, "one"))
            val b = ImageStore.original(ImageStore.cacheKey(file, backend, "one", "worker"))
            assertTrue(a != null && b != null && !a.bytes.contentEquals(b.bytes))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }

    @Test
    fun reusedHubIdCannotShareImagesBetweenConversations() = runBlocking {
        val file = FileImage("/workspace/reused.png")
        val backend = "r-1"
        val transport = InMemoryHubTransport()
        val bridge = HubBridge { transport }
        try {
            var data = testPicture(4, 3, Color.RED, "").substringAfter(";base64,")
            transport.onCall("image") { Json.parseToJsonElement("""{"data":"$data"}""") }
            suspend fun load(owner: String, id: String = "local/1") =
                ImageStore.load(bridge, file, backend, convId = id, conversationKey = owner)
            assertEquals(4, load("session-a")?.bitmap?.width)
            data = testPicture(7, 6, Color.BLUE, "").substringAfter(";base64,")
            assertEquals(7, load("session-b")?.bitmap?.width)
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
            assertTrue(a != null && b != null && !a.bytes.contentEquals(b.bytes))
            transport.failCall("image", "gone")
            assertNull(load("session-c"))
            assertEquals(7, load("session-b")?.bitmap?.width)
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
                ImageStore.load(bridge, file, "r-1", conversationKey = "background"),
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
                    ref = file,
                    backend = "r-1",
                    convId = "conv-1",
                ),
            )
            assertNull(ImageStore.cached(ImageStore.cacheKey(file, "r-1", "conv-1")))
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
