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

/**
 * 附件菜单「拍照」的照片文件：交给相机的地址输入栏读得到，没拍成的、没人再读的旧照片会删掉。
 *
 * 只有一个用例：FileProvider 按 authority 记住第一次用到的缓存目录，Robolectric 每个用例换一个目录，第二个用例起它就认不得了。
 */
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
        // 以前的进程留下的两张：一张没人读了；另一张是拍照时进程被收走、现在才收到结果的
        val stale = photo("IMG_20261130_090000.jpg")
        val restored = photo("IMG_20261130_090100.jpg")
        CameraPhotos.keep(FileProvider.getUriForFile(app, "${app.packageName}.images", restored))

        val target = CameraPhotos.newTarget(app, at(3))
        assertEquals("content", target.scheme)
        assertEquals("${app.packageName}.images", target.authority)
        assertFalse(stale.exists())
        // 相机经这个地址写进来的就是这个文件，输入栏照选的图片那样读它
        val shot = photo("IMG_20261201_201103.jpg")
        CameraPhotos.keep(target)
        val picked = UriFile(app, target)
        assertEquals("IMG_20261201_201103.jpg", picked.describe().first)
        assertEquals(3L, picked.size())
        assertEquals(listOf<Byte>(1, 2, 3), picked.open()?.use { it.readBytes().toList() })

        // 下一张取消了：它的文件删掉，这个进程里拍成的都还在
        val cancelled = CameraPhotos.newTarget(app, at(20))
        val empty = photo("IMG_20261201_201120.jpg")
        CameraPhotos.discard(app, cancelled)
        assertFalse(empty.exists())
        assertTrue(restored.exists())
        assertTrue(shot.exists())
    }
}
