package com.dzshzx.zeta.ui.overlay

import android.app.Application
import android.content.Intent
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** 悬浮窗换上的链接处理器：窗口的 Context 不是 Activity，打开链接要自己带新任务标记。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class OverlayUriHandlerTest {
    private val app: Application = ApplicationProvider.getApplicationContext()

    @Test
    fun opensLinksInANewTask() {
        OverlayUriHandler(app).openUri("https://example.com/a")
        val intent = shadowOf(app).nextStartedActivity
        assertEquals(Intent.ACTION_VIEW, intent.action)
        assertEquals("https://example.com/a", intent.dataString)
        assertTrue(intent.flags and Intent.FLAG_ACTIVITY_NEW_TASK != 0)
    }
}
