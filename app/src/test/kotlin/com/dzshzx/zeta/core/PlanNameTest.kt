package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

class PlanNameTest {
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
}
