package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class EnvControllerTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val runtimes = mutableListOf<ZetaRuntime>()

    @After
    fun tearDown() {
        runtimes.forEach { it.host.shutdown() }
        runtimes.clear()
    }

    private fun newRuntime(
        transport: InMemoryHubTransport = InMemoryHubTransport(),
    ): ZetaRuntime {
        Settings.of(app).env = Fixtures.env
        return testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also {
                it.platform.environment.setup = SetupState.Ready
                runtimes += it
            }
    }

    @Test
    fun checkSetupWithoutRoot() {
        val environment = newRuntime().platform.environment
        environment.checkSetup()
        assertEquals(SetupState.Checking, environment.setup)
        awaitMain { environment.setup != SetupState.Checking }
        assertEquals(SetupState.NoRoot, environment.setup)
    }

    @Test
    fun concurrentStartupRequestsShareTheEnvironmentCheck() {
        val platform = newRuntime().platform
        val environment = platform.environment
        val calls = AtomicInteger()
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        environment.setup = SetupState.Checking
        environment.detect = {
            calls.incrementAndGet()
            started.countDown()
            release.await(10, TimeUnit.SECONDS)
            EnvController.SetupResult(SetupState.NoEnvironment, EnvStatus(base = true))
        }
        var checked = false
        environment.whenChecked { checked = true }
        try {
            assertTrue(started.await(10, TimeUnit.SECONDS))
            platform.ensureEnvironmentChecked()
            platform.ensureEnvironmentChecked()
        } finally {
            release.countDown()
        }
        awaitMain { checked }
        assertEquals(1, calls.get())
        assertEquals(SetupState.NoEnvironment, environment.setup)
        assertEquals(true, environment.ownStatus?.base)
    }

    @Test
    fun supersededCheckCannotSaveAnOldEnvironmentOrReleaseWaiters() {
        for (oldFirst in listOf(true, false)) {
            val rt = newRuntime()
            val environment = rt.platform.environment
            val oldStarted = CountDownLatch(1)
            val oldThread = AtomicReference<Thread>()
            val releaseOld = CountDownLatch(1)
            val releaseNew = CountDownLatch(1)
            val newPath = "/data/local/other/rootfs"
            val callbacks = mutableListOf<SetupState>()
            environment.detect = { check ->
                if (check.rootfs != newPath) {
                    oldThread.set(Thread.currentThread())
                    oldStarted.countDown()
                    releaseOld.await(10, TimeUnit.SECONDS)
                    EnvController.SetupResult(
                        SetupState.Ready,
                        EnvStatus(base = true),
                        Fixtures.env.copy(rootfs = check.rootfs),
                    )
                } else {
                    releaseNew.await(10, TimeUnit.SECONDS)
                    EnvController.SetupResult(SetupState.NoRoot, EnvStatus())
                }
            }
            try {
                environment.redetect("/data/local/old/rootfs")
                assertTrue(oldStarted.await(10, TimeUnit.SECONDS))
                environment.whenChecked { callbacks += environment.setup }
                environment.redetect(newPath)
                if (!oldFirst) {
                    releaseNew.countDown()
                    awaitMain { callbacks.isNotEmpty() }
                }
                releaseOld.countDown()
                oldThread.get().join(10_000)
                assertFalse(oldThread.get().isAlive)
                shadowOf(Looper.getMainLooper()).idle()
                if (oldFirst) {
                    assertEquals(SetupState.Checking, environment.setup)
                    assertTrue(callbacks.isEmpty())
                    releaseNew.countDown()
                    awaitMain { callbacks.isNotEmpty() }
                }
                assertEquals(listOf(SetupState.NoRoot), callbacks)
                assertEquals(SetupState.NoRoot, environment.setup)
                assertEquals(false, environment.ownStatus?.base)
                assertNull(rt.settings.env)
            } finally {
                releaseOld.countDown()
                releaseNew.countDown()
            }
        }
    }

    @Test
    fun redetectDropsTheOldEnvironment() {
        val rt = newRuntime()
        val environment = rt.platform.environment
        val before = rt.conversations.current
        environment.ssh =
            SshStatus(
                installed = true,
                running = true,
                autostart = false,
                port = "22",
                listen = "0.0.0.0",
                keys = 0,
                passwordLogin = false,
            )
        rt.sessionList.sessions =
            listOf(SessionSummary("s1", "/f", "/workspace/claude", "旧会话", "", 0))
        Harnesses.ALL.forEach {
            environment.setAccount(it, AccountStatus(true, "old@example.invalid", null))
        }
        val oldAccounts = Harnesses.ALL.map { rt.accounts.accounts(Backends.LOCAL, it) }
        environment.redetect("/data/local/other/rootfs")
        assertEquals("/data/local/other/rootfs", environment.rootfsHint)
        assertNull(rt.settings.env)
        Harnesses.ALL.forEach { assertNull(environment.account(it)) }
        Harnesses.ALL.zip(oldAccounts).forEach { (h, old) ->
            assertNotSame(old, rt.accounts.accounts(Backends.LOCAL, h))
        }
        assertNull(environment.ssh)
        assertEquals(emptyList<SessionSummary>(), rt.sessionList.sessions)
        assertNotSame(before, rt.conversations.current)
        assertEquals("/workspace", rt.conversations.current.cwd)
        awaitMain { environment.setup != SetupState.Checking }
        assertEquals(SetupState.NoRoot, environment.setup)
    }

    @Test
    fun defaultCwdRenewsTheBlankConversation() {
        val rt = newRuntime()
        rt.platform.environment.setDefaultCwd("/workspace/other")
        assertEquals("/workspace/other", rt.deviceSettings.defaultCwd(Backends.LOCAL))
        assertEquals("/workspace/other", rt.conversations.current.cwd)
        rt.conversations.current.coreItems(listOf(UserItem("u1", "你好")))
        val started = rt.conversations.current
        rt.platform.environment.setDefaultCwd("/workspace/claude")
        assertSame(started, rt.conversations.current)
    }

    @Test
    fun onlyFinishedMaintenanceIsDismissed() {
        val environment = newRuntime().platform.environment
        environment.maintenance = EnvController.Maintenance("修复环境", running = true, detail = "")
        assertTrue(environment.working)
        environment.dismissMaintenance()
        assertEquals("修复环境", environment.maintenance?.title)
        environment.maintenance = EnvController.Maintenance("修复环境", running = false, detail = "好了")
        environment.dismissMaintenance()
        assertNull(environment.maintenance)
        assertTrue(environment.canSwitchEnvironment)
    }

    @Test
    fun claudeAccountReadsHubAndAuthStatusAtTheSameTime() {
        val authRunning = CountDownLatch(1)
        val hubDone = CountDownLatch(1)
        val account = ClaudeAccount("alpha", "alpha@example.com", "", "", "max", "Max 20x")
        val status =
            EnvController.claudeAccountOf(
                request = {
                    val read = AtomicReference<AccountsState?>()
                    thread {
                        if (authRunning.await(10, TimeUnit.SECONDS)) {
                            read.set(AccountsState(current = account, all = listOf(account)))
                        }
                        hubDone.countDown()
                    }
                    val answer: () -> AccountsState? = {
                        hubDone.await(10, TimeUnit.SECONDS)
                        read.get()
                    }
                    answer
                },
                authStatus = {
                    authRunning.countDown()
                    check(hubDone.await(10, TimeUnit.SECONDS)) {
                        "中枢的重读没有和 claude auth status 同时进行"
                    }
                    """{"loggedIn":true,"email":"alpha@example.com","subscriptionType":"max"}"""
                },
            )
        assertEquals(AccountStatus(true, "alpha@example.com", "Max 20x"), status)
    }

    private data class CliUpdateRun(
        val card: EnvController.Maintenance,
        val transport: InMemoryHubTransport,
        val modelsRefreshed: CountDownLatch,
    )

    private fun runLocalCliUpdate(
        harness: String,
        title: String,
        onUpdate: () -> String?,
    ): CliUpdateRun {
        val modelsRefreshed = CountDownLatch(1)
        val updateMethod = "system.${harness}_update"
        val transport =
            InMemoryHubTransport()
                .onCore(updateMethod) { onUpdate()?.let(Json::parseToJsonElement) }
                .onCall("claudecfg.models") { params ->
                    if (
                        params.str("backend") == Backends.LOCAL && params.str("harness") == harness
                    ) {
                        modelsRefreshed.countDown()
                    }
                    Json.parseToJsonElement("""{"source":"harness","models":[]}""")
                }
        val rt = newRuntime(transport)
        rt.platform.environment.updateCli(harness, title)
        awaitMain { rt.platform.environment.maintenance?.running == false }
        return CliUpdateRun(rt.platform.environment.maintenance!!, transport, modelsRefreshed)
    }

    @Test
    fun updateAgyUsesCoreAndRefreshesModels() {
        val run =
            runLocalCliUpdate(Harnesses.AGY, Strings.coreMaintainUpdateAgy()) {
                """{"ok":true,"before":"1.5.21","version":"1.5.22","output":"updated","note":"已从 1.5.21 更新到 1.5.22"}"""
            }
        assertTrue(run.card.ok)
        assertEquals("已从 1.5.21 更新到 1.5.22", run.card.detail)
        assertTrue(run.modelsRefreshed.await(5, TimeUnit.SECONDS))
        assertTrue(run.transport.coreCalls("system.agy_update").isNotEmpty())
    }

    @Test
    fun updateClaudeUsesCoreAndHandlesUpToDate() {
        val run =
            runLocalCliUpdate(Harnesses.CLAUDE, Strings.coreMaintainUpdateClaude()) {
                """{"ok":true,"before":"2.1.0","version":"2.1.0","output":"up to date","note":"已是最新"}"""
            }
        assertTrue(run.card.ok)
        assertEquals("已是最新", run.card.detail)
        assertTrue(run.modelsRefreshed.await(5, TimeUnit.SECONDS))
        assertTrue(run.transport.coreCalls("system.claude_update").isNotEmpty())
    }

    @Test
    fun updateCliReportsFailureWithoutRefreshingModels() {
        val failed =
            runLocalCliUpdate(Harnesses.AGY, Strings.coreMaintainUpdateAgy()) {
                """{"ok":false,"before":"1.5.21","version":"1.5.21","output":"line1\nnetwork timeout\n"}"""
            }
        assertFalse(failed.card.ok)
        assertEquals("network timeout", failed.card.detail)
        assertTrue(failed.transport.calls("claudecfg.models").isEmpty())

        val offline =
            runLocalCliUpdate(Harnesses.CLAUDE, Strings.coreMaintainUpdateClaude()) {
                throw HubException("本机离线")
            }
        assertFalse(offline.card.ok)
        assertEquals("本机离线", offline.card.detail)
        assertTrue(offline.transport.calls("claudecfg.models").isEmpty())
    }
}
