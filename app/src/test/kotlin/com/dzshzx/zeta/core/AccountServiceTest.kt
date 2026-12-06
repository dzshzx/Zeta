package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.AccountsHubBridge
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 账号页背后的 [AccountService] 与 [LoginFlow] 在中枢桥接（[AccountsHubBridge]）驱动下的状态流转：
 * 刷新、登录授权码本地校验与提交、取消登录、切换/移除账号、阻断原因提示、中转保存与删除。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class AccountServiceTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var hub: ConversationHub
    private lateinit var service: AccountService
    private lateinit var bridge: FakeAccountsBridge

    @Before
    fun setUp() {
        hub = Fixtures.readyHub(app)
        bridge = FakeAccountsBridge()
        hub.attachAccountsBridge(bridge)
        service = hub.accounts(Backends.LOCAL)
    }

    private val login: LoginFlow
        get() = service.login

    @Test
    fun addSwitchAndRemoveAccountsThroughHubBridge() {
        val accA = ClaudeAccount("claude", "a@example.com", "", "", "max")
        val accB = ClaudeAccount("claude-b", "b@example.com", "", "", "max")
        bridge.currentState = AccountsState(current = accA, all = listOf(accA))

        service.refresh()
        service.applyHubPatch(patch(state = bridge.currentState))
        assertEquals("a@example.com", service.state?.current?.email)
        assertEquals("claude", service.state?.current?.id)

        login.start()
        assertTrue(bridge.startedLogin)
        service.applyHubPatch(
            patch(
                state = AccountsState(current = null, all = listOf(accA)),
                loginUrl = "https://claude.ai/oauth/authorize?code=true&state=fake",
            ),
        )
        val waiting = login.state as LoginState.WaitingCode
        assertEquals("https://claude.ai/oauth/authorize?code=true&state=fake", waiting.url)

        // 少了 # 和后半段：本地先退回，不发给中枢
        login.submit("only-half")
        assertNull(bridge.submittedCode)
        assertEquals(waiting.url, (login.state as LoginState.WaitingCode).url)
        assertTrue((login.state as LoginState.WaitingCode).notice!!.contains("授权码不完整"))

        // 提交合法授权码并由中枢推回完成态
        login.submit("good#code")
        assertEquals("good#code", bridge.submittedCode)
        service.applyHubPatch(
            patch(
                state = AccountsState(current = accB, all = listOf(accB, accA)),
                loginUrl = null,
            ),
        )
        assertEquals("b@example.com", service.state?.current?.email)
        assertEquals(listOf("claude-b", "claude"), service.state!!.all.map { it.id })

        // 切换回 claude
        service.switchTo(accA)
        assertEquals("claude", bridge.switchedAccount)
        service.applyHubPatch(
            patch(state = AccountsState(current = accA, all = listOf(accA, accB))),
        )
        assertEquals("a@example.com", service.state?.current?.email)
        assertNull(service.problem)

        // 移除 claude-b
        service.remove(accB)
        assertEquals("claude-b", bridge.removedAccount)
        service.applyHubPatch(
            patch(state = AccountsState(current = accA, all = listOf(accA))),
        )
        assertTrue(service.state!!.all.none { it.id == "claude-b" })
    }

    @Test
    fun blockerAndCancelFlowPropagateFromBridge() {
        val blocker = "其他位置还运行着 1 个 Claude Code（如终端中的 claude），其中 1 个正在进行，请先退出。"
        bridge.currentState = AccountsState(current = null, all = emptyList(), blocker = blocker)

        var opened = false
        service.prepareLogin { opened = true }
        assertTrue("被挡着时不该打开登录页", !opened)
        assertEquals(blocker, service.problem)

        service.dismissProblem()
        assertNull(service.problem)
        assertTrue(bridge.dismissedProblem)

        login.start()
        service.applyHubPatch(
            patch(loginUrl = "https://claude.ai/oauth/authorize?code=true&state=fake"),
        )
        login.cancel()
        assertEquals(LoginState.Idle, login.state)
        assertTrue(bridge.cancelledLogin)
    }

    @Test
    fun relayActionsDelegateToBridge() {
        val draft = RelayDraft(name = "gw", baseUrl = "https://relay.example.com", key = "sk-test")
        var saveErr: String? = "unset"
        service.saveRelay(draft, true) { saveErr = it }
        assertNull(saveErr)
        assertEquals("gw", bridge.savedRelay?.name)

        val relay =
            ClaudeRelay(
                name = "gw",
                baseUrl = "https://relay.example.com",
                model = "",
                hasKey = true,
                keyEditable = true,
                current = false,
            )
        service.switchTo(relay)
        assertEquals("gw", bridge.switchedRelay)

        var removeErr: String? = "unset"
        service.removeRelay(relay) { removeErr = it }
        assertNull(removeErr)
        assertEquals("gw", bridge.removedRelay)
    }

    @Test
    fun logoutDelegatesToBridgeAndHandlesFailure() {
        service.logout()
        assertEquals(1, bridge.logoutCalls)
        assertNull(service.working)
        assertNull(service.problem)

        bridge.logoutError = "busy process"
        service.logout()
        assertEquals(2, bridge.logoutCalls)
        assertNull(service.working)
        assertEquals("busy process", service.problem)
    }

    private fun patch(
        state: AccountsState? = service.state,
        working: String? = null,
        problem: String? = null,
        loginUrl: String? = null,
        loginNotice: String? = null,
    ) =
        HubAccountsPatch(
            loaded = state != null,
            state = state,
            working = working,
            problem = problem,
            loginUrl = loginUrl,
            loginNotice = loginNotice,
            relay = state?.relay?.name,
            quota = null,
        )
}

