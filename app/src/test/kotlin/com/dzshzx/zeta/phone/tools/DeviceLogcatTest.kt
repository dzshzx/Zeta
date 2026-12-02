package com.dzshzx.zeta.phone.tools

import java.time.LocalDateTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceLogcatTest {
    @Test
    fun buildsCommand() {
        assertEquals(
            "logcat -d -v threadtime '*:V' | grep -v '^--------- beginning of' | tail -n 100",
            DeviceLogcat.command(DeviceLogcat.Query()),
        )
        val q =
            DeviceLogcat.Query(
                lines = 50,
                uid = 10282,
                tags = listOf("ActivityManager", "Zeta"),
                level = "W",
                grep = "crash|it's",
                since = LocalDateTime.of(2026, 11, 19, 1, 30, 5),
                buffer = "all",
            )
        assertEquals(
            "logcat -d -v threadtime -b all --uid=10282 -T '11-19 01:30:05.000' -e 'crash|it'\\''s' 'ActivityManager:W' 'Zeta:W' '*:S'" +
                " | grep -v '^--------- beginning of' | tail -n 50",
            DeviceLogcat.command(q),
        )
        assertTrue(DeviceLogcat.command(DeviceLogcat.Query(lines = 9999)).endsWith("tail -n 500"))
    }

    @Test
    fun uidAndTags() {
        assertEquals(
            10282,
            DeviceLogcat.parseUid(
                "package:com.miui.calculator2 uid:10999\npackage:com.miui.calculator uid:10282\n",
                "com.miui.calculator",
            ),
        )
        assertEquals(null, DeviceLogcat.parseUid("", "com.x"))
        // 装在主用户和分身空间里的应用会列出两个 uid，取主用户的
        assertEquals(
            10226,
            DeviceLogcat.parseUid(
                "package:com.android.systemui uid:10226,99910226",
                "com.android.systemui",
            ),
        )
        assertEquals(
            listOf("VRI[NotificationShade]"),
            DeviceLogcat.parseTags("VRI[NotificationShade]"),
        )
        assertEquals(listOf("A", "b.c"), DeviceLogcat.parseTags(" A, b.c ,"))
        assertTrue(runCatching { DeviceLogcat.parseTags("bad tag") }.exceptionOrNull() is ToolError)
    }

    @Test
    fun trimsLongOutput() {
        val long = "x".repeat(5000)
        assertEquals("x".repeat(1000) + "…", DeviceLogcat.trim(long))
        val many = (1..200).joinToString("\n") { "y".repeat(999) }
        val trimmed = DeviceLogcat.trim(many)
        assertTrue(trimmed.startsWith("(older 140 lines omitted to fit)\n"))
        assertTrue(trimmed.length <= DeviceLogcat.MAX_CHARS + 100)
    }
}
