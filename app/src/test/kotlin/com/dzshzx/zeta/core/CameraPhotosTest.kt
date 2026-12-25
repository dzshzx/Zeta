package com.dzshzx.zeta.core

import android.app.Application
import androidx.core.content.FileProvider
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import java.io.File
import java.time.LocalDateTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 附件菜单「拍照」的照片文件：交给相机的地址输入栏读得到，没拍成的、没人再读的旧照片会删掉。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class CameraPhotosTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val dir = File(app.cacheDir, CameraPhotos.DIR)

    private fun at(second: Int) = LocalDateTime.of(2026, 12, 1, 20, 11, second)

    private fun photo(name: String) = File(dir, name).apply { writeBytes(byteArrayOf(1, 2, 3)) }

    @Test
    fun photosAreReadableWhileInUseAndDeletedAfterwards() {
        dir.mkdirs()
        val stale = photo("IMG_20261130_090000.jpg")
        val restored = photo("IMG_20261130_090100.jpg")
        CameraPhotos.keep(FileProvider.getUriForFile(app, "${app.packageName}.images", restored))

        val target = CameraPhotos.newTarget(app, at(3))
        assertEquals("content", target.scheme)
        assertEquals("${app.packageName}.images", target.authority)
        assertFalse(stale.exists())
        val shot = photo("IMG_20261201_201103.jpg")
        CameraPhotos.keep(target)
        val picked = UriFile(app, target)
        assertEquals("IMG_20261201_201103.jpg", picked.describe().first)
        assertEquals(3L, picked.size())
        assertEquals(listOf<Byte>(1, 2, 3), picked.open()?.use { it.readBytes().toList() })

        val cancelled = CameraPhotos.newTarget(app, at(20))
        val empty = photo("IMG_20261201_201120.jpg")
        CameraPhotos.discard(app, cancelled)
        assertFalse(empty.exists())
        assertTrue(restored.exists())
        assertTrue(shot.exists())
    }

    @Test
    fun fileProviderResolvesFreshCacheDirAcrossTestCases() {
        val previewDir = PreviewFileCache.cacheDir(app).apply { mkdirs() }
        val file = File(previewDir, "picked-preview.mp4").apply { writeBytes(byteArrayOf(4, 5, 6)) }
        val uri = FileProvider.getUriForFile(app, "${app.packageName}.images", file)
        assertEquals("content", uri.scheme)
        assertEquals("${app.packageName}.images", uri.authority)
    }
}
