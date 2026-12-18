package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.devicetest.kit.BridgeClient
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.LocalPage
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

/**
 * 内置浏览器里要真的 WebView 才看得出的几样：默认桌面版的标识和排版宽度，按截图坐标点得准，换布局后旧编号和旧坐标作废；受控的、带格式的、
 * 不认插字的几种输入框都填得进去，填不进去时说出来，密码不读回来；息屏后页面停住，再用时还是原来那个页面。 外部客户端经手机工具的 browser 操作本机的一个页面。 什么时候收掉
 * WebView 由 BrowserReleaseTest 管，怎么说由 BrowserTypingTest 管。
 */
@ColdStart
class BrowserUseTest {
    @get:Rule val zeta = ZetaRule()

    @Before
    fun connect() {
        BridgeClient.install()
        // 外部入口的胶囊早些收起，不挡收尾时的核对
        shortenTimers(TestTimer.BridgeLinger to 1_000)
        Zeta.coldStart()
    }

    @Test
    fun desktopLayoutClicksAccuratelyAndSwitchingInvalidatesOldTargets() =
        LocalPage(LAYOUT_PAGE).use { page ->
            val opened = browser("open", "url" to page.url)
            assertTrue("默认应当是桌面版：$opened", "width=1280 mobile=false" in opened)
            assertFalse("客户端提示还说是手机：$opened", "hint=true" in opened)

            val shot = browser("screenshot")
            assertTrue("桌面版截图的大小不对：$shot", "截图 1280×800" in shot)
            // 页面右下角 80×60 的按钮，中心离右边 40、离下边 30
            val clicked = browser("click", "x" to 1240, "y" to 770)
            assertTrue("按截图坐标没点中右下角：$clicked", "corner hit" in clicked)

            val corner = Regex("""\[(\d+)] 按钮 "corner""").find(clicked)!!.groupValues[1].toInt()
            val switched = browser("reload", "layout" to "mobile")
            assertTrue("换成手机版后标识或宽度没变：$switched", "mobile=true" in switched)
            assertFalse("手机版不该还按桌面宽度排：$switched", "width=1280" in switched)
            assertTrue(
                "旧编号应当作废",
                "已经不在页面上" in browser("click", "element" to corner, ok = false),
            )
            assertTrue(
                "旧截图的坐标应当作废",
                "视口变了" in browser("click", "x" to 1240, "y" to 770, ok = false),
            )
        }

