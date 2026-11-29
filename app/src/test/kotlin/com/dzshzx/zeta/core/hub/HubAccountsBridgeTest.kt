package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.HelperProgram
import com.dzshzx.zeta.core.NoCore
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.PermissionBehavior
import com.dzshzx.zeta.core.claude.PermissionRule
import com.dzshzx.zeta.core.claude.PermissionsQuery
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.removeTestDir
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import java.io.File
import java.nio.file.Files
import java.security.MessageDigest
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 端到端验证 [HubAccountsBridge] 与 [HubConfigBridge] 对接真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` +
 * 真实 `claude-switch` + 真实 SSH 服务：
 * - 账号列表、切换与「本机/本设备有对话在进行时不让换」约束
 * - 中转保存、切换（切到中转后订阅额度隐藏）与切回账号
 * - 订阅额度经 `zeta-hub` 读取且 Kotlin 侧不另开 `HelperServe` 连接
 * - 模型清单（`claudecfg.models`）、新对话默认值（`config.defaults.*`、`claudecfg.setlocal`、
 *   `device.setharness`）读写与 `remoteClaude` 键口径对齐
 * - Claude Code 工具权限（`config.permissions.*`）经 `zeta-hub` `core` RPC 读写
 * - `zeta-hub` 被 `kill -9` 重启后，账号、额度、默认值与本地 Claude 设置自动恢复
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubAccountsBridgeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var tempDir: File
    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val accountsBridges = mutableListOf<HubAccountsBridge>()
    private val configBridges = mutableListOf<HubConfigBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    private fun hubBinary(): File =
        File(
            checkNotNull(System.getProperty("zeta.programs.zeta-hub")) {
                "测试任务没有传 zeta.programs.zeta-hub（见 app/build.gradle.kts）"
            },
        )

    private fun claudeSwitchBinary(): File {
        val osArch = System.getProperty("os.arch").orEmpty()
        val arch =
            checkNotNull(HelperProgram.archOf(osArch)) {
                "claude-switch 不支持 $osArch"
            }
        val dir =
            File(
                checkNotNull(System.getProperty("zeta.programs.${HelperProgram.CLAUDE_SWITCH}")) {
                    "测试任务没有传 zeta.programs.claude-switch（见 app/build.gradle.kts）"
                },
            )
        return File(dir, "linux-$arch").also { check(it.canExecute()) { "没有可执行的 $it" } }
    }

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-accounts-bridge").toFile().canonicalFile
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir =
            HubAssets.extract(
                targetDir = File(tempDir, HubAssets.DIR_NAME),
                stamp = "accounts-bridge-test",
                openAsset = { name -> "#!/bin/sh\necho $name\n".toByteArray().inputStream() },
            )
        key = SshKey.generate("zeta-accounts-bridge-test")
    }

    @After
    fun tearDown() {
        accountsBridges.forEach { runCatching { it.close() } }
        accountsBridges.clear()
        configBridges.forEach { runCatching { it.close() } }
        configBridges.clear()
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        servers.forEach { runCatching { it.close() } }
        servers.clear()
        removeTestDir(tempDir)
    }

    private fun probeHostKey(target: String): String {
        val probeClient =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir =
                                File(tempDir, "probe-${System.nanoTime()}").apply { mkdirs() }.path,
                            device = "Pixel-Probe",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            timeZone = "UTC",
                            trackRunning = false,
                        )
                    },
                    autoRestart = false,
                    program = ::hubBinary,
                )
                .also(clients::add)
        val reply =
            probeClient.probeCandidates(
                target = target,
                command = "echo ok",
                linuxName = "zeta-test",
                timeZone = "UTC",
                trustedHostKeys = emptyList(),
            )
        val hostKey = checkNotNull(reply.hostKey) { "probe hostKey failed: ${reply.problem}" }
        probeClient.shutdown()
        return hostKey
    }

    private fun startRealHubClient(dir: File, autoRestart: Boolean = true): ZetaHubClient {
        val helperBin = TestHelper.binary
        val switchBin = claudeSwitchBinary()
        return ZetaHubClient(
                ownKey = { key },
                keyStore = MemorySshKeyStore(),
                initConfig = {
                    HubInitConfig(
                        dir = dir.path,
                        device = "Pixel-Accounts",
                        lang = "zh-Hans",
                        assetsDir = assetsDir.path,
                        assetFiles =
                            mapOf(
                                "zeta-helper/linux-amd64" to helperBin.path,
                                "zeta-helper/linux-arm64" to helperBin.path,
                                "claude-switch/linux-amd64" to switchBin.path,
                                "claude-switch/linux-arm64" to switchBin.path,
                            ),
                        timeZone = "UTC",
                        trackRunning = false,
                    )
                },
                autoRestart = autoRestart,
                program = ::hubBinary,
            )
            .also(clients::add)
    }

    private fun newOfflineHub(): ConversationHub {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File(tempDir, "missing-hub-bin") },
                )
                .also(platforms::add)
        return ConversationHub(platform).also { it.convLinks.connect = NoCore }
    }

    private fun seedAccountAndQuota(home: File, uuid: String, email: String) {
        val dollar = '$'
        val fakeBin = File(home, ".local/bin/claude")
        fakeBin.parentFile?.mkdirs()
        fakeBin.writeText(
            """
            #!/bin/bash
            while IFS= read -r line; do
              case "${dollar}line" in
                *'"subtype":"initialize"'*)
                  req_id=$(echo "${dollar}line" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p')
                  echo "{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":\"${dollar}req_id\",\"response\":{\"models\":[{\"value\":\"opus\",\"displayName\":\"Opus 4.6\",\"resolvedModel\":\"claude-opus-4-6\",\"effortLevels\":[\"low\",\"medium\",\"high\"]},{\"value\":\"sonnet\",\"displayName\":\"Sonnet 4.6\",\"resolvedModel\":\"claude-sonnet-4-6\"}]}}}"
                  ;;
              esac
            done
            """
                .trimIndent() + "\n",
        )
        fakeBin.setExecutable(true)
        File(home, ".claude.json")
            .writeText("""{"oauthAccount":{"accountUuid":"$uuid","emailAddress":"$email"}}""")
        File(home, ".claude/.credentials.json").apply {
            parentFile?.mkdirs()
            writeText(
                """{"claudeAiOauth":{"accessToken":"fake-$uuid","refreshToken":"fake-r-$uuid","subscriptionType":"max"}}""",
            )
        }
        val digest = MessageDigest.getInstance("SHA-256").digest(uuid.toByteArray(Charsets.UTF_8))
        val hash = digest.take(8).joinToString("") { "%02x".format(it) }
        File(home, ".cache/zeta-quota/$hash.json").apply {
            parentFile?.mkdirs()
            writeText(
                """
                {
                  "subscription": "max",
                  "plan": "Max",
                  "windows": [
                    {
                      "kind": "five_hour",
                      "group": "session",
                      "used": 0.42,
                      "severity": "warning",
                      "active": true,
                      "label": "5 小时"
                    }
                  ],
                  "updatedAt": "2099-01-01T00:00:00Z"
                }
                """
                    .trimIndent(),
            )
        }
    }

    @Test
    fun realZetaHubDrivesAccountsRelaysQuotaModelsDefaultsConfigAndKill9Recovery() {
        val home = File(tempDir, "remote-home").apply { mkdirs() }
        seedAccountAndQuota(home, "uuid-alpha", "alpha@example.com")

        val srv = TestSshServer(key, home).also(servers::add)
        val target = "zeta-test@127.0.0.1:${srv.target.port}"
        val host =
            RemoteHost(
                id = "r-acct0001",
                customName = "测试机",
                target = target,
                home = home.path,
                defaultCwd = home.path,
                via = RemoteHost.Via.Direct,
                hostKey = probeHostKey(target),
                connected = true,
            )

        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(hubDir),
            mapOf(
                "remoteHosts" to HubJsonEntry.string(RemoteHosts.encode(listOf(host))),
                "backend" to HubJsonEntry.string(host.id),
            ),
        )

        val hub = newOfflineHub()
        hub.settings.remoteHosts = listOf(host)
        hub.settings.backend = host.id
        hub.selectBackend(host.id)

        val client = startRealHubClient(hubDir, autoRestart = true)
        val acctBridge = HubAccountsBridge(hub) { client }.also(accountsBridges::add)
        val cfgBridge = HubConfigBridge(hub) { client }.also(configBridges::add)
        hub.attachAccountsBridge(acctBridge)
        hub.attachConfigBridge(cfgBridge)

        val service = hub.accounts(host.id, Harnesses.CLAUDE)
        val quota = hub.quota(host.id, Harnesses.CLAUDE)
        assertTrue(service.hubDriven)

        // 1. 账号列表与订阅额度经 zeta-hub 读取，Kotlin 侧不另建 HelperServe 连接
        service.refresh()
        quota.watch()
        awaitMain(30_000) {
            service.state?.current?.email == "alpha@example.com" &&
                quota.snapshot?.windows?.firstOrNull()?.percent == 42
        }
        assertFalse("中枢驱动时 Kotlin 侧不应持有直连 HelperServe", quota.hasLegacyConnection)
        assertEquals(QuotaSeverity.Warning, quota.snapshot!!.windows.first().severity)
        assertTrue(quota.subscribed)

        // 2. 保存中转（relay.edit + relay.draft + relay.save + relay.close）
        val saveDone = AtomicBoolean(false)
        val saveErr = AtomicReference<String?>()
        service.saveRelay(
            RelayDraft(
                name = "r1",
                baseUrl = "https://relay.example.com",
                key = "sk-test-relay-key",
                model = "claude-sonnet-4-6",
            ),
            create = true,
        ) { err ->
            saveErr.set(err)
            saveDone.set(true)
        }
        awaitMain(30_000) { saveDone.get() }
        assertNull("保存中转不应出错：${saveErr.get()}", saveErr.get())
        awaitMain(15_000) { service.state?.relays?.any { it.name == "r1" } == true }
        val relay = service.state!!.relays.first { it.name == "r1" }

        // 3. 换号遵守「那台有对话在进行就不让换」约束
        hub.current.core { it.copy(busy = true) }
        service.switchTo(relay)
        assertNotNull("当前设备有对话在进行时应拦截切换", service.problem)
        assertNull("被拦截后不应切到中转", service.state?.relay)
        hub.current.core { it.copy(busy = false) }
        service.dismissProblem()

        // 4. 切换到中转并核对额度切为中转态，再切回原账号
        service.switchTo(relay)
        awaitMain(30_000) { service.state?.relay?.name == "r1" && quota.relay == "r1" }
        assertFalse(quota.subscribed)
        assertNull(quota.snapshot)

        val originalAccount = service.state!!.all.first { it.email == "alpha@example.com" }
        service.switchTo(originalAccount)
        awaitMain(30_000) {
            service.state?.current?.email == "alpha@example.com" &&
                service.state?.relay == null &&
                quota.relay == null
        }

        // 5. 模型清单（claudecfg.models）与新对话默认值（config.defaults.*）读写
        hub.refreshClaudeDefaults(host.id, Harnesses.CLAUDE)
        awaitMain(30_000) {
            hub.claudeDefaults(host.id, Harnesses.CLAUDE) != null &&
                hub.modelOptions(host.id, Harnesses.CLAUDE).isNotEmpty()
        }
        val configClient = ClaudeConfigCore.of(hub, host.id, Harnesses.CLAUDE)
        val afterModel = configClient.setDefaultModel("opus")
        assertEquals("opus", afterModel.model)
        val afterMode = configClient.setDefaultPermissionMode("acceptEdits")
        assertEquals("acceptEdits", afterMode.permissionMode)
        val afterEffort = configClient.setDefaultEffort("claude-opus-4-6", "high")
        assertEquals("high", afterEffort.efforts["claude-opus-4-6"])
        hub.updateClaudeDefaults(host.id, afterEffort, Harnesses.CLAUDE)

        // 6. 本地 Claude 设置（claudecfg.setlocal）与默认工具（device.setharness）写进 hubDir/zeta.json
        cfgBridge.setLocalClaude(
            backend = host.id,
            autoCompact = false,
            compactPercent = 70,
            autoTitle = false,
        )
        cfgBridge.setLocalClaude(
            backend = Backends.LOCAL,
            autoCompact = false,
            compactPercent = 60,
            autoTitle = false,
        )
        cfgBridge.setDefaultHarness(host.id, Harnesses.AGY)
        cfgBridge.setDefaultHarness(Backends.LOCAL, Harnesses.AGY)
        cfgBridge.flush()

        val stored = HubJsonStore.readEntries(HubJsonStore.fileIn(hubDir))
        val remoteClaudeValues =
            (stored["remoteClaude"]?.value as? JsonArray)
                .orEmpty()
                .map { it.jsonPrimitive.content }
                .toSet()
        assertTrue("${host.id}/autoCompact=false" in remoteClaudeValues)
        assertTrue("${host.id}/autoCompactPercent=70" in remoteClaudeValues)
        assertTrue("${host.id}/autoTitle=false" in remoteClaudeValues)
        assertTrue("${host.id}/defaultHarness=agy" in remoteClaudeValues)
        assertTrue("${Backends.LOCAL}/autoCompact=false" in remoteClaudeValues)
        assertTrue("${Backends.LOCAL}/autoCompactPercent=60" in remoteClaudeValues)
        assertTrue("${Backends.LOCAL}/autoTitle=false" in remoteClaudeValues)
        assertTrue("${Backends.LOCAL}/defaultHarness=agy" in remoteClaudeValues)

        // 7. 一项 Claude Code 配置（工具权限 config.permissions.*）经 zeta-hub core RPC 读写
        val query = PermissionsQuery(cwd = home.path)
        val rule = PermissionRule(PermissionBehavior.Allow, "Bash(git status:*)")
        val updatedPerms = configClient.addPermissionRule(query, rule)
        assertTrue(rule in updatedPerms.rules)
        val rereadPerms = configClient.permissions(query)
        assertTrue(rule in rereadPerms.rules)

        // 8. kill -9 强杀真实 zeta-hub 子进程：自动重启后账号、额度、默认值与本地设置自动恢复
        val pidBefore = checkNotNull(client.currentPid())
        val recoveredLatch = CountDownLatch(1)
        client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                    recoveredLatch.countDown()
                }
            },
        )
        // 先篡改本地镜像，确认恢复后由新 zeta-hub 进程重新拉回真实值
        hub.settings.withoutHubSync {
            hub.settings.claude(host.id).autoCompact = true
            hub.settings.claude(host.id).autoTitle = true
        }
        quota.forget()
        assertNull(quota.snapshot)

        assertEquals(0, ProcessBuilder("kill", "-9", pidBefore.toString()).start().waitFor())
        assertTrue("kill -9 后应自动恢复", recoveredLatch.await(30, TimeUnit.SECONDS))
        val pidAfter = checkNotNull(client.currentPid())
        assertNotEquals(pidBefore, pidAfter)

        awaitMain(30_000) {
            service.state?.current?.email == "alpha@example.com" &&
                quota.snapshot?.windows?.firstOrNull()?.percent == 42 &&
                !hub.settings.claude(host.id).autoCompact &&
                !hub.settings.claude(host.id).autoTitle &&
                hub.claudeDefaults(host.id, Harnesses.CLAUDE)?.permissionMode == "acceptEdits"
        }
        // 重启后继续经 core RPC 读写 Claude 配置也应正常
        assertTrue(rule in configClient.permissions(query).rules)
    }
}
