package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteHostsTest {

    @Test
    fun pinKeysKeepHostsApart() {
        val hostA = SessionSummary("s1", "/f", "/w", "", "", 0L, backend = "r-a")
        val hostB = SessionSummary("s1", "/f", "/w", "", "", 0L, backend = "r-b")
        assertEquals("r-a/s1", hostA.pinKey)
        assertEquals("r-b/s1", hostB.pinKey)
    }

    @Test
    fun namesFallBackToTheDevicesOwn() {
        assertEquals(
            "工作站",
            RemoteHost("r-1", "工作站", "me@dev-box", "/h", "/h", hostname = "DEVBOX").name,
        )
        assertEquals(
            "DEVBOX",
            RemoteHost("r-1", null, "me@dev-box", "/h", "/h", hostname = "DEVBOX").name,
        )
        assertEquals("me@dev-box", RemoteHost("r-1", null, "me@dev-box", "/h", "/h").name)
        val others = listOf("工作站", "Xiaomi 17")
        assertNull(RemoteHosts.nameProblem("vps", others))
        assertNull(RemoteHosts.nameProblem("  ", others))
        assertTrue(RemoteHosts.nameProblem("工作站", others) != null)
        assertTrue(RemoteHosts.nameProblem(" Xiaomi 17 ", others) != null)
        assertTrue(RemoteHosts.nameProblem("x".repeat(41), others) != null)
    }

    @Test
    fun directTargetsNormalizeAndRejectInvalidInputs() {
        assertEquals("me@example.com", RemoteHosts.directTarget(" me@example.com "))
        assertEquals("me@example.com:2222", RemoteHosts.directTarget("ssh://me@example.com:2222"))
        assertEquals("me@[::1]", RemoteHosts.directTarget("ssh://me@[::1]:22"))
        assertEquals("me@example.com", RemoteHosts.displayTarget("ssh://me@example.com:22"))
        assertEquals("me@example.com:2222", RemoteHosts.displayTarget("ssh://me@example.com:2222"))
        for (text in listOf("dev-box", "host.example:2222", "", "-oProxyCommand=sh", "a b")) {
            assertNull(text, RemoteHosts.directTarget(text))
        }
    }
}
