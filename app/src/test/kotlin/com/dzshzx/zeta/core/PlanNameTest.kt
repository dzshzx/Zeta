package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

class PlanNameTest {
    @Test
    fun accountShowsThePlanNameTheCoreGives() {
        val accounts =
            listOf(
                HarnessAccount("claude", "a@example.com", "", "", "max", planName = "Ultra"),
                HarnessAccount("claude-b", "b@example.com", "", "", "max", planName = "Max"),
                HarnessAccount("claude-c", "c@example.com", "", "", "pro"),
                HarnessAccount("claude-d", "d@example.com", "", "", "enterprise"),
                HarnessAccount("claude-e", "e@example.com", "", "", ""),
            )
        assertEquals("Ultra", accounts.first().plan)
        assertEquals("max", accounts.first().subscription)
        assertEquals(
            listOf("Ultra", "Max", "Pro", "Enterprise", ""),
            accounts.map { it.plan },
        )
    }
}
