package com.dzshzx.zeta.phone

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.AppPackages
import com.dzshzx.zeta.phone.tools.CallContext
import com.dzshzx.zeta.phone.tools.DeviceTools
import com.dzshzx.zeta.phone.tools.Shell
import com.dzshzx.zeta.phone.tools.ToolError
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 几个手机工具交给 Claude 的话：app_control 不卸载、不清除 Zeta 自己和系统离不开的包，装好后说装了什么；screen_record 主屏
 * 被指到别的屏、没在录时怎么说；tap 的 count 超出时怎么说。真的装卸、手势识别、编码与系统录屏在模拟器上验 （devicetest 的 PhoneToolGapsTest）。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class PhoneToolRepliesTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    /** 按命令开头答话的假 root shell，记下收到的命令。 */
    private class FakeShell(private val answers: List<Pair<String, String>> = emptyList()) : Shell {
        val commands = ArrayList<String>()

        override fun run(command: String, timeoutMs: Long): CommandResult {
            commands += command
            val out = answers.firstOrNull { command.startsWith(it.first) }?.second.orEmpty()
            return CommandResult(0, out, "")
        }
    }

    private fun text(result: JsonObject): String =
        ((result["content"] as JsonArray)[0] as JsonObject).str("text").orEmpty()

    private fun appControl(action: String, packageName: String): JsonObject =
        DeviceTools.call(
            CallContext(app, Backends.LOCAL),
            "app_control",
            buildJsonObject {
                put("action", action)
                put("package", packageName)
            },
        )

    @Test
    fun zetaItselfIsNotUninstalled() {
        val result = appControl("uninstall", app.packageName)
        assertEquals(true, result.bool("isError"))
        assertEquals("${app.packageName} 是系统或 Zeta 自己离不开的包，不卸载", text(result))
    }

    @Test
    fun systemUiDataIsNotCleared() {
        val result = appControl("clear_data", "com.android.systemui")
        assertEquals(true, result.bool("isError"))
        assertEquals("com.android.systemui 是系统或 Zeta 自己离不开的包，不清除数据", text(result))
    }

    @Test
    fun rootManagersAreProtected() {
        for (pkg in listOf("com.sukisu.nova", "com.topjohnwu.magisk", "me.bmax.apatch")) {
            val result = appControl("freeze", pkg)
            assertEquals(true, result.bool("isError"))
            assertEquals("$pkg 是系统或 Zeta 自己离不开的包，不冻结", text(result))
        }
        val err =
            assertThrows(ToolError::class.java) {
                AppPackages.install(
                    app,
                    installShell(alreadyInstalled = true),
                    "/sdcard/Download/nova.apk",
                ) {
                    AppPackages.Apk("com.sukisu.nova", "3.0.0-r1", "SukiSU Nova")
                }
            }
        assertEquals("com.sukisu.nova 是系统或 Zeta 自己离不开的包，不覆盖安装", err.message)
    }

    /** 包没装过（[alreadyInstalled] 为 false）或已经装着，pm install 报成功。 */
    private fun installShell(alreadyInstalled: Boolean) =
        FakeShell(
            listOf(
                "pm list packages" to
                    if (alreadyInstalled) "package:com.dzshzx.zeta.probe\n" else "",
                "/system/bin/cat" to "Success\n",
            ),
        )

    /** 抄过来的 APK 读出来是探针应用（解析 APK 要系统的包管理，这里直接给出结果）。 */
    private val probe = { _: File -> AppPackages.Apk("com.dzshzx.zeta.probe", "1.0", "Zeta Probe") }

    @Test
    fun installSaysWhatWasInstalledOrUpdated() {
        val fresh = installShell(alreadyInstalled = false)
        assertEquals(
            "installed Zeta Probe (com.dzshzx.zeta.probe) version 1.0",
            AppPackages.install(app, fresh, "/sdcard/Download/probe.apk", probe),
        )
        assertTrue(fresh.commands.any { it.contains("| pm install -r -t -S ") })
        assertEquals(
            "updated Zeta Probe (com.dzshzx.zeta.probe) version 1.0",
            AppPackages.install(
                app,
                installShell(alreadyInstalled = true),
                "/sdcard/Download/probe.apk",
                probe,
            ),
        )
    }

    @Test
    fun screenRecordExplainsWhyItCannot() {
        val settings = Settings.of(app)
        settings.env =
            LinuxEnvConfig("/data/local/zeta/debian/rootfs/", "zeta", 5000, 5000, "/home/zeta", "/")
        val sh = FakeShell()
        val recorder = ScreenRecorder(app, settings, sh)
        val idle = recorder.stop("stop")
        assertEquals(true, idle.bool("isError"))
        assertEquals("现在没有在录屏：先用 screen_record action=start", text(idle))
        // Zeta 的「主屏」被调试设置指到了别的屏：系统的 screenrecord 录不了，不起它
        val redirected = recorder.start(RecordTarget.Main(5), null)
        assertEquals(true, redirected.bool("isError"))
        assertEquals(
            "主屏现在指到了 display 5（调试用的设置），系统的 screenrecord 只录得了真正的屏幕",
            text(redirected),
        )
        assertTrue("没有发任何 root 命令", sh.commands.isEmpty())
        assertEquals(
            "没录起来，停也是没在录",
            "现在没有在录屏：先用 screen_record action=start",
            text(recorder.stop("stop")),
        )
    }

    @Test
    fun tapCountOutOfRangeSaysTheRange() {
        val count = tapCount(Json.parseToJsonElement("""{"count":5}""").jsonObject)
        assertEquals("count 只能是 1 到 3（2 是双击）", count.problem)
    }
}
