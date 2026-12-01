package com.dzshzx.zeta.core.hub

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 中枢给 Android 桥的 `accounts` JSON（`hub/mobile` 的 `Accounts`）里登录已失效的标记：账号上的 `login_ended`、顶层的
 * `quota_login_ended`，为假时省略。
 */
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
                   {"name":"claude","email":"a@example.invalid","subscription":"max","current":true,"expired":true,"login_ended":true},
                   {"name":"claude-b","email":"b@example.invalid","subscription":"pro","expired":false}],
                 "quota_login_ended":true}
                """,
            )
        val state = patch.state!!
        assertTrue(state.current!!.loginEnded)
        assertTrue(state.current.expired(now = 0L))
        assertEquals(listOf(true, false), state.all.map { it.loginEnded })
        assertTrue(patch.quotaLoginEnded)
        assertNull(patch.quotaSnapshot)
    }

    @Test
    fun loginEndedOnSavedAccountOnly() {
        val patch =
            decode(
                """
                {"loaded":true,
                 "accounts":[
                   {"name":"claude","email":"a@example.invalid","subscription":"max","current":true,"expired":false},
                   {"name":"claude-b","email":"b@example.invalid","subscription":"pro","expired":true,"login_ended":true}],
                 "quota_snapshot":{"windows":[],"updatedAt":"2026-11-18T07:00:00Z"}}
                """,
            )
        val state = patch.state!!
        assertFalse(state.current!!.expired(now = 0L))
        assertEquals(listOf(false, true), state.all.map { it.expired(now = 0L) })
        assertFalse(patch.quotaLoginEnded)
    }

    @Test
    fun relayHidesLoginEnded() {
        val patch =
            decode("""{"loaded":true,"accounts":[],"relay":"deepseek","quota_login_ended":true}""")
        assertFalse(patch.quotaLoginEnded)
    }
}
