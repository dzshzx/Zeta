package com.dzshzx.zeta.phone.tools

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceShellTest {
    @Test
    fun splitsSections() {
        val out = "noise\n##a\n1\n2\n##b\n\n##c\nx\n"
        assertEquals(mapOf("a" to "1\n2", "b" to "", "c" to "x"), sections(out))
        assertEquals("echo '##w'; { cmd wifi status ; } 2>&1; ", section("w", "cmd wifi status"))
    }

    @Test
    fun parsesContentRowsWithCommasInLastColumn() {
        val rows =
            contentRows(
                "Row: 0 _id=1, name=a, b, c\nNo result found.\nRow: 1 _id=2, name=",
                listOf("_id", "name"),
            )
        assertEquals(
            listOf(mapOf("_id" to "1", "name" to "a, b, c"), mapOf("_id" to "2", "name" to "")),
            rows,
        )
    }

    /** shell 原样交回输出和退出码，退出码不是 0 算失败；超时按秒数说。 */
    @Test
    fun shellReportsOutputAndExitCode() {
        var asked = 0L
        fun run(
            exit: Int,
            out: String,
            err: String,
            input: kotlinx.serialization.json.JsonObjectBuilder.() -> Unit,
        ): kotlinx.serialization.json.JsonObject =
            DeviceTools.shell(buildJsonObject(input)) { _, timeoutMs ->
                asked = timeoutMs
                com.dzshzx.zeta.core.CommandResult(exit, out, err)
            }
        fun text(result: kotlinx.serialization.json.JsonObject) = result.toString()
        val ok = run(0, "a\n", "") { put("command", "getprop x") }
        assertTrue(text(ok), "a\\n[退出码 0]" in text(ok) && "isError" !in text(ok))
        assertEquals(30_000L, asked)
        val bad =
            run(2, "", "nope") {
                put("command", "false")
                put("timeout_seconds", 5)
            }
        assertTrue(
            text(bad),
            "[stderr]\\nnope\\n[退出码 2]" in text(bad) && "\"isError\":true" in text(bad),
        )
        assertEquals(5_000L, asked)
        assertTrue(
            "[超过 600 秒，已中止]" in
                text(
                    run(-1, "", com.dzshzx.zeta.core.CommandResult.TIMEOUT) {
                        put("command", "sleep 9999")
                        put("timeout_seconds", 9999)
                    },
                ),
        )
        assertTrue("缺少 command" in text(run(0, "", "") { put("command", " ") }))
        // 标准输出末尾没有换行：标准错误、退出码各起一行
        val both = run(1, "a", "e\n") { put("command", "x") }
        assertTrue(text(both), "\"a\\n[stderr]\\ne\\n[退出码 1]\"" in text(both))
        // 只有空白的标准错误不列
        val blank = run(0, "", "  ") { put("command", "x") }
        assertTrue(text(blank), "\"[退出码 0]\"" in text(blank))
    }

    @Test
    fun formats() {
        assertEquals("45s", spoken(45_000))
        assertEquals("5m30s", spoken(330_000))
        assertEquals("25m", spoken(1_500_000))
        assertEquals("2h5m", spoken(7_500_000))
        assertEquals("1.5 GB", bytes(1_610_612_736))
        assertEquals("512 B", bytes(512))
        assertTrue(PACKAGE_NAME.matches("com.miui.calculator"))
        assertTrue(!PACKAGE_NAME.matches("com.x; rm -rf /"))
    }
}
