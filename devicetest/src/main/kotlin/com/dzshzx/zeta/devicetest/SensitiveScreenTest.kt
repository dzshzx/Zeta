package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.ToolResult
import com.dzshzx.zeta.devicetest.kit.ToolResults
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 安全窗口与密码框画面放开截图：FLAG_SECURE 窗口（zeta-probe://secure）与焦点在密码框（zeta-probe://password）均允许直接截屏；
 * 往密码框输入后结果仍标记 SECRET_TYPED_MARK（供聊天记录遮罩显示），且不把密码原文读回控件文本。
 */
class SensitiveScreenTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun secureWindowAndPasswordAllowCaptureAndMaskTypedText() {
        val apk = Device.instrumentation.context.assets.open("probe.apk").use { it.readBytes() }
        Device.writeFile(PROBE_APK, apk)
        try {
            Device.sh("pm install -r $PROBE_APK")
            FakeAgy.play(
                turn(
                    "假 AGY · 敏感画面",
                    Step.phone("open_app", "app" to PROBE, "uri" to "zeta-probe://secure"),
                    Step.phone("wait", "match" to "probe secure page", "timeout_ms" to 15_000),
                    Step.phone("screen", "screenshot" to true),
                    Step.phone("screen", "observe_mode" to "fast_vision"),
                    Step.phone("open_app", "app" to PROBE, "uri" to "zeta-probe://password"),
                    Step.phone("wait", "match" to "probe password", "timeout_ms" to 15_000),
                    Step.phone("type_text", "match" to "probe password", "text" to TYPED),
                    Step.phone("screen", "screenshot" to true),
                    Step.text("好了。"),
                ),
            )
            Zeta.launch()
            Zeta.send("sensitive-screen")
            val results = ToolResults()
            expect(results.await(2, TOOL_MS), "probe secure page")
            val secureShot = results.await(3, TOOL_MS)
            expect(secureShot, "image_size=")
            assertFalse(
                "安全页截图不应为空白/纯黑帧：${secureShot.text.take(400)}",
                "[blank_surface]" in secureShot.text,
            )
            val secureFast = results.await(4, TOOL_MS)
            expect(secureFast, "image_size=")
            assertFalse(
                "安全页 fast_vision 截图不应为空白/纯黑帧：${secureFast.text.take(400)}",
                "[blank_surface]" in secureFast.text,
            )
            expect(results.await(7, TOOL_MS), "填的是密码框，内容不显示")
            val password = results.await(8, TOOL_MS)
            expect(password, "image_size=")
            assertFalse("密码框里的字读回来了：${password.text.take(400)}", TYPED in password.text)
        } finally {
            Device.run("rm -f $PROBE_APK; pm uninstall $PROBE")
        }
    }

    private fun expect(result: ToolResult, want: String) {
        assertTrue(
            "工具结果要含「$want」，实际（出错=${result.error}）：${result.text.take(400)}",
            !result.error && want in result.text,
        )
    }

    private companion object {
        const val PROBE = "com.dzshzx.zeta.probe"
        const val PROBE_APK = "/data/local/tmp/zeta-probe.apk"
        const val TYPED = "open sesame"
        const val TOOL_MS = 30_000L
    }
}
