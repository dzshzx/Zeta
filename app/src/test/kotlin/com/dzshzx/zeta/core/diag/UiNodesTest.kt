package com.dzshzx.zeta.core.diag

import org.junit.Assert.assertEquals
import org.junit.Test

class UiNodesTest {
    @Test
    fun oneNodeIsOneLineOfFourColumns() {
        val line = UiNodes.line(610, 80, "继续执行\n下一步\t2", "")
        assertEquals("610\t80\t继续执行 下一步 2\t", line)
        assertEquals(4, line.split('\t').size)
        assertEquals("1\t2\t\t点按展开控制", UiNodes.line(1, 2, "", "点按展开控制"))
    }

    @Test
    fun normalizeTagStripsPackageIdPrefixAndFlattensWhitespace() {
        assertEquals(
            "diff_prev_file",
            UiNodes.normalizeTag("com.dzshzx.zeta.dev:id/diff_prev_file"),
        )
        assertEquals("plain_tag next", UiNodes.normalizeTag("plain_tag\nnext\t"))
        assertEquals("", UiNodes.normalizeTag(""))
    }

    @Test
    fun jsonEscapeHandlesQuotesSlashesAndControlCharacters() {
        assertEquals(
            "\"a\\\"b\\\\c\\n\\r\\t\\b\\f\\u0000\\u001f\"",
            UiNodes.jsonEscape("a\"b\\c\n\r\t\b\u000C\u0000\u001f"),
        )
    }

    @Test
    fun encodeJsonProducesCompactSingleLinePayload() {
        val nodes =
            listOf(
                UiNodes.NodeJson(
                    index = 0,
                    windowId = 12,
                    depth = 4,
                    className = "android.widget.Button",
                    tag = UiNodes.normalizeTag("com.dzshzx.zeta.dev:id/diff_prev_file"),
                    text = "上一文件",
                    desc = "返回\"前\"一个\n文件",
                    left = 142,
                    top = 2390,
                    right = 298,
                    bottom = 2486,
                    clickable = true,
                    scrollable = false,
                    editable = false,
                    enabled = true,
                    selected = false,
                ),
                UiNodes.NodeJson(
                    index = 1,
                    windowId = 12,
                    depth = 3,
                    className = "android.view.View",
                    tag = "diff_file_tab_1",
                    text = "reflect.go",
                    desc = "",
                    left = 200,
                    top = 240,
                    right = 420,
                    bottom = 320,
                    clickable = true,
                    scrollable = true,
                    editable = true,
                    enabled = false,
                    selected = true,
                ),
            )
        val want =
            "{\"display\":2,\"width\":1220,\"height\":2656,\"nodes\":[" +
                "{\"index\":0,\"window_id\":12,\"depth\":4,\"class_name\":\"android.widget.Button\"," +
                "\"tag\":\"diff_prev_file\",\"text\":\"上一文件\",\"desc\":\"返回\\\"前\\\"一个\\n文件\"," +
                "\"bounds\":[142,2390,298,2486],\"clickable\":true,\"scrollable\":false," +
                "\"editable\":false,\"enabled\":true,\"selected\":false}," +
                "{\"index\":1,\"window_id\":12,\"depth\":3,\"class_name\":\"android.view.View\"," +
                "\"tag\":\"diff_file_tab_1\",\"text\":\"reflect.go\",\"desc\":\"\"," +
                "\"bounds\":[200,240,420,320],\"clickable\":true,\"scrollable\":true," +
                "\"editable\":true,\"enabled\":false,\"selected\":true}" +
                "]}"
        assertEquals(want, UiNodes.encodeJson(2, 1220, 2656, nodes))
        assertEquals(
            "{\"display\":0,\"width\":1080,\"height\":2400,\"nodes\":[]}",
            UiNodes.encodeJson(0, 1080, 2400, emptyList()),
        )
    }
}
