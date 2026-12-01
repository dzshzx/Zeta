package com.dzshzx.zeta.core.hub

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 中枢给 Android 桥的 `accounts` JSON 里登录已失效的标记：账号上的 `loginEnded`、额度快照里的 `loginEnded`，为假时可能省略。 */
class HubAccountsDecoderTest {
    private fun decode(text: String) =
        HubAccountsDecoder.decode(Json.parseToJsonElement(text).jsonObject)

    @Test
    fun loginEndedOnCurrentAccountAndQuota() {
        val patch =
            decode(
                """
                {"loaded":true,
                 "accounts":[
                   {"name":"claude","email":"a@example.invalid","subscription":"max","current":true,"loginEnded":true},
                   {"name":"claude-b","email":"b@example.invalid","subscription":"pro"}],
                 "quota_snapshot":{"windows":null,"unavailable":true,"loginEnded":true,"updatedAt":"2026-11-18T07:00:00Z"}}
                """,
            )
        val state = patch.state!!
        assertTrue(state.current!!.loginEnded)
        assertTrue(state.current.expired(now = 0L))
        assertEquals(listOf(true, false), state.all.map { it.loginEnded })
        assertTrue(patch.quotaSnapshot!!.loginEnded)
    }

    @Test
    fun loginEndedOnSavedAccountOnly() {
        val patch =
            decode(
                """
                {"loaded":true,
                 "accounts":[
                   {"name":"claude","email":"a@example.invalid","subscription":"max","current":true},
                   {"name":"claude-b","email":"b@example.invalid","subscription":"pro","loginEnded":true}],
                 "quota_snapshot":{"windows":[],"updatedAt":"2026-11-18T07:00:00Z"}}
                """,
            )
        val state = patch.state!!
        assertFalse(state.current!!.expired(now = 0L))
        assertEquals(listOf(false, true), state.all.map { it.expired(now = 0L) })
        assertFalse(patch.quotaSnapshot!!.loginEnded)
    }
}