    @Test
    fun controlledFieldsTakeTextAndSayWhenTheyRefuse() =
        LocalPage(FORM_PAGE).use { page ->
            var view = browser("open", "url" to page.url)
            fun field(name: String): Int =
                Regex("""\[(\d+)] \S+ "$name"""").find(view)?.groupValues?.get(1)?.toInt()
                    ?: throw AssertionError("页面概况里没有 $name：$view")
            fun type(name: String, text: String, ok: Boolean = true): String =
                browser("type", "element" to field(name), "text" to text, ok = ok).also {
                    if (ok) view = it
                }

            type("controlled", "hello")
            assertTrue("受控的输入框没留住：$view", "state=hello" in view)
            assertTrue("带格式的框没说改成了什么", "1234 5678" in type("card", "12345678"))
            type("stubborn", "forced")
            assertTrue("不认插字的框没填进去：$view", "stubborn=forced" in view)
            type("editor", "pasted")
            assertTrue("只认粘贴的编辑器没填进去：$view", "editor=pasted" in view)
            type("day", "2026-03-04")
            assertTrue("日期没填进去：$view", "day=2026-03-04" in view)
            assertTrue("写错的日期应当说格式", "2026-01-31" in type("day", "明天", ok = false))
            assertTrue("改不动的框应当说没输进去", "没有输进去" in type("frozen", "x", ok = false))
            val secret = type("secret", "open sesame")
            assertTrue("密码框要标出来：$secret", "填的是密码框，内容不显示" in secret)
            assertFalse("密码读回来了：$secret", "sesame" in secret)
        }

    @Test
    fun screenOffPausesThePageAndNextUseContinuesIt() =
        LocalPage(TICK_PAGE).use { page ->
            browser("open", "url" to page.url)
            sleepScreen()
            try {
                val before = ticks()
                // 操作做完 10 秒才歇下，歇够 15 秒再看：没歇的话要多出两百多下
                awaitUptime(before.up + 25)
                val after = ticks()
                assertTrue(
                    "息屏后网页还在跑：${before.count} → ${after.count}",
                    after.count - before.count in 0..170,
                )
                assertEquals("应当还是原来那个页面", before.born, after.born)

                // 亮一下屏、没人用浏览器又息掉：网页照样停着
                awaitUptime(after.up + 12)
                Device.sh("input keyevent KEYCODE_WAKEUP")
                waitUntil("亮屏", 10_000) { awake() }
                sleepScreen()
                awaitUptime(after.up + 27)
                val again = ticks()
                assertTrue(
                    "再次息屏后网页还在跑：${after.count} → ${again.count}",
                    again.count - after.count in 0..170,
                )
            } finally {
                Device.sh("input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard")
            }
        }

    private fun awake() = "mWakefulness=Awake" in Device.sh("dumpsys power")

    private fun sleepScreen() {
        Device.sh("input keyevent KEYCODE_SLEEP")
        waitUntil("息屏", 10_000) { !awake() }
    }

    private fun uptime(): Long = Device.sh("cat /proc/uptime").substringBefore('.').toLong()

    private fun awaitUptime(seconds: Long) =
        waitUntil("网页歇一阵子", 40_000, 1_000) { uptime() >= seconds }

    /** 页面上数到几了、这时开机多少秒、页面是哪一次载入的。 */
    private class Ticks(val count: Int, val up: Long, val born: String)

    private fun ticks(): Ticks {
        val text = browser("read")
        val (count, born) =
            Regex("""ticks=(\d+) born=(\d+)""").find(text)?.destructured
                ?: throw AssertionError("读不到计数：$text")
        return Ticks(count.toInt(), uptime(), born)
    }

    /** 调一次 browser 工具，返回交给 Claude 的文字；[ok] 是应不应该成功。 */
    private fun browser(
        action: String,
        vararg arguments: Pair<String, Any>,
        ok: Boolean = true,
    ): String {
        val replies =
            BridgeClient.talk(
                "browser-use",
                BridgeClient.call(2, "browser", "action" to action, *arguments),
            )
        val result =
            replies.byId[2]?.optJSONObject("result")
                ?: throw AssertionError("browser $action 没有结果：$replies")
        val text = result.getJSONArray("content").getJSONObject(0).getString("text")
        assertEquals("browser $action 的成败不对：$text", ok, !result.optBoolean("isError"))
        return text
    }

    private companion object {
        const val LAYOUT_PAGE =
            """<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width">
<title>layout</title><p id=facts></p>
<button style="position:fixed;right:0;bottom:0;width:80px;height:60px" onclick="this.textContent='corner hit'">corner</button>
<script>
function show() { facts.textContent = 'width=' + innerWidth + ' mobile=' + /Android|Mobile/.test(navigator.userAgent) + ' hint=' + (navigator.userAgentData ? navigator.userAgentData.mobile : 'none'); }
show(); addEventListener('resize', show);
</script>"""

        const val FORM_PAGE =
            """<!doctype html><meta charset=utf-8><title>form</title>
<input aria-label=controlled id=c><input aria-label=card id=k><input aria-label=stubborn id=s>
<div aria-label=editor id=e contenteditable style="min-height:30px;border:1px solid"></div>
<input aria-label=day id=d type=date><input aria-label=frozen id=f value=fixed><input aria-label=secret id=p type=password>
<p id=out></p>
<script>
var state = { state: '', stubborn: '', editor: '', day: '' };
function show() { out.textContent = Object.keys(state).map(function (k) { return k + '=' + state[k]; }).join(' '); }
// 像 React 那样：事件里记下状态，随后照状态把框里的字写回去
c.addEventListener('input', function () { state.state = c.value; Promise.resolve().then(function () { c.value = state.state; show(); }); });
k.addEventListener('input', function () { k.value = k.value.replace(/\D/g, '').replace(/(.{4})(?=.)/g, '${'$'}1 '); });
// 这两个把直接插进来的字退回去：一个只认改 value，一个像富文本编辑器那样只认粘贴
s.addEventListener('input', function (ev) { if (ev.isTrusted) s.value = state.stubborn; else { state.stubborn = s.value; show(); } });
e.addEventListener('input', function () { e.textContent = state.editor; });
e.addEventListener('paste', function (ev) { ev.preventDefault(); e.textContent = ev.clipboardData.getData('text/plain'); state.editor = e.textContent; show(); });
d.addEventListener('change', function () { state.day = d.value; show(); });
f.addEventListener('input', function () { f.value = 'fixed'; });
show();
</script>"""

        const val TICK_PAGE =
            """<!doctype html><meta charset=utf-8><title>ticks</title><p id=n></p>
<script>
var count = 0, born = Date.now();
function show() { n.textContent = 'ticks=' + count + ' born=' + born; }
show(); setInterval(function () { count++; show(); }, 100);
</script>"""
    }
}
