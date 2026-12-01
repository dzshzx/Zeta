package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 远程主机的连接检查结果与地址换算。 */
class RemoteHostsTest {

    /** 置顶按主机分开记：手机上的就是会话号（和以前存的一样），远程主机的带编号。 */
    @Test
    fun pinKeysKeepHostsApart() {
        val local = SessionSummary("s1", "/f", "/w", "", "", 0L, backend = Backends.LOCAL)
        val remote = SessionSummary("s1", "/f", "/w", "", "", 0L, backend = "r-1")
        assertEquals("s1", local.pinKey)
        assertEquals("r-1/s1", remote.pinKey)
    }

    /** 设备的名字：起了名字用它，没起时用设备自己报的主机名，还没记下时是地址。起的名字不能和别的设备现在的名字重复，留空是不起。 */
    @Test
    fun namesFallBackToTheDevicesOwn() {
        assertEquals(
            "工作站",
            RemoteHost("r-1", "工作站", "dev-box", "/h", "/h", hostname = "DEVBOX").name,
        )
        assertEquals(
            "DEVBOX",
            RemoteHost("r-1", null, "dev-box", "/h", "/h", hostname = "DEVBOX").name,
        )
        assertEquals("dev-box", RemoteHost("r-1", null, "dev-box", "/h", "/h").name)
        val others = listOf("工作站", "Xiaomi 17")
        assertNull(RemoteHosts.nameProblem("vps", others))
        assertNull(RemoteHosts.nameProblem("  ", others))
        assertTrue(RemoteHosts.nameProblem("工作站", others) != null)
        assertTrue(RemoteHosts.nameProblem(" Xiaomi 17 ", others) != null)
        assertTrue(RemoteHosts.nameProblem("x".repeat(41), others) != null)
    }

    @Test
    fun targetsThatSshCouldMisreadAreRejected() {
        for (ok in listOf("dev-box", "me@example.com", "host.example:2222", "[::1]")) assertTrue(
            ok,
            RemoteHosts.validDebianTarget(ok),
        )
        for (bad in
            listOf("", "-oProxyCommand=sh", "a b", "a'b", "a\"b", "a\\b", "a\nb")) assertFalse(
            bad,
            RemoteHosts.validDebianTarget(bad),
        )
    }

    /** 地址按连法换写法：直连要写明用户；交给 OpenSSH 的端口放进 ssh://（它不认 主机:端口）；别名、主机名只能经 Debian。 两种连法之间来回换，地址不变样。 */
    @Test
    fun targetsConvertBetweenVias() {
        val debian = RemoteHost.Via.Debian
        val direct = RemoteHost.Via.Direct
        assertEquals("me@example.com", RemoteHosts.targetFor(" me@example.com ", debian))
        assertEquals("me@example.com", RemoteHosts.targetFor("me@example.com", direct))
        assertEquals(
            "ssh://me@example.com:2222",
            RemoteHosts.targetFor("me@example.com:2222", debian),
        )
        assertEquals(
            "me@example.com:2222",
            RemoteHosts.targetFor("ssh://me@example.com:2222", direct),
        )
        assertEquals("ssh://me@[::1]:22", RemoteHosts.targetFor("me@[::1]", debian))
        assertEquals("me@[::1]", RemoteHosts.targetFor("ssh://me@[::1]:22", direct))
        assertEquals("dev-box", RemoteHosts.targetFor("dev-box", debian))
        for (text in listOf("dev-box", "host.example:2222", "")) assertNull(
            text,
            RemoteHosts.targetFor(text, direct),
        )
        // 主机:端口 交给 OpenSSH 会被当成主机名的一部分；像选项的、带空白的不行
        for (text in listOf("host.example:2222", "-oProxyCommand=sh", "a b", "")) assertNull(
            text,
            RemoteHosts.targetFor(text, debian),
        )
        for (text in listOf("me@example.com", "me@example.com:2222", "me@[2001:db8::1]:2200")) {
            val viaDebian = RemoteHosts.targetFor(text, debian)!!
            assertEquals(text, RemoteHosts.targetFor(viaDebian, direct))
            assertEquals(text, RemoteHosts.displayTarget(viaDebian))
        }
        assertEquals("dev-box", RemoteHosts.displayTarget("dev-box"))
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
        // 主机名查到了就带上，查不到（空的）是 null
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
        assertEquals(
            RemoteHosts.Probe.Failed("对方主机拒绝了手机 Debian 中的 SSH 密钥（Permission denied）"),
            probe(
                "",
                com.dzshzx.zeta.core.ssh.SSH_CONNECTION_FAILED,
                "me@example.com: Permission denied (publickey).\n",
            ),
        )
        assertTrue(
            (probe("zeta_home /h\nzeta_claude \nzeta_system Linux x86_64\n")
                    as RemoteHosts.Probe.Failed)
                .reason
                .contains("claude"),
        )
        // zeta-helper 只有 Linux 的 arm64、amd64 两份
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
