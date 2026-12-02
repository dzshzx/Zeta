package com.dzshzx.zeta.phone.tools

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class NoteToolsTest {
    @Test
    fun oneSmallTool() {
        val json =
            kotlinx.serialization.json.JsonArray(NoteTools.tools.map { it.definition }).toString()
        println("note tools definition: ${json.length} chars")
        assertTrue("definition is ${json.length} chars", json.length <= 1_500)
        assertEquals(listOf("edit_note"), NoteTools.tools.map { it.name })
    }

    @Test
    fun titlesAreChinese() {
        fun title(vararg pairs: Pair<String, String>) =
            NoteTools.title("edit_note", buildJsonObject { pairs.forEach { (k, v) -> put(k, v) } })
        assertEquals("新建便签「Zeta 测试」", title("action" to "create", "title" to " Zeta 测试 "))
        assertEquals("新建便签「一二三四五六七八九十一二…」", title("action" to "create", "title" to "一二三四五六七八九十一二三"))
        assertEquals("新建便签", title("action" to "create"))
        assertEquals("修改便签", title("action" to "update"))
        assertEquals("修改便签", title("action" to "delete"))
    }
}
