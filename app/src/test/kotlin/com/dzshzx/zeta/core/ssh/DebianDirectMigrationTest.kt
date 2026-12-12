package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.core.BashShell
import com.dzshzx.zeta.core.LinuxShell
import com.dzshzx.zeta.core.TestDeps
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.hub.HubInitConfig
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.hub.fakeHubAssets
import com.dzshzx.zeta.core.hub.hubBinary
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

class DebianDirectMigrationTest {
    @get:Rule val debianHomeRule = TestDir("zeta-debian-home")
    @get:Rule val remoteHomeRule = TestDir("zeta-remote-home")
    @get:Rule val hubDirRule = TestDir("zeta-migration-hub")
    private val debianHome: File
        get() = debianHomeRule.file

    private val remoteHome: File
        get() = remoteHomeRule.file

    private val hubDir: File
        get() = hubDirRule.file

    private lateinit var assetsDir: File
    private lateinit var ownKey: SshKey
    private lateinit var keyStore: MemorySshKeyStore
    private lateinit var hubClient: ZetaHubClient
    private lateinit var localShell: LinuxShell

    @Before
    fun setUp() {
        assetsDir = fakeHubAssets(hubDir, stamp = "migration-test")
        File(remoteHome, ".local/bin/claude").apply {
            parentFile!!.mkdirs()
            writeText("#!/bin/sh\necho '2.1.400 (Claude Code)'\n")
            setExecutable(true)
        }
        ownKey = SshKey.generate("zeta-own")
        keyStore = MemorySshKeyStore()
        hubClient =
            ZetaHubClient(
                ownKey = { ownKey },
                keyStore = keyStore,
                resolver = { listOf("127.0.0.1") },
                initConfig = {
                    HubInitConfig(
                        dir = hubDir.path,
                        device = "Migration-Test",
                        lang = "zh-Hans",
                        assetsDir = assetsDir.path,
                        timeZone = "UTC",
                        trackRunning = false,
                    )
                },
                program = ::hubBinary,
            )
        localShell = BashShell(debianHome.path)
    }

    @After
    fun tearDown() {
        runCatching { hubClient.shutdown() }
    }

    @Test
    fun migrationChecksProxyTrustHashedKnownHostsAndSavesKeyOnlyOnSuccess() {
        TestDeps.requireSshKeygen()
        val sshDir = File(debianHome, ".ssh").apply { mkdirs() }
        val boxKey = File(sshDir, "id_box")
        assertEquals(
            0,
            ProcessBuilder("ssh-keygen", "-t", "ed25519", "-N", "", "-f", boxKey.path, "-q")
                .start()
                .waitFor(),
        )
        val parsed = hubClient.parseKey(boxKey.readText()) as KeyParseResult.Ok
        val server = TestSshServer(ownKey, remoteHome, authorizedFingerprint = parsed.fingerprint)
        try {
            val port = server.target.port
            val khFile = File(sshDir, "known_hosts")
            File(sshDir, "config")
                .writeText(
                    """
                    Host jump-host
                      HostName 127.0.0.1
                      User zeta-test
                      Port $port
                      ProxyJump bastion
                    Host direct-box
                      HostName 127.0.0.1
                      User zeta-test
                      Port $port
                      IdentityFile ~/.ssh/missing_%p
                      IdentityFile ~/.ssh/id_box
                      UserKnownHostsFile ${khFile.path}
                    """
                        .trimIndent() + "\n",
                )

            val proxy = DebianDirectMigration.probeWithShell(localShell, hubClient, "jump-host")
            assertTrue(proxy.toString(), proxy is DebianDirectMigration.Outcome.UnsupportedProxy)
            assertTrue(keyStore.list().isEmpty())

            val unknown = DebianDirectMigration.probeWithShell(localShell, hubClient, "direct-box")
            assertTrue(unknown.toString(), unknown is DebianDirectMigration.Outcome.ConfirmTrust)
            unknown as DebianDirectMigration.Outcome.ConfirmTrust
            assertFalse(unknown.mismatch)
            assertEquals(server.hostKey, unknown.seenHostKey)
            assertTrue(keyStore.list().isEmpty())
            val actualHostKey = unknown.seenHostKey

            val wrongPub = SshKey.generate().authorizedKey
            khFile.writeText("[127.0.0.1]:$port $wrongPub\n")
            val mismatch = DebianDirectMigration.probeWithShell(localShell, hubClient, "direct-box")
            assertTrue(mismatch.toString(), mismatch is DebianDirectMigration.Outcome.ConfirmTrust)
            assertTrue((mismatch as DebianDirectMigration.Outcome.ConfirmTrust).mismatch)
            assertTrue(keyStore.list().isEmpty())

            khFile.writeText("[127.0.0.1]:$port ssh-ed25519 $actualHostKey\n")
            assertEquals(
                0,
                ProcessBuilder("ssh-keygen", "-H", "-f", khFile.path).start().waitFor(),
            )
            assertTrue(khFile.readText().contains("|1|"))

            val ok = DebianDirectMigration.probeWithShell(localShell, hubClient, "direct-box")
            assertTrue(ok.toString(), ok is DebianDirectMigration.Outcome.Ready)
            ok as DebianDirectMigration.Outcome.Ready
            assertEquals("zeta-test@127.0.0.1:$port", ok.resolvedTarget)
            assertEquals(actualHostKey, ok.probe.hostKey)
            assertNotNull(ok.keyId)
            assertEquals(1, keyStore.list().size)
            assertEquals("id_box", keyStore.list().single().name)
            assertEquals(parsed.fingerprint, keyStore.list().single().fingerprint)
        } finally {
            server.close()
        }
    }
}
