package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.TestDir
import java.io.File
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class HubFileOpsTest {
    @get:Rule val tempDir = TestDir("zeta-hub-files")

    private val bridges = mutableListOf<HubBridge>()
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun tearDown() {
        bridges.forEach { it.close() }
        transports.forEach { it.shutdown() }
    }

    @Test
    fun statReadDownloadAndCacheHitWorkOverHubTransport() {
        val transport = InMemoryHubTransport().also(transports::add)
        var downloadCalls = 0
        var remoteBytes = "PDF-BYTES-V1".toByteArray()

        transport.onCall("files.stat") { params ->
            assertEquals("ssh:dev", params["backend"]?.jsonPrimitive?.content)
            assertEquals("/srv/report.pdf", params["path"]?.jsonPrimitive?.content)
            buildJsonObject {
                put("path", "/srv/report.pdf")
                put("name", "report.pdf")
                put("dir", false)
                put("size", remoteBytes.size.toLong())
                put("mtime", 1_700_000_000L)
                put("kind", "pdf")
                put("mime", "application/pdf")
            }
        }
        transport.onCall("files.read") { params ->
            assertEquals("ssh:dev", params["backend"]?.jsonPrimitive?.content)
            assertEquals("/srv/notes.md", params["path"]?.jsonPrimitive?.content)
            assertEquals(4096L, params["bytes"]?.jsonPrimitive?.long)
            buildJsonObject {
                put("size", 12L)
                put("truncated", false)
                put("text", "# Notes\nHello")
                put("binary", false)
            }
        }
        transport.onCall("files.download") { params ->
            downloadCalls += 1
            val local = File(params["local"]?.jsonPrimitive?.content.orEmpty())
            local.parentFile?.mkdirs()
            local.writeBytes(remoteBytes)
            buildJsonObject { put("bytes", remoteBytes.size.toLong()) }
        }

        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        val stat = bridge.files.stat("ssh:dev", "/srv/report.pdf").getOrThrow()
        assertEquals("report.pdf", stat.name)
        assertEquals("pdf", stat.kind)
        assertEquals("application/pdf", stat.mime)
        assertEquals(remoteBytes.size.toLong(), stat.size)

        val read = bridge.files.read("ssh:dev", "/srv/notes.md", maxBytes = 4096L).getOrThrow()
        assertEquals("# Notes\nHello", read.text)
        assertEquals(false, read.truncated)
        assertEquals(false, read.isBinary)

        val cacheDir = File(tempDir.file, "preview_files")
        val first =
            PreviewFileCache.getOrDownload(
                    cacheDir = cacheDir,
                    files = bridge.files,
                    backend = "ssh:dev",
                    path = stat.path,
                    mtime = stat.mtime,
                    size = stat.size,
                )
                .getOrThrow()
        assertArrayEquals(remoteBytes, first.readBytes())
        assertEquals(1, downloadCalls)

        val second =
            PreviewFileCache.getOrDownload(
                    cacheDir = cacheDir,
                    files = bridge.files,
                    backend = "ssh:dev",
                    path = stat.path,
                    mtime = stat.mtime,
                    size = stat.size,
                )
                .getOrThrow()
        assertEquals(first.absolutePath, second.absolutePath)
        assertEquals("同一版本应命中缓存不重复下载", 1, downloadCalls)

        remoteBytes = "PDF-BYTES-V2-UPDATED".toByteArray()
        val third =
            PreviewFileCache.getOrDownload(
                    cacheDir = cacheDir,
                    files = bridge.files,
                    backend = "ssh:dev",
                    path = stat.path,
                    mtime = stat.mtime + 1L,
                    size = remoteBytes.size.toLong(),
                )
                .getOrThrow()
        assertArrayEquals(remoteBytes, third.readBytes())
        assertEquals("mtime/size 变化后应重新下载", 2, downloadCalls)

        fun unversioned() =
            PreviewFileCache.getOrDownload(cacheDir, bridge.files, "ssh:dev", stat.path)
                .getOrThrow()
                .readBytes()
        assertArrayEquals(remoteBytes, unversioned())
        remoteBytes = "PDF-BYTES-V3-UPDATED".toByteArray()
        assertArrayEquals(remoteBytes, unversioned())
    }
}
