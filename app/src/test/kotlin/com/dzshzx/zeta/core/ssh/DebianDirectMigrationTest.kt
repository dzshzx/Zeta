package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.core.LinuxShell
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.HubAssets
import com.dzshzx.zeta.core.hub.HubInitConfig
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.removeTestDir
import java.io.File
import java.nio.file.Files
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** 端到端验证「从 Debian SSH 配置建立直连」：Include 子文件、ProxyJump 拦截、known_hosts 散列匹配与指纹不匹配阻断、成功后才保存私钥。 */
class DebianDirectMigrationTest {
    private lateinit var debianHome: File
    private lateinit var remoteHome: File
    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var ownKey: SshKey
    private lateinit var keyStore: MemorySshKeyStore
    private lateinit var hubClient: ZetaHubClient
    private lateinit var localShell: LinuxShell

    private class LocalBashShell(override val home: String) : LinuxShell {
        override fun start(command: String): Process =
            ProcessBuilder("bash", "-c", command)
                .apply {
                    environment()["HOME"] = home
                    environment()["USER"] = System.getProperty("user.name") ?: "zeta"
                }
                .start()

        override fun kill(process: Process) {
            process.destroyForcibly()
        }
    }

    @Before
    fun setUp() {
        debianHome = Files.createTempDirectory("zeta-debian-home").toFile()
        remoteHome = Files.createTempDirectory("zeta-remote-home").toFile()
        hubDir = Files.createTempDirectory("zeta-migration-hub").toFile()
        assetsDir =
            HubAssets.extract(
                targetDir = File(hubDir, HubAssets.DIR_NAME),
                stamp = "migration-test",
                openAsset = { name -> "#!/bin/sh\necho $name\n".toByteArray().inputStream() },
            )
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
                program = {
                    File(
                        checkNotNull(System.getProperty("zeta.programs.zeta-hub")) {
                            "missing zeta.programs.zeta-hub"
                        },
                    )
                },
            )
        localShell = LocalBashShell(debianHome.path)
    }

    @After
    fun tearDown() {
        runCatching { hubClient.shutdown() }
        removeTestDir(debianHome, remoteHome, hubDir)
    }

    @Test
    fun readAliasesFollowsIncludeFilesWithoutLooping() {
        val sshDir = File(debianHome, ".ssh").apply { mkdirs() }
        val subDir = File(sshDir, "conf.d").apply { mkdirs() }
        File(sshDir, "config")
            .writeText("Include conf.d/*.conf\nHost alpha *\n  HostName 10.0.0.1\n")
        File(subDir, "01.conf")
            .writeText("Include ../config\nHost beta gamma\n  HostName 10.0.0.2\n")

        val aliases = RemoteHosts.readAliases(localShell)
        assertEquals(listOf("alpha", "beta", "gamma"), aliases)
    }

    @Test
    fun migrationChecksProxyTrustHashedKnownHostsAndSavesKeyOnlyOnSuccess() {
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

            // 1. 配了 ProxyJump 必须明说转不了，密钥库保持为空
            val proxy = DebianDirectMigration.probeWithShell(localShell, hubClient, "jump-host")
            assertTrue(proxy.toString(), proxy is DebianDirectMigration.Outcome.UnsupportedProxy)
            assertTrue(keyStore.list().isEmpty())

            // 2. known_hosts 无记录时停下确认，绝不自动信任，也不存密钥
            val unknown = DebianDirectMigration.probeWithShell(localShell, hubClient, "direct-box")
            assertTrue(unknown.toString(), unknown is DebianDirectMigration.Outcome.ConfirmTrust)
            unknown as DebianDirectMigration.Outcome.ConfirmTrust
            assertFalse(unknown.mismatch)
            assertTrue(keyStore.list().isEmpty())
            val actualHostKey = unknown.seenHostKey

            // 3. known_hosts 指纹对不上时停下确认（mismatch=true），不存密钥
            val wrongPub = SshKey.generate().authorizedKey
            khFile.writeText("[127.0.0.1]:$port $wrongPub\n")
            val mismatch = DebianDirectMigration.probeWithShell(localShell, hubClient, "direct-box")
            assertTrue(mismatch.toString(), mismatch is DebianDirectMigration.Outcome.ConfirmTrust)
            assertTrue((mismatch as DebianDirectMigration.Outcome.ConfirmTrust).mismatch)
            assertTrue(keyStore.list().isEmpty())

            // 4. 写入正确的主机公钥并经 ssh-keygen -H 散列化（HashKnownHosts yes），应自动通过校验并仅在成功后保存私钥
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
