package com.dzshzx.zeta.devicetest

import android.graphics.BitmapFactory
import android.graphics.Color
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.Clean
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.HubPrefs
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 聊天页离线 Mermaid 图表渲染（真实 Android WebView + Canvas PNG 路径）：发一轮带中文 flowchart LR 的假 AGY 回复，
 * 核对图表完成离线渲染、截屏中存在主题着色像素而非黑块退化，并验证源码/图表切换与点击全屏看图返回正常。
 */
class MermaidRenderTest {
    @get:Rule val zeta = ZetaRule()

    private fun zeta(): BySelector = By.displayId(0).pkg(Zeta.PKG)

    @Test
    @ColdStart
    fun flowchartRendersColoredDiagramTogglesSourceAndOpensViewer() {
        // 锁定浅色主题：Miuix 深色模式下 surface 底色本身为纯黑 #000000，不锁定会令纯黑占比断言受模拟器系统深浅色影响。
        HubPrefs.set("dark" to false)
        Zeta.coldStart()
        if (RemoteHost.configured) RemoteHost.authorizeZetaKey()
        waitUntil("冷启动后聊天页与中枢就绪", UI_MS) {
            Clean.onEmptyChat() &&
                (!RemoteHost.configured || Device.ui.hasObject(zeta().text("测试主机")))
        }
        FakeAgy.play(
            turn(
                "假 AGY · Mermaid",
                Step.text(
                    """
                    一、总体数据流

                    ```mermaid
                    flowchart LR
                      A["Stream 剥离器"] --> B{"命中标记?"}
                      B -->|命中| C["底部建议条"]
                      B -->|未命中| D["正文展示"]
                    ```
                    """
                        .trimIndent(),
                ),
            ),
        )
        val log = FakeLog()

        Zeta.send("mermaid-render-check")
        log.awaitResult(1, TURN_MS)

        val diagram =
            waitFor("Mermaid 图表渲染完成", RENDER_MS) {
                Device.ui.findObject(zeta().desc("Mermaid 图表"))
            }
        val bounds = diagram.visibleBounds
        assertTrue(
            "Mermaid 图表区域过小：$bounds",
            bounds.width() > 200 && bounds.height() > 60,
        )

        val dir = Device.arg("artifacts") ?: "/data/local/tmp/zeta-devicetest/manual"
        val shotPath = "$dir/MermaidRenderTest-diagram.png"
        Device.sh("mkdir -p ${Device.q(dir)}")
        Device.screenshot(shotPath)
        val shotBytes = Device.readFile(shotPath)
        val bitmap =
            requireNotNull(BitmapFactory.decodeByteArray(shotBytes, 0, shotBytes.size)) {
                "截屏解码失败：$shotPath（${shotBytes.size} 字节）"
            }
        try {
            val left = bounds.left.coerceIn(0, bitmap.width - 1)
            val top = bounds.top.coerceIn(0, bitmap.height - 1)
            val right = bounds.right.coerceIn(left + 1, bitmap.width)
            val bottom = bounds.bottom.coerceIn(top + 1, bitmap.height)
            var total = 0
            var chromatic = 0
            var pureBlack = 0
            for (y in top until bottom step 2) {
                for (x in left until right step 2) {
                    val px = bitmap.getPixel(x, y)
                    val r = Color.red(px)
                    val g = Color.green(px)
                    val b = Color.blue(px)
                    total++
                    if (maxOf(r, g, b) - minOf(r, g, b) >= 12) chromatic++
                    if (r < 12 && g < 12 && b < 12) pureBlack++
                }
            }
            assertTrue(
                "Mermaid 图表缺少主题着色像素（疑似退化为黑块）：chromatic=$chromatic, pureBlack=$pureBlack, total=$total, bounds=$bounds",
                chromatic >= 150,
            )
            assertTrue(
                "Mermaid 图表纯黑像素占比异常（疑似退化为实心黑矩形）：pureBlack=$pureBlack, total=$total, bounds=$bounds",
                pureBlack * 10 < total,
            )
        } finally {
            bitmap.recycle()
        }

        waitFor("切源码按钮", UI_MS) { Device.ui.findObject(zeta().desc("查看源码")) }.tap("查看源码")
        waitUntil("切到源码视图后可见 flowchart LR", UI_MS) {
            Device.ui.hasObject(zeta().textContains("flowchart LR"))
        }
        waitFor("切图表按钮", UI_MS) { Device.ui.findObject(zeta().desc("查看图表")) }.tap("查看图表")
        waitFor("切回图表视图后可见 Mermaid 图表", UI_MS) {
                Device.ui.findObject(zeta().desc("Mermaid 图表"))
            }
            .tap("Mermaid 图表")

        waitUntil("点击图表后进入全屏看图页", UI_MS) {
            Device.ui.hasObject(zeta().desc("分享"))
        }
        Device.back()
        waitUntil("从全屏看图返回聊天页", UI_MS) {
            !Device.ui.hasObject(zeta().desc("分享")) &&
                Device.ui.hasObject(zeta().desc("Mermaid 图表"))
        }
    }

    private companion object {
        const val TURN_MS = 20_000L
        const val RENDER_MS = 25_000L
        const val UI_MS = 10_000L
    }
}
