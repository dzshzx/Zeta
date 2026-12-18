package com.dzshzx.zeta.phone.browser

import android.hardware.display.DisplayManager
import android.os.Looper
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebView
import android.widget.FrameLayout
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.robolectric.Shadows.shadowOf

/** 内置浏览器的 WebView 和离屏窗口什么时候收掉。 */
class AgentBrowserReleaseTest : ComposeUiTest() {
    @Before fun startsEmpty() = releaseBrowser()

    @After fun leavesNothing() = releaseBrowser()

    /** [AgentBrowser] 全应用只有一个：借一个容器挂上再卸下、按息屏收掉，不管之前停在哪一步都回到没有 WebView 的样子。 */
    private fun releaseBrowser() {
        val container = FrameLayout(app)
        AgentBrowser.attach(container, app)
        AgentBrowser.detach(container)
        screenOff()
        assertEquals("复位后不该还有离屏屏幕", 0, offscreenDisplays())
    }

    private fun screenOff() {
        AgentBrowser.releaseIfIdleNow()
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun offscreenDisplays(): Int =
        app.getSystemService(DisplayManager::class.java).displays.count {
            it.name == "zeta-browser"
        }

    private fun killRenderer(web: WebView) {
        val detail =
            object : RenderProcessGoneDetail() {
                override fun didCrash() = false

                override fun rendererPriorityAtExit() = WebView.RENDERER_PRIORITY_IMPORTANT
            }
        assertTrue(shadowOf(web).webViewClient.onRenderProcessGone(web, detail))
    }

    @Test
    fun offscreenWindowGoesWithTheWebViewWhenItsRendererDies() {
        val container = FrameLayout(app)
        AgentBrowser.attach(container, app)
        val web = container.getChildAt(0) as WebView
        AgentBrowser.detach(container)
        assertEquals("卸下后 WebView 应当挂在离屏屏幕上", 1, offscreenDisplays())

        killRenderer(web)

        assertTrue("渲染进程退出后 WebView 应当销毁", shadowOf(web).wasDestroyCalled())
        assertEquals("WebView 没了，离屏屏幕也要释放", 0, offscreenDisplays())
    }
}
