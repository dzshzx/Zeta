package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.TestDir
import java.io.File
import java.util.concurrent.atomic.AtomicInteger
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Rule
import org.junit.Test

class HubAssetsTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-assets-test")
    private val tempDir: File
        get() = tempDirRule.file

    @Test
    fun extractsAssetsAndSkipsWhenStampMatches() {
        val target = File(tempDir, HubAssets.DIR_NAME)
        val opens = AtomicInteger(0)
        val payloads =
            HubAssets.DEFAULT_ASSETS.associateWith { name -> "payload:$name:v1".toByteArray() }

        val first =
            HubAssets.extract(
                targetDir = target,
                stamp = "100:0.7.0:1000",
                openAsset = { name ->
                    opens.incrementAndGet()
                    payloads.getValue(name).inputStream()
                },
            )
        assertEquals(target, first)
        assertEquals(HubAssets.DEFAULT_ASSETS.size, opens.get())
        assertEquals("100:0.7.0:1000", File(target, HubAssets.STAMP_FILE).readText())
        for ((name, bytes) in payloads) {
            assertEquals(String(bytes), File(target, name).readText())
        }

        HubAssets.extract(
            targetDir = target,
            stamp = "100:0.7.0:1000",
            openAsset = { name ->
                opens.incrementAndGet()
                payloads.getValue(name).inputStream()
            },
        )
        assertEquals(HubAssets.DEFAULT_ASSETS.size, opens.get())
    }

    @Test
    fun reextractsWhenStampChangesOrAssetMissing() {
        val target = File(tempDir, HubAssets.DIR_NAME)
        val opens = AtomicInteger(0)
        var version = "v1"

        fun open(name: String) = run {
            opens.incrementAndGet()
            "content:$name:$version".toByteArray().inputStream()
        }

        HubAssets.extract(target, "stamp-1", ::open)
        assertEquals(HubAssets.DEFAULT_ASSETS.size, opens.get())

        val missing = File(target, "zeta-helper/linux-amd64")
        assertTrue(missing.delete())
        HubAssets.extract(target, "stamp-1", ::open)
        assertEquals(HubAssets.DEFAULT_ASSETS.size * 2, opens.get())
        assertTrue(missing.isFile)
        assertEquals("content:zeta-helper/linux-amd64:v1", missing.readText())

        version = "v2"
        HubAssets.extract(target, "stamp-2", ::open)
        assertEquals(HubAssets.DEFAULT_ASSETS.size * 3, opens.get())
        assertEquals("stamp-2", File(target, HubAssets.STAMP_FILE).readText())
        assertEquals(
            "content:zeta-helper/linux-arm64:v2",
            File(target, "zeta-helper/linux-arm64").readText(),
        )
    }

    @Test
    fun rejectsTraversalAssetNames() {
        val target = File(tempDir, HubAssets.DIR_NAME)
        for (bad in listOf("", "/abs/path", "../escape", "a/../b", "a\\b")) {
            try {
                HubAssets.extract(
                    targetDir = target,
                    stamp = "s1",
                    openAsset = { "x".toByteArray().inputStream() },
                    assetNames = listOf(bad),
                )
                fail("expected IllegalArgumentException for $bad")
            } catch (_: IllegalArgumentException) {}
        }
    }
}
