package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.devicetest.kit.BridgeClient
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.LocalPage
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 内置浏览器的释放：外部客户端经手机工具的 browser 在屏幕外打开本机的一个页面，闲置到点、渲染进程被杀之后，WebView 和它住的虚拟屏、窗口、取帧线程
 * 都真的没了，下次要用时照常恢复或重新打开。闲置时长调短到 [IDLE_MS]（正式版 15 分钟）。 浏览器页开着、停在后台、关掉时 WebView 放在哪里、收不收由
 * AgentBrowserReleaseTest 管。
 */
@ColdStart
class BrowserReleaseTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun idleBrowserReleasesEverythingAndNextReadRestoresThePage() =
        LocalPage(PAGE).use { page ->
            val app = start(TestTimer.BrowserIdle to IDLE_MS)
            openOffscreen(app, page)

            awaitReleased(app, "闲置 ${IDLE_MS / 1000} 秒后", IDLE_MS + 20_000L)

            val read = browser("read")
            assertTrue("闲置收掉后再读，页面没有恢复：$read", MARKER in read && "闲置后休眠过" in read)
        }

    @Test
    fun killedRendererReleasesTheOffscreenWindowAndNextOpenWorks() =
        LocalPage(PAGE).use { page ->
            val app = start()
            val before = renderers()
            openOffscreen(app, page)
            val renderer = renderers() - before
            assertTrue("打开页面后没看到新的渲染进程（之前有 $before）", renderer.isNotEmpty())

            Device.sh("kill -9 ${renderer.joinToString(" ")}")
            awaitReleased(app, "渲染进程 $renderer 被杀后", 20_000)

            val reopened = browser("open", "url" to page.url)
            assertTrue(
                "渲染进程被杀后再打开，没有说明或页面不对：$reopened",
                MARKER in reopened && "网页的渲染进程" in reopened,
            )
        }

    /** 调好计时器冷启动测试版，返回它的进程号：后面都认这个进程，它半路没了不能算释放干净。 */
    private fun start(vararg timers: Pair<TestTimer, Int>): Int {
        BridgeClient.install()
        // 外部入口的胶囊早些收起，不挡收尾时的核对
        shortenTimers(TestTimer.BridgeLinger to 1_000, *timers)
        Zeta.coldStart()
        return waitFor("测试版的进程", 5_000) { Zeta.pid() }
    }

    private fun openOffscreen(app: Int, page: LocalPage) {
        val opened = browser("open", "url" to page.url)
        assertTrue("打开的页面不对：$opened", MARKER in opened)
        val held = held(app)
        assertTrue("打开页面后这几样应当都在：$held", held.all.none { it == 0 })
    }

    private fun awaitReleased(app: Int, since: String, timeoutMs: Long) {
        var last: Held? = null
        waitUntil("${since}浏览器占用的几样都归零", timeoutMs, 1_000, { "$last" }) {
            held(app).also { last = it }.all.all { it == 0 }
        }
    }

    private class Held(val displays: Int, val windows: Int, val threads: Int, val webViews: Int) {
        val all
            get() = listOf(displays, windows, threads, webViews)

        override fun toString() =
            "虚拟屏 $displays 块、主屏以外 Zeta 的窗口 $windows 个、取帧线程 $threads 个、WebView $webViews 个"
    }

    /** 测试版进程 [app] 里浏览器占着的几样。先让它做一遍 GC（SIGUSR1），已经没人引用的 WebView 不算；线程名在内核里只留 15 个字符。 */
    private fun held(app: Int): Held {
        val out =
            Device.sh(
                """
                kill -USR1 $app || exit 1
                cmd display get-displays | grep -cF '{"zeta-browser"'
                dumpsys window windows | awk '
                  /^ *mDisplayId=/ { display = ${'$'}1 }
                  /^ *mOwnerUid=/ && / package=${Zeta.PKG} / && display != "mDisplayId=0" { n++ }
                  END { print n + 0 }'
                cat /proc/$app/task/*/comm | grep -c browser-fr
                dumpsys meminfo $app | sed -n 's/.*WebViews: *\([0-9]*\).*/\1/p'
                """
                    .trimIndent(),
            )
        val counts = out.lines().mapNotNull { it.trim().toIntOrNull() }
        assertEquals("读不出浏览器占用的四个数：$out", 4, counts.size)
        val (displays, windows, threads, webViews) = counts
        return Held(displays, windows, threads, webViews)
    }

    /** 设备上 WebView 的渲染进程：各是一个沙箱进程，不在用它的应用的进程里。 */
    private fun renderers(): Set<String> =
        Device.sh("ps -A -o PID,NAME | awk '/webview:sandboxed_process/ { print ${'$'}1 }'")
            .lines()
            .filter { it.isNotBlank() }
            .toSet()

    /** 调一次 browser 工具，返回交给 Claude 的文字。 */
    private fun browser(action: String, vararg arguments: Pair<String, Any>): String {
        val replies =
            BridgeClient.talk(
                "browser-release",
                BridgeClient.call(2, "browser", "action" to action, *arguments),
            )
        assertTrue("browser $action 没成功：$replies", replies.ok(2))
        return replies.byId
            .getValue(2)
            .getJSONObject("result")
            .getJSONArray("content")
            .getJSONObject(0)
            .getString("text")
    }

    private companion object {
        /** 打开页面后先核对一遍占用，再等到点：要比那次核对用的时间长。 */
        const val IDLE_MS = 15_000

        const val MARKER = "browser release probe"

        const val PAGE = "<!doctype html><meta charset=utf-8><title>release</title><p>$MARKER</p>"
    }
}
