package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AccountsState
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.harness.AgyGCP
import com.dzshzx.zeta.core.harness.AgySandboxProxyDraft
import com.dzshzx.zeta.core.harness.AgySettingsSaveDraft
import com.dzshzx.zeta.core.harness.HarnessConfigCore
import com.dzshzx.zeta.core.harness.PermissionBehavior
import com.dzshzx.zeta.core.harness.PermissionRule
import com.dzshzx.zeta.core.harness.PermissionsQuery
import com.dzshzx.zeta.core.harness.readAgySettings
import com.dzshzx.zeta.core.harness.saveAgySettings
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubAccountsBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-accounts-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey
    private val clients = mutableListOf<ZetaHubClient>()
    private val runtimes = mutableListOf<ZetaRuntime>()
    private val servers = mutableListOf<TestSshServer>()

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "accounts-bridge-test")
        key = SshKey.generate("zeta-accounts-bridge-test")
    }

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        servers.forEach { runCatching { it.close() } }
        servers.clear()
    }

    private fun startRealHubClient(dir: File): ZetaHubClient =
        realHubClient(
                key,
                assetsDir,
                dir,
                "Pixel-Accounts",
                realHelperAssets(),
            )
            .also(clients::add)

    private fun seedAccountAndQuota(home: File, email: String) {
        installFakeAgy(home)
        File(home, ".gemini/antigravity-cli/antigravity-oauth-token").apply {
            parentFile?.mkdirs()
            writeText("""{"id_token_email":"$email"}""")
        }
        File(home, ".cache/zeta-quota/agy.json").apply {
            parentFile?.mkdirs()
            writeText(
                """
                {
                  "subscription": "antigravity",
                  "plan": "Antigravity",
                  "windows": [
                    {
                      "kind": "session",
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
    fun realZetaHubDrivesAccountsRelaysQuotaModelsDefaultsAndConfig() {
        val home = File(tempDir, "remote-home").apply { mkdirs() }
        seedAccountAndQuota(home, "alpha@example.com")

        val srv = TestSshServer(key, home).also(servers::add)
        val target = "zeta-test@127.0.0.1:${srv.target.port}"
        val host =
            RemoteHost(
                id = "r-acct0001",
                customName = "测试机",
                target = target,
                home = home.path,
                defaultCwd = home.path,
                hostKey = srv.hostKey,
                connected = true,
            )

        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(hubDir),
            mapOf(
                "remoteHosts" to HubJsonEntry.string(HubJsonStore.encodeRemoteHosts(listOf(host))),
                "backend" to HubJsonEntry.string(host.id),
            ),
        )

        val client = startRealHubClient(hubDir)
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = client,
                )
                .also(runtimes::add)
        val bridge = runtime.bridge
        val deviceSettings = runtime.deviceSettings
        val conversations = runtime.conversations
        conversations.foreground = true
        bridge.start()
        awaitMain(20_000L) {
            deviceSettings.devicesSynced && deviceSettings.remoteHost(host.id) != null
        }

        val service = runtime.accounts.accounts(host.id, Harnesses.AGY)
        val quota = runtime.accounts.quota(host.id, Harnesses.AGY)
        assertNotNull(service.bridge)

        val listed = AtomicReference<AccountsState?>()
        val answered = AtomicBoolean(false)
        service.refresh { state ->
            listed.set(state)
            answered.set(true)
        }
        quota.watch()
        awaitMain(30_000) { answered.get() }
        assertEquals("alpha@example.com", listed.get()?.current?.email)
        awaitMain(30_000) {
            service.state?.current?.email == "alpha@example.com" &&
                !quota.view?.windows.isNullOrEmpty()
        }
        val view = checkNotNull(quota.view)
        val window = view.windows.single()
        assertEquals("已用 42%", window.percent)
        assertEquals(QuotaSeverity.Warning, window.severity)
        assertEquals(window.copy(percent = "42%"), view.headline)
        assertTrue(quota.subscribed)

        val saveDone = AtomicBoolean(false)
        val saveErr = AtomicReference<String?>()
        service.saveRelay(
            RelayDraft(
                name = "r1",
                baseUrl = "https://relay.example.com",
                key = "AIza-test-relay-key",
                model = "gemini-3-pro",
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

        conversations.current.core { it.copy(busy = true) }
        service.switchTo(relay)
        assertNotNull("当前设备有对话在进行时应拦截切换", service.problem)
        assertNull("被拦截后不应切到中转", service.state?.relay)
        conversations.current.core { it.copy(busy = false) }
        service.dismissProblem()

        service.switchTo(relay)
        awaitMain(30_000) { service.state?.relay?.name == "r1" && quota.relay == "r1" }
        assertFalse(quota.subscribed)
        assertNull(quota.view)

        val originalAccount = service.state!!.all.first { it.email == "alpha@example.com" }
        service.switchTo(originalAccount)
        awaitMain(30_000) {
            service.state?.current?.email == "alpha@example.com" &&
                service.state?.relay == null &&
                quota.relay == null
        }

        deviceSettings.refreshHarnessDefaults(host.id, Harnesses.AGY)
        awaitMain(30_000) {
            deviceSettings.harnessDefaults(host.id, Harnesses.AGY) != null &&
                deviceSettings.effortConfig(host.id, Harnesses.AGY) != null &&
                !deviceSettings.modelChoices(host.id, Harnesses.AGY).isUnknown &&
                deviceSettings.modelChoices(host.id, Harnesses.AGY).models.isNotEmpty()
        }
        val configClient = HarnessConfigCore.of(bridge, host.id, Harnesses.AGY)
        fun setDefaults(change: HubDefaultsChange) =
            bridge.config.setDefaults(host.id, Harnesses.AGY, change)
        val firstModel = deviceSettings.modelChoices(host.id, Harnesses.AGY).models.first().value
        val afterModel = setDefaults(HubDefaultsChange.Model(firstModel))
        assertEquals(firstModel, afterModel.defaults.model)
        val afterMode = setDefaults(HubDefaultsChange.PermissionMode("acceptEdits"))
        assertEquals("acceptEdits", afterMode.defaults.permissionMode)
        val afterEffort = setDefaults(HubDefaultsChange.Effort(null, "high"))
        assertEquals("high", afterEffort.defaults.effort)
        deviceSettings.acceptDefaults(host.id, Harnesses.AGY, afterEffort)
        assertEquals("high", deviceSettings.effortConfig(host.id, Harnesses.AGY)?.inlineValue)

        bridge.config.setLocalHarness(
            backend = host.id,
            autoTitle = false,
        )
        bridge.config.setDefaultHarness(host.id, Harnesses.CODEX)
        bridge.flush()

        awaitMain(15_000) {
            deviceSettings.defaultHarness(host.id) == Harnesses.CODEX &&
                !deviceSettings.harnessLocal(host.id).autoTitle
        }
        val coreSettingsText = File(home, ".config/zeta-dev/settings.json").readText()
        assertTrue(coreSettingsText, "\"default_harness\": \"codex\"" in coreSettingsText)
        assertTrue(coreSettingsText, "\"auto_title\": false" in coreSettingsText)

        val query = PermissionsQuery(cwd = home.path)
        val rule = PermissionRule(PermissionBehavior.Allow, "command(git status)")
        val updatedPerms = configClient.addPermissionRule(query, rule)
        assertTrue(rule in updatedPerms.rules)
        val rereadPerms = configClient.permissions(query)
        assertTrue(rule in rereadPerms.rules)

        val agyInitial = bridge.readAgySettings(host.id)
        assertFalse(agyInitial.enableTerminalSandbox)
        val agyUpdated =
            bridge.saveAgySettings(
                host.id,
                agyInitial,
                AgySettingsSaveDraft(
                    enableTerminalSandbox = true,
                    sandboxProxy =
                        AgySandboxProxyDraft(
                            http = "http://127.0.0.1:7890",
                            password = "secret",
                        ),
                    trustedWorkspaces = listOf("/w/a"),
                    gcp = AgyGCP(project = "p1", location = "us-central1"),
                ),
            )
        assertTrue(agyUpdated.enableTerminalSandbox)
        assertTrue(agyUpdated.sandboxProxy.hasPassword)
        assertEquals(listOf("/w/a"), agyUpdated.trustedWorkspaces)
        assertEquals("p1", agyUpdated.gcp.project)
        assertEquals(agyUpdated, bridge.readAgySettings(host.id))
    }
}
