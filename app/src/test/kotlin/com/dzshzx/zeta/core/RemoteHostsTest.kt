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

    @Test
    fun probeResults() {
        fun probe(stdout: String, code: Int = 0, stderr: String = "") =
            RemoteHosts.parseProbe(CommandResult(code, stdout, stderr))
        val ok =
            "欢迎\nzeta_home /home/user\nzeta_claude 2.1.329 (Claude Code)\nzeta_system Linux x86_64\n"
        assertEquals(RemoteHosts.Probe.Ok("/home/user", "2.1.329", "Linux x86_64"), probe(ok))
        assertEquals(
            RemoteHosts.Probe.Ok("/h", "2.1.329", "Linux aarch64"),
            probe("zeta_home /h\nzeta_claude 2.1.329\nzeta_system Linux aarch64\n"),
        )
        assertEquals(
            "DEVBOX",
            (probe(
                    "zeta_home /h\nzeta_claude 2.1.329\nzeta_system Linux aarch64\nzeta_hostname DEVBOX\n",
                )
                    as RemoteHosts.Probe.Ok)
                .hostname,
        )
        assertNull(
            (probe("zeta_home /h\nzeta_claude 2.1.329\nzeta_system Linux aarch64\nzeta_hostname \n")
                    as RemoteHosts.Probe.Ok)
                .hostname,
        )
        assertTrue(
            (probe("zeta_home /h\nzeta_claude \nzeta_system Linux x86_64\n")
                    as RemoteHosts.Probe.Failed)
                .reason
                .contains("claude"),
        )
        for (system in listOf("Linux riscv64", "Darwin arm64", "")) {
            val failed =
                probe("zeta_home /h\nzeta_claude 2.1.329\nzeta_system $system\n")
                    as RemoteHosts.Probe.Failed
            assertTrue(failed.reason, failed.reason.contains("arm64 和 x86-64 架构的 Linux"))
        }
        assertEquals(RemoteHosts.Probe.Failed("连接超时"), probe("", -1, CommandResult.TIMEOUT))
        assertEquals(
            "无法找到该设备（地址解析失败）",
            RemoteHosts.sshProblem(
                "ssh: Could not resolve hostname nope: Name or service not known",
            ),
        )
    }
}
