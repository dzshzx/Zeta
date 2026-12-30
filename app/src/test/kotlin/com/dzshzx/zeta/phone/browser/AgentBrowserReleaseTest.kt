package com.dzshzx.zeta.phone.browser

import android.hardware.display.DisplayManager
import android.os.Looper
import android.view.View
import android.view.ViewGroup
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebView
import android.widget.FrameLayout
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.browser.BrowserScreen
import java.time.Duration
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.robolectric.Shadows.shadowOf

/** 内置浏览器的 WebView 和离屏窗口什么时候收掉、浏览器页停到后台再回来时 WebView 在哪里。真的释放掉进程和窗口由设备测试 BrowserReleaseTest 管。 */
class AgentBrowserReleaseTest : ComposeUiTest() {
    @Before fun startsEmpty() = releaseBrowser()

    @After fun leavesNothing() = releaseBrowser()

    /** [AgentBrowser] 全应用只有一个：借一个容器挂上再卸下、按息屏收掉，不管之前停在哪一步都回到没有 WebView 的样子。 */
    private fun releaseBrowser() {
        val container = FrameLayout(app)
        AgentBrowser.attach(container, app)
        AgentBrowser.detach(container)
        screenOff()
        // 连同存下的浏览记录，免得带进下一例
        AgentBrowser.clearDataByUser(app) {}
        idle(Duration.ZERO)
        assertEquals("复位后不该还有离屏屏幕", 0, offscreenDisplays())
    }

    private fun screenOff() {
        AgentBrowser.screenOff()
        idle(Duration.ZERO)
    }

    private fun idle(time: Duration) = shadowOf(Looper.getMainLooper()).idleFor(time)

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

    private fun View.webViews(): List<WebView> =
        when (this) {
            is WebView -> listOf(this)
            is ViewGroup -> (0 until childCount).flatMap { getChildAt(it).webViews() }
            else -> emptyList()
        }

    private val shown: WebView
        get() = compose.activity.window.decorView.webViews().single()

    /** 打开一个浏览器页，返回页面里放 WebView 的容器。 */
    private fun openPage(): ViewGroup {
        compose.mainClock.autoAdvance = false
        compose.setContent { ZetaTheme(darkTheme = false) { BrowserScreen(onExit = {}) } }
        advanceUi(400)
        return shown.parent as ViewGroup
    }

