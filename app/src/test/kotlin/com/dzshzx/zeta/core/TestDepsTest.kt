package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class TestDepsTest {
    @Test
    fun requireFailsWithAssertionErrorAndNeverSkips() {
        TestDeps.require("present-dep", present = true)
        val err =
            assertThrows(AssertionError::class.java) {
                TestDeps.require("missing-tool", present = false)
            }
        assertTrue(err.message!!.contains("missing-tool"))
    }

    @Test
    fun buildSearchPathDoesNotLeakUserHome() {
        val isolatedHome = "/tmp/zeta-isolated-home"
        val userHome = System.getProperty("user.home")
        val path = TestDeps.buildSearchPath(home = isolatedHome, path = "/usr/bin:/bin")
        assertEquals("$isolatedHome/.local/bin:/usr/bin:/bin", path)
        if (!userHome.isNullOrEmpty() && userHome != isolatedHome) {
            assertFalse(
                "searchPath 不应泄漏 JVM user.home：$path",
                path.split(':').contains("$userHome/.local/bin"),
            )
        }
        assertEquals("/usr/bin", TestDeps.buildSearchPath(home = null, path = "/usr/bin"))
        assertEquals("/usr/bin", TestDeps.buildSearchPath(home = "", path = "/usr/bin"))
    }
}
