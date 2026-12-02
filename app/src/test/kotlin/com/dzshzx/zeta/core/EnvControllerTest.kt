package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * [EnvController]：检查环境、换环境、默认工作目录、维护卡片。单元测试的 PATH 里的 `su` 总是失败（app/src/test/no-root）， 所以检查的结果是没有
 * root；要真 root 的安装、SSH、修复在设备上验。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class EnvControllerTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun checkSetupWithoutRoot() {
        val environment = Fixtures.readyHub(app).environment
        environment.checkSetup()
        assertEquals(SetupState.Checking, environment.setup)
        awaitMain { environment.setup != SetupState.Checking }
        assertEquals(SetupState.NoRoot, environment.setup)
    }

    /** 换环境：丢掉存下来的环境和查过的状态，原来的对话、会话列表都不要了，再重新检查。 */
    @Test
    fun redetectDropsTheOldEnvironment() {
        val hub = Fixtures.readyHub(app)
        val environment = hub.environment
        val before = hub.current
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
        hub.sessionList.sessions =
            listOf(SessionSummary("s1", "/f", "/workspace/claude", "旧会话", "", 0))
        Harnesses.ALL.forEach {
            environment.setAccount(it, AccountStatus(true, "old@example.invalid", null))
        }
        val oldAccounts = Harnesses.ALL.map { hub.accounts(Backends.LOCAL, it) }
        environment.redetect("/data/local/other/rootfs")
        assertEquals("/data/local/other/rootfs", environment.rootfsHint)
        assertNull(hub.settings.env)
        // 各工具查过的登录状态和旧环境的账号清单都不要了
        Harnesses.ALL.forEach { assertNull(environment.account(it)) }
        Harnesses.ALL.zip(oldAccounts).forEach { (h, old) ->
            assertNotSame(old, hub.accounts(Backends.LOCAL, h))
        }
        assertNull(environment.ssh)
        assertEquals(emptyList<SessionSummary>(), hub.sessionList.sessions)
        assertNotSame(before, hub.current)
        assertEquals("/workspace", hub.current.cwd)
        awaitMain { environment.setup != SetupState.Checking }
        assertEquals(SetupState.NoRoot, environment.setup)
    }

    /** 改默认工作目录：更新本端投影，还没开始的新对话跟着换过去；已经开始的不动。 */
    @Test
    fun defaultCwdRenewsTheBlankConversation() {
        val hub = Fixtures.readyHub(app)
        hub.environment.setDefaultCwd("/workspace/other")
        assertEquals("/workspace/other", hub.defaultCwd(Backends.LOCAL))
        assertEquals("/workspace/other", hub.current.cwd)
        hub.current.coreItems(listOf(UserItem("u1", "你好")))
        val started = hub.current
        hub.environment.setDefaultCwd("/workspace/claude")
        assertSame(started, hub.current)
    }

    /** 维护卡片：做完的可以关掉，还在做的关不掉。 */
    @Test
    fun onlyFinishedMaintenanceIsDismissed() {
        val environment = Fixtures.readyHub(app).environment
        environment.maintenance = EnvController.Maintenance("修复环境", running = true, detail = "")
        assertTrue(environment.working)
        environment.dismissMaintenance()
        assertEquals("修复环境", environment.maintenance?.title)
        environment.maintenance = EnvController.Maintenance("修复环境", running = false, detail = "好了")
        environment.dismissMaintenance()
        assertNull(environment.maintenance)
        assertTrue(environment.canSwitchEnvironment)
    }

    /**
     * 读 Claude 账号的两段同时进行：中枢的重读要等 `claude auth status` 跑起来才答，`claude auth status` 要等中枢读完才答，
     * 两段都在同时等对方，所以只有同时进行才读得出来（先后做时等不到，这里各等 10 秒后报错）；总共等的是两段里较长的那段。
     */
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
        val core: FakeCore,
        val modelsRefreshed: CountDownLatch,
    )

    private fun runLocalCliUpdate(
        harness: String,
        title: String,
        onUpdate: () -> String?,
    ): CliUpdateRun {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val modelsRefreshed = CountDownLatch(1)
        val updateMethod = "system.${harness}_update"
        core.respond = { call ->
            when (call.method) {
                updateMethod -> onUpdate()
                "claudecfg.models" -> {
                    if (call.str("backend") == Backends.LOCAL && call.str("harness") == harness) {
                        modelsRefreshed.countDown()
                    }
                    """{"source":"harness","models":[]}"""
                }
                else -> core.defaultReply(call)
            }
        }
        hub.environment.updateCli(harness, title)
        awaitMain { hub.environment.maintenance?.running == false }
        return CliUpdateRun(hub.environment.maintenance!!, core, modelsRefreshed)
    }

    /** 本机更新 Antigravity CLI：走核心 system.agy_update，成功后刷新模型清单并把新旧版本写进维护卡片。 */
    @Test
    fun updateAgyUsesCoreAndRefreshesModels() {
        val run =
            runLocalCliUpdate(Harnesses.AGY, Strings.coreMaintainUpdateAgy()) {
                """{"ok":true,"before":"1.5.21","version":"1.5.22","output":"updated"}"""
            }
        assertTrue(run.card.ok)
        assertEquals(Strings.settingsClaudeUpdateUpdated("1.5.21", "1.5.22"), run.card.detail)
        assertTrue(run.modelsRefreshed.await(5, TimeUnit.SECONDS))
        assertTrue(run.core.calls.any { it.method == "system.agy_update" })
    }

    /** 本机更新 Claude Code：走核心 system.claude_update，版本未变时提示已是最新版并刷新模型清单。 */
    @Test
    fun updateClaudeUsesCoreAndHandlesUpToDate() {
        val run =
            runLocalCliUpdate(Harnesses.CLAUDE, Strings.coreMaintainUpdateClaude()) {
                """{"ok":true,"before":"2.1.0","version":"2.1.0","output":"up to date"}"""
            }
        assertTrue(run.card.ok)
        assertEquals(Strings.updateUpToDate(), run.card.detail)
        assertTrue(run.modelsRefreshed.await(5, TimeUnit.SECONDS))
        assertTrue(run.core.calls.any { it.method == "system.claude_update" })
    }

    /** 核心更新失败或核心离线：维护卡片标记失败并显示原因，不刷新模型清单。 */
    @Test
    fun updateCliReportsFailureWithoutRefreshingModels() {
        val failed =
            runLocalCliUpdate(Harnesses.AGY, Strings.coreMaintainUpdateAgy()) {
                """{"ok":false,"before":"1.5.21","version":"1.5.21","output":"line1\nnetwork timeout\n"}"""
            }
        assertFalse(failed.card.ok)
        assertEquals("network timeout", failed.card.detail)
        assertFalse(failed.core.calls.any { it.method == "claudecfg.models" })

        val offline =
            runLocalCliUpdate(Harnesses.CLAUDE, Strings.coreMaintainUpdateClaude()) {
                throw ServeError("本机离线")
            }
        assertFalse(offline.card.ok)
        assertEquals("本机离线", offline.card.detail)
        assertFalse(offline.core.calls.any { it.method == "claudecfg.models" })
    }
}
