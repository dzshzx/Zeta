package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.removeTestDir
import java.io.File
import java.nio.file.Files
import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

class HubAssetsTest {
    private lateinit var tempDir: File

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-assets-test").toFile()
    }

    @After
    fun tearDown() {
        removeTestDir(tempDir)
    }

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

        // 版本戳一致且文件齐全：跳过全部拷贝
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

        // 删掉一个必需文件：即使版本戳一致也要重新提取补全
        val missing = File(target, "zeta_host.sh")
        assertTrue(missing.delete())
        HubAssets.extract(target, "stamp-1", ::open)
        assertEquals(HubAssets.DEFAULT_ASSETS.size * 2, opens.get())
        assertTrue(missing.isFile)
        assertEquals("content:zeta_host.sh:v1", missing.readText())

        // 版本戳变更：全部原子更新为新版本内容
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
            } catch (_: IllegalArgumentException) {
                // expected
            }
        }
    }
}
