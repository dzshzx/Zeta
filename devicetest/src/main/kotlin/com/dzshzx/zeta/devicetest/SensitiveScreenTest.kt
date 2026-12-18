package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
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
 * 敏感画面不截图：不许截屏的窗口（FLAG_SECURE）和焦点在密码框里时，系统真的让手机工具认得出来，screen 要截图时只回一句原因；
 * 往密码框里输入以后结果里标明是密码框，也不把填的字读回来。 拿探针应用的 SecretActivity 在后台屏幕上试，假 Claude 经 Zeta 真调手机工具。 几种情形怎么判断、怎么说由
 * PhoneToolsOrchestrationTest 覆盖，记录里抹掉填的字由 helper/transcript/secret_test.go 覆盖。
 */
class SensitiveScreenTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun secureWindowAndPasswordAreNotCaptured() {
        val apk = Device.instrumentation.context.assets.open("probe.apk").use { it.readBytes() }
        Device.writeFile(PROBE_APK, apk)
        try {
            Device.sh("pm install -r $PROBE_APK")
            FakeClaude.play(
                turn(
                    "假 Claude · 敏感画面",
                    Step.phone("open_app", "app" to PROBE, "uri" to "zeta-probe://secure"),
                    Step.phone("wait", "match" to "probe secure page", "timeout_ms" to 15_000),
                    Step.phone("screen", "screenshot" to true),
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
            expect(results.await(3, TOOL_MS), "这个界面不许截屏（安全窗口），没有截图")
            expect(results.await(6, TOOL_MS), "填的是密码框，内容不显示")
            val password = results.await(7, TOOL_MS)
            expect(password, "正在输入密码，没有截图")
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
