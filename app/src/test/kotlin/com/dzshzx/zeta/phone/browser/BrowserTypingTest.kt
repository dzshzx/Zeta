package com.dzshzx.zeta.phone.browser

import com.dzshzx.zeta.phone.SECRET_TYPED_MARK
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class BrowserTypingTest {
    private fun json(text: String) = Json.parseToJsonElement(text).jsonObject

    private val what = """"what":{"id":7,"tag":"input","type":"text","name":"卡号"}"""

    @Test
    fun acceptedTextIsReportedPlainly() {
        val typed = json("""{"ok":true,"same":true,"length":3,"value":"abc",$what}""")
        assertNull(BrowserTyping.rejected(typed, "abc"))
        assertEquals(listOf("在 [7] 输入框 \"卡号\" 里输入了 3 个字"), BrowserTyping.done(typed, "abc"))
    }

    @Test
    fun reformattedTextCountsAsTypedButIsShown() {
        val typed =
            json(
                """{"ok":true,"same":false,"unchanged":false,"length":9,"value":"1234 5678",$what}""",
            )
        assertNull(BrowserTyping.rejected(typed, "12345678"))
        assertTrue("1234 5678" in BrowserTyping.done(typed, "12345678")[1])
    }

    @Test
    fun revertedTextIsAFailure() {
        val typed =
            json("""{"ok":true,"same":false,"unchanged":true,"length":2,"value":"旧的",$what}""")
        assertTrue("现在还是“旧的”" in BrowserTyping.rejected(typed, "新的")!!)
        val emptied = json("""{"ok":true,"same":false,"unchanged":false,"length":0,$what}""")
        assertTrue("现在是空的" in BrowserTyping.rejected(emptied, "新的")!!)
    }

    @Test
    fun passwordNeverShowsItsContent() {
        val typed =
            json(
                """{"ok":true,"same":false,"unchanged":false,"secret":true,"length":4,"value":"",$what}""",
            )
        val said = BrowserTyping.done(typed, "hunter2").joinToString()
        assertTrue(SECRET_TYPED_MARK in said)
        assertFalse("hunter2" in said)
    }

    @Test
    fun wrongDateSaysHowToWriteIt() {
        val begun = json("""{"error":"format","type":"date","min":"2026-01-01",$what}""")
        val said = BrowserTyping.problem(begun, "1 月 3 日")!!
        assertTrue(said, "2026-01-31" in said && "最小 2026-01-01" in said)
    }
}