/** 记下各操作的假账号桥接（[AccountServiceTest]、[RelayQuotaTest] 共用）。 */
internal class FakeAccountsBridge : AccountsHubBridge {
    var currentState: AccountsState? = null
    var startedLogin = false
    var submittedCode: String? = null
    var cancelledLogin = false
    var dismissedProblem = false
    var switchedAccount: String? = null
    var switchedRelay: String? = null
    var removedAccount: String? = null
    var savedRelay: RelayDraft? = null
    var removedRelay: String? = null

    override fun openSettings() = Unit

    override fun refreshAccounts(
        backend: String,
        harness: String,
        then: (AccountsState?) -> Unit,
    ) {
        currentState?.let { st ->
            then(st)
        } ?: then(null)
    }

    override fun dismissProblem(backend: String, harness: String) {
        dismissedProblem = true
    }

    override fun switchAccount(backend: String, harness: String, name: String) {
        switchedAccount = name
    }

    override fun switchRelay(backend: String, harness: String, name: String) {
        switchedRelay = name
    }

    override fun removeAccount(backend: String, harness: String, name: String) {
        removedAccount = name
    }

    override fun saveAccount(backend: String, harness: String) = Unit

    override fun startLogin(backend: String, harness: String) {
        startedLogin = true
    }

    override fun submitLoginCode(backend: String, harness: String, code: String) {
        submittedCode = code
    }

    override fun cancelLogin(backend: String, harness: String) {
        cancelledLogin = true
    }

    override fun saveRelay(
        backend: String,
        harness: String,
        draft: RelayDraft,
        create: Boolean,
        onDone: (String?) -> Unit,
    ) {
        savedRelay = draft
        onDone(null)
    }

    override fun removeRelay(
        backend: String,
        harness: String,
        name: String,
        onDone: (String?) -> Unit,
    ) {
        removedRelay = name
        onDone(null)
    }

    override fun relayModels(
        backend: String,
        harness: String,
        draft: RelayDraft,
        existingRelay: Boolean,
        onDone: (Result<List<RelayModel>>) -> Unit,
    ) = onDone(Result.success(emptyList()))

    override fun watchQuota(backend: String, harness: String) = Unit

    var refreshQuotaCalls = 0

    override fun refreshQuota(backend: String, harness: String, force: Boolean) {
        refreshQuotaCalls++
    }

    var rereadQuotaCalls = 0

    override fun rereadQuota() {
        rereadQuotaCalls++
    }

    override fun pauseQuota(backend: String, harness: String) = Unit

    override fun resumeQuota(backend: String, harness: String) = Unit

    override fun closeQuota(backend: String, harness: String) = Unit

    var logoutCalls = 0
    var logoutError: String? = null

    override fun logout(backend: String, harness: String) {
        logoutCalls++
        logoutError?.let { error(it) }
    }

    var foregroundHistory = mutableListOf<Boolean>()

    override fun setForeground(foreground: Boolean) {
        foregroundHistory += foreground
    }

    override fun close() = Unit
}
