package com.dzshzx.zeta.core

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlanNameTest {
    private fun obj(text: String): JsonObject = Json.parseToJsonElement(text).jsonObject

    @Test
    fun accountShowsThePlanNameTheCoreGives() {
        val accounts =
            listOf(
                ClaudeAccount("claude", "a@example.com", "", "", "max", planName = "Ultra"),
                ClaudeAccount("claude-b", "b@example.com", "", "", "max", planName = "Max"),
                ClaudeAccount("claude-c", "c@example.com", "", "", "pro"),
                ClaudeAccount("claude-d", "d@example.com", "", "", "enterprise"),
                ClaudeAccount("claude-e", "e@example.com", "", "", ""),
            )
        assertEquals("Ultra", accounts.first().plan)
        assertEquals("max", accounts.first().subscription)
        assertEquals(
            listOf("Ultra", "Max", "Pro", "Enterprise", ""),
            accounts.map { it.plan },
        )
    }

    @Test
    fun loginStatusUsesThePlanNameOfTheListedAccount() {
        val status = obj("""{"loggedIn":true,"email":"a@example.com","subscriptionType":"max"}""")
        val ultra = ClaudeAccount("claude", "a@example.com", "", "", "max", planName = "Ultra")
        assertEquals("Ultra", AccountStatus.fromAuthStatus(status, ultra).plan)
        assertEquals("Max", AccountStatus.fromAuthStatus(status, null).plan)
        val bare = ClaudeAccount("claude", "a@example.com", "", "", "max")
        assertEquals("Max", AccountStatus.fromAuthStatus(status, bare).plan)
        val apiKey = obj("""{"loggedIn":true,"email":null}""")
        assertNull(AccountStatus.fromAuthStatus(apiKey, null).plan)
        val out = obj("""{"loggedIn":false}""")
        assertNull(AccountStatus.fromAuthStatus(out, ultra).plan)
    }
}
