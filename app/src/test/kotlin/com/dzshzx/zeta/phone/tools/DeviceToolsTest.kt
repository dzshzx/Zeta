package com.dzshzx.zeta.phone.tools

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceToolsTest {
    private fun names() = DeviceTools.tools.map { it.name }

    @Test
    fun toolsAreFewAndSmall() {
        assertEquals(
            listOf(
                "find_apps",
                "shell",
                "device_state",
                "media",
                "clock",
                "system_setting",
                "app_control",
                "device_info",
                "logcat",
            ),
            names(),
        )
        // 预算约 3k token；英文 JSON 大约 3 到 4 个字符一个 token，现在约 5.5k 字符
        val chars = DeviceTools.tools.sumOf { it.definition.toString().length }
        assertTrue("tool definitions are $chars chars", chars <= 8_000)
    }

    @Test
    fun titlesAreChinese() {
        fun title(name: String, build: kotlinx.serialization.json.JsonObjectBuilder.() -> Unit) =
            DeviceTools.title(name, buildJsonObject(build))
        assertEquals("查看手机开关状态", title("device_state") { put("action", "get") })
        assertEquals(
            "查看蓝牙",
            title("device_state") {
                put("action", "get")
                put("target", "bluetooth")
            },
        )
        assertEquals(
            "打开手电筒",
            title("device_state") {
                put("action", "set")
                put("target", "flashlight")
                put("value", "on")
            },
        )
        assertEquals(
            "关闭 Wi-Fi",
            title("device_state") {
                put("action", "set")
                put("target", "wifi")
                put("value", false)
            },
        )
        assertEquals(
            "将亮度调至 40%",
            title("device_state") {
                put("action", "set")
                put("target", "brightness")
                put("value", 40)
            },
        )
        assertEquals(
            "熄屏时间设为 5 分钟",
            title("device_state") {
                put("action", "set")
                put("target", "screen_timeout")
                put("value", "300")
            },
        )
        assertEquals(
            "响铃模式设为振动",
            title("device_state") {
                put("action", "set")
                put("target", "ringer_mode")
                put("value", "vibrate")
            },
        )
        assertEquals(
            "媒体音量调至 30%",
            title("media") {
                put("action", "set_volume")
                put("stream", "media")
                put("percent", 30)
            },
        )
        assertEquals("下一首", title("media") { put("action", "next") })
        assertEquals(
            "新建闹钟 07:05",
            title("clock") {
                put("action", "add_alarm")
                put("hour", 7)
                put("minute", 5)
            },
        )
        assertEquals(
            "关闭闹钟",
            title("clock") {
                put("action", "update_alarm")
                put("alarm_id", 3)
                put("enabled", false)
            },
        )
        assertEquals(
            "开始倒计时 1 小时 30 分",
            title("clock") {
                put("action", "start_timer")
                put("seconds", 5400)
            },
        )
        assertEquals(
            "冻结 com.miui.calculator",
            title("app_control") {
                put("action", "freeze")
                put("package", "com.miui.calculator")
            },
        )
        assertEquals(
            "安装 app-debug.apk",
            title("app_control") {
                put("action", "install")
                put("path", "/workspace/build/app-debug.apk")
            },
        )
        assertEquals("安装应用", title("app_control") { put("action", "install") })
        assertEquals(
            "卸载 com.x",
            title("app_control") {
                put("action", "uninstall")
                put("package", "com.x")
            },
        )
        assertEquals(
            "清除数据 com.x",
            title("app_control") {
                put("action", "clear_data")
                put("package", "com.x")
            },
        )
        assertEquals("读取已保存的 Wi-Fi 密码", title("device_info") { put("what", "wifi_passwords") })
        assertEquals("读取系统日志 com.x", title("logcat") { put("package", "com.x") })
        assertEquals(
            "修改系统设置 screen_off_timeout",
            title("system_setting") {
                put("action", "put")
                put("namespace", "system")
                put("key", "screen_off_timeout")
            },
        )
    }

    @Test
    fun spokenChinese() {
        assertEquals("30 秒", DeviceTools.spoken(30))
        assertEquals("5 分钟", DeviceTools.spoken(300))
        assertEquals("1 小时", DeviceTools.spoken(3600))
        assertEquals("2 分钟 5 秒", DeviceTools.spoken(125))
        assertEquals("0 秒", DeviceTools.spoken(0))
        assertEquals("1 小时 30 分", DeviceTools.spoken(5400))
        assertEquals("1 小时 1 秒", DeviceTools.spoken(3601))
        assertEquals("2 小时 1 分 5 秒", DeviceTools.spoken(7265))
    }
}
