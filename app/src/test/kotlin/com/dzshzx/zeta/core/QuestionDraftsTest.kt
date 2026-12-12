package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Test

class QuestionDraftsTest {
    private val q = Question("问题", "", emptyList(), false, answerKey = "id")
    private val request =
        PermissionRequest(
            "req",
            "AskUserQuestion",
            JsonObject(emptyMap()),
            questions = listOf(q),
            asyncQuestion = true,
        )

    @Test
    fun restoreOnlyAfterFailure() {
        val drafts = QuestionDrafts()
        drafts.of(q).other = "保留"
        lateinit var finish: (Boolean) -> Unit
        drafts.submit(request) { finish = it }
        drafts.submit(request) { error("重复提交") }
        assertEquals("", drafts.recover(emptyList()))
        finish(false)
        assertEquals("", drafts.recover(listOf(request)))
        assertEquals("保留", drafts.of(q).other)
        assertEquals("> 问题\n\n保留", drafts.recover(emptyList()))
        assertEquals("", drafts.recover(emptyList()))
    }

    @Test
    fun clearOnlySentText() {
        val drafts = QuestionDrafts()
        drafts.of(q).other = "发送"
        drafts.submit(request) { it(true) }
        assertEquals("", drafts.recover(emptyList()))
        drafts.of(q).other = "发送"
        drafts.submit(request) { done ->
            drafts.of(q).other = "后来输入"
            done(true)
        }
        assertEquals("> 问题\n\n后来输入", drafts.recover(emptyList()))
    }
}
