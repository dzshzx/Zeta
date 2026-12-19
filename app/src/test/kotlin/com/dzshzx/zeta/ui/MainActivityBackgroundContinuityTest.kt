package com.dzshzx.zeta.ui

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.FocusParam
import com.dzshzx.zeta.core.NoticeTestDriver
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** `post-v4.0.2` `87a9f5c` 防回归：关闭 [MainActivity] 绝不中断仍在后台进行的对话或撤掉保活超级岛。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class MainActivityBackgroundContinuityTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val driver = NoticeTestDriver(app)
    private var runtime: ZetaRuntime? = null

    @Before fun setUp() = driver.setUp()

    @After
    fun tearDown() {
        runtime?.host?.shutdown()
        runtime = null
        ZetaRuntime.setForTest(null)
        driver.tearDown()
    }

    @Test
    fun finishingMainActivityDoesNotInterruptBackgroundConversation() {
        val rt = Fixtures.readyRuntime(app)
        runtime = rt

        val controller =
            Robolectric.buildActivity(MainActivity::class.java).create().start().resume()
        shadowOf(Looper.getMainLooper()).idle()

        val conversation = rt.conversations.current
        conversation.core { it.copy(busy = true, reportedModel = "claude-sonnet-4-5") }
        rt.conversations.foreground = true
        assertTrue(conversation.busy)
        assertTrue(conversation.active)

        controller.pause().stop()
        rt.conversations.foreground = false
        controller.get().finish()
        controller.destroy()
        shadowOf(Looper.getMainLooper()).idle()

        assertTrue("MainActivity 关闭后后台对话仍保持 busy", conversation.busy)
        assertTrue("MainActivity 关闭后后台对话仍保持 active", conversation.active)
        assertFalse("MainActivity 关闭后对话不得被释放", conversation.isReleased)
        val status = driver.statusNotification()
        assertNotNull("前台服务保活通知应继续存在", status)
        assertNotNull("后台对话应正常承接超级岛焦点", status!!.extras.getString(FocusParam.EXTRA))
    }
}
