package com.dzshzx.zeta.core.hub

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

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
                   {"name":"claude","email":"a@example.invalid","subscription":"max","current":true,"expired":true},
                   {"name":"claude-b","email":"b@example.invalid","subscription":"pro","expired":false}],
                 "quota":{"login_ended":true,"footnote":"登录已失效","windows":[]}}
                """,
            )
        val state = patch.state!!
        assertTrue(state.current!!.expired)
        assertEquals(listOf(true, false), state.all.map { it.expired })
        assertTrue(patch.quota!!.loginEnded)
        assertEquals("登录已失效", patch.quota!!.footnote)
        assertTrue(patch.quota!!.windows.isEmpty())
    }

    @Test
    fun loginEndedOnSavedAccountOnly() {
        val patch =
            decode(
                """
                {"loaded":true,
                 "accounts":[
                   {"name":"claude","email":"a@example.invalid","subscription":"max","current":true,"expired":false},
                   {"name":"claude-b","email":"b@example.invalid","subscription":"pro","expired":true}],
                 "quota":{"login_ended":false,"footnote":"","windows":[]}}
                """,
            )
        val state = patch.state!!
        assertFalse(state.current!!.expired)
        assertEquals(listOf(false, true), state.all.map { it.expired })
        assertFalse(patch.quota!!.loginEnded)
    }
}