    private fun moveTo(state: Lifecycle.State) {
        compose.activityRule.scenario.moveToState(state)
        if (state.isAtLeast(Lifecycle.State.RESUMED)) {
            advanceUi(400)
        } else {
            idle(Duration.ofMillis(400))
        }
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

    @Test
    fun stoppedPageKeepsItsWebViewUntilIdleThenRestoresItOnReturn() {
        val frame = openPage()
        val web = shown
        shadowOf(web).pushEntryToHistory(PAGE)
        AgentBrowser.takeOverByUser()

        moveTo(Lifecycle.State.CREATED)
        assertTrue("停到后台不算离开，接管不交还", AgentBrowser.userControlling)
        screenOff()
        idle(IDLE - Duration.ofMinutes(1))
        assertFalse("停在后台没满时长、息屏都不该收掉", shadowOf(web).wasDestroyCalled())
        assertSame("停在后台时 WebView 留在原来的容器里", frame, web.parent)
        assertEquals("停在后台时不该搬去离屏屏幕", 0, offscreenDisplays())

        idle(Duration.ofMinutes(1))
        assertTrue("停在后台满时长后应当收掉", shadowOf(web).wasDestroyCalled())
        assertEquals(0, frame.childCount)

        moveTo(Lifecycle.State.RESUMED)
        assertSame("回来后 WebView 应当在原来的容器里", frame, shown.parent)
        assertNotSame(web, shown)
        assertEquals("上次的网页应当恢复", PAGE, shown.url)

        idle(IDLE)
        assertFalse("停在后台时排的计时不该留到回来以后", shadowOf(shown).wasDestroyCalled())
    }

    @Test
    fun screenOffRestsTheOffscreenPageUntilTheNextUse() {
        val container = FrameLayout(app)
        AgentBrowser.attach(container, app)
        val web = container.getChildAt(0) as WebView
        shadowOf(web).pushEntryToHistory(PAGE)
        AgentBrowser.detach(container)

        screenOff()
        assertFalse("息屏只是歇下，不该收掉", shadowOf(web).wasDestroyCalled())
        assertTrue("息屏后网页应当停下", shadowOf(web).wasOnPauseCalled())

        AgentBrowser.screenBack()
        idle(Duration.ZERO)
        assertFalse("亮屏本身不用网页接着跑", shadowOf(web).wasOnResumeCalled())

        AgentBrowser.attach(container, app)
        assertSame("没到闲置上限，还是原来那个页面", web, container.getChildAt(0))
        assertTrue("用到时接着跑", shadowOf(web).wasOnResumeCalled())
    }

    @Test
    fun switchingLayoutRebuildsThePageWithTheOtherIdentity() {
        val frame = openPage()
        val desktop = shown
        assertFalse("默认桌面版", "Android" in desktop.settings.userAgentString)
        shadowOf(desktop).pushEntryToHistory(PAGE)

        AgentBrowser.switchLayoutByUser(BrowserLayout.Mobile)
        advanceUi(400)

        assertNotSame("换布局要换一个新的 WebView，旧编号才不会对上", desktop, shown)
        assertTrue(shadowOf(desktop).wasDestroyCalled())
        assertSame(frame, shown.parent)
        assertEquals("换了布局还是那个网页", PAGE, shown.url)
        AgentBrowser.switchLayoutByUser(BrowserLayout.Desktop)
    }

    @Test
    fun webViewNeededWhileThePageIsStoppedLivesOffscreenUntilReturn() {
        val frame = openPage()
        moveTo(Lifecycle.State.CREATED)
        idle(IDLE)
        assertEquals("前提：停着的页面已被闲置收掉", 0, frame.childCount)

        AgentBrowser.navigateByUser(app, "https://example.com/")
        assertEquals("页面停着时新建的 WebView 要有离屏窗口，不然视口是 0×0", 1, offscreenDisplays())
        assertEquals(0, frame.childCount)

        moveTo(Lifecycle.State.RESUMED)
        assertSame("回来后 WebView 应当从离屏窗口挂回页面", frame, shown.parent)
    }

    @Test
    fun webViewIsRebuiltOnlyWhileThePageIsOnScreen() {
        val frame = openPage()
        val first = shown
        killRenderer(first)
        assertNotSame("页面在屏幕上时当场换一个新的", first, shown)
        assertSame(frame, shown.parent)

        moveTo(Lifecycle.State.CREATED)
        killRenderer(shown)
        assertEquals("页面停着时渲染进程退出，不该在后台重建", 0, frame.childCount)
        AgentBrowser.clearDataByUser(app) {}
        idle(Duration.ofMillis(400))
        assertEquals("页面停着时清完数据，不该在后台重建", 0, frame.childCount)

        moveTo(Lifecycle.State.RESUMED)
        assertSame("回来后应当有新的 WebView", frame, shown.parent)
    }

    @Test
    fun firstPageTakesTheWebViewBackWhenTheSecondCloses() {
        val a = Page()
        val b = Page()
        var secondOpen by mutableStateOf(false)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Column {
                    Box(Modifier.weight(1f)) { a.Content() }
                    if (secondOpen) Box(Modifier.weight(1f)) { b.Content() }
                }
            }
        }
        advanceUi(400)
        val web = shown
        val frameA = web.parent

        // 系统的先后：后开的页面 onStart 之后，先开的才 onStop；关掉时反过来，先开的先 onStart，后开的再 onStop、onDestroy
        secondOpen = true
        advanceUi(400)
        a.registry.currentState = Lifecycle.State.CREATED
        val frameB = web.parent
        assertNotSame("后开的页面应当拿到 WebView", frameA, frameB)

        a.registry.currentState = Lifecycle.State.RESUMED
        b.registry.currentState = Lifecycle.State.CREATED
        secondOpen = false
        advanceUi(400)
        assertSame("后开的页面关掉后，先开的应当拿回 WebView", frameA, web.parent)
        // 代理操作过一次，做完会重新排闲置释放（没打开过网页，当场就有结果）
        AgentBrowser.execute(app, buildJsonObject { put("action", "read") })
        idle(Duration.ZERO)
        idle(IDLE)
        assertFalse("先开的页面还在屏幕上，不该收掉", shadowOf(web).wasDestroyCalled())
    }

    private class Page : LifecycleOwner {
        val registry: LifecycleRegistry =
            LifecycleRegistry.createUnsafe(this).apply { currentState = Lifecycle.State.RESUMED }
        override val lifecycle: Lifecycle
            get() = registry

        @Composable
        fun Content() {
            CompositionLocalProvider(LocalLifecycleOwner provides this) {
                BrowserScreen(onExit = {})
            }
        }
    }

    private companion object {
        /** AgentBrowser.IDLE_RELEASE_MS。 */
        val IDLE: Duration = Duration.ofMinutes(15)
        const val PAGE = "https://example.com/"
    }
}
