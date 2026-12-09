package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.hub.HubAccountsOps
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings

/** 一台主机（[backend]）的账号页背后的状态：由 Go 共用中枢 `zeta-hub` 经 [HubBridge.accounts] 驱动并投射到界面。 */
class AccountService(
    private val bridgeProvider: () -> HubBridge?,
    private val deviceSettings: DeviceSettingsStore,
    internal val backend: String,
    val harness: String = Harnesses.DEFAULT,
    private val quotaProvider: () -> QuotaService = {
        QuotaService(bridgeProvider, backend, harness)
    },
    private val canChangeLogin: (backend: String, harness: String?) -> Boolean = { _, _ -> true },
    private val closeIdleConversations: (backend: String, harness: String?) -> Boolean = { _, _ ->
        true
    },
    private val onAccountSourceChanged: (AccountService) -> Unit = {},
    private val syncLocalAccountView: (AccountsState) -> Unit = {},
) {
    internal val bridge: HubAccountsOps?
        get() = bridgeProvider()?.accounts

    /** 这台设备的模型来源、清单和新对话默认。 */
    var config: ClaudeConfigCore =
        ClaudeConfigCore(Harnesses.normalize(harness)) { method, params, timeoutMs ->
            val active =
                bridgeProvider() ?: throw ServeError(deviceSettings.unavailableReason(backend))
            active.callCore(backend, method, params, timeoutMs)
        }

    var state by mutableStateOf<AccountsState?>(null)
        private set

    /** 正在做的一件事（“正在切换到 …”），没有时为 null。 */
    var working by mutableStateOf<String?>(null)
        private set

    /** 上一件事为什么没做成；用户看过后清掉。 */
    var problem by mutableStateOf<String?>(null)
        private set

    /** 在这台上添加账号（登录一个新号）。 */
    val login = LoginFlow(this)

    fun refresh() = refresh {}

    /** 读一遍账号；读完（读不成时是 null）在主线程上做 [then]。 */
    internal fun refresh(then: (AccountsState?) -> Unit) {
        val active = bridge
        if (active != null) {
            active.refreshAccounts(backend, harness, then)
        } else {
            then(null)
        }
    }

    fun dismissProblem() {
        problem = null
        bridge?.dismissProblem(backend, harness)
    }

    /** 将 `zeta-hub` 推来的账号与登录状态补丁投射到主线程状态。 */
    internal fun applyHubPatch(patch: HubAccountsPatch) {
        if (patch.loaded && patch.state != null) {
            val prevAccount = state?.current?.id
            val prevRelay = state?.relay?.name
            val hadState = state != null
            state = patch.state
            if (
                hadState &&
                    (prevAccount != patch.state.current?.id || prevRelay != patch.state.relay?.name)
            ) {
                onAccountSourceChanged(this)
                syncLocalAccountView(patch.state)
            }
        }
        working = patch.working
        problem = patch.problem
        login.applyHubPatch(patch)
    }

    /** 现在能不能动登录状态（切换或添加账号）；不能时给出原因。在主线程上调用。 */
    private fun localBlocker(): String? =
        when {
            working != null -> Strings.coreAccountsBusy()
            !canChangeLogin(backend, harness) -> Strings.coreAccountsOwnBusy()
            login.inProgress -> Strings.coreAccountsLoggingIn()
            else -> null
        }

    /** 换成存着的 [target]；先关掉本包闲着的对话进程，再请中枢切换。在主线程上调用。 */
    fun switchTo(target: ClaudeAccount) {
        val active = bridge ?: return
        switchViaHub(target.title) { active.switchAccount(backend, harness, target.id) }
    }

    /** 换成中转 [target]；先关掉本包闲着的对话进程，再请中枢切换。在主线程上调用。 */
    fun switchTo(target: ClaudeRelay) {
        val active = bridge ?: return
        switchViaHub(target.name) { active.switchRelay(backend, harness, target.name) }
    }

    private fun switchViaHub(title: String, send: () -> Unit) {
        localBlocker()?.let {
            problem = it
            return
        }
        if (!closeIdleConversations(backend, harness)) {
            problem = Strings.coreAccountsOwnBusy()
            return
        }
        problem = null
        working = Strings.coreAccountsSwitching(title)
        send()
    }

    /** 登录状态换了（切换或新登录了一个账号）：账号、额度跟着刷新。在主线程上调用。 */
    fun switched() {
        onAccountSourceChanged(this)
        quotaProvider().forget()
        refresh { listed ->
            val quota = quotaProvider()
            if (listed != null) quota.noteRelay(listed.relay?.name)
            quota.refresh(force = true)
            if (listed != null) syncLocalAccountView(listed)
        }
    }

    /** 添加（[create]）或修改中转：保存成了重读账号，在主线程上调 [onDone]（没成时带原因）。在主线程上调用。 */
    fun saveRelay(draft: RelayDraft, create: Boolean, onDone: (String?) -> Unit) {
        val activeBridge = bridge ?: return onDone(deviceSettings.unavailableReason(backend))
        val active = state?.relay?.name == draft.name
        activeBridge.saveRelay(backend, harness, draft, create) { err ->
            if (err == null && !create && (active || state?.relay?.name == draft.name)) {
                onAccountSourceChanged(this)
            }
            onDone(err)
        }
    }

    /** 删掉一个不在用的中转；做完在主线程上调 [onDone]（没成时带原因）。在主线程上调用。 */
    fun removeRelay(target: ClaudeRelay, onDone: (String?) -> Unit) {
        val active = bridge ?: return onDone(deviceSettings.unavailableReason(backend))
        active.removeRelay(backend, harness, target.name, onDone)
    }

    /** 用草稿里的地址和密钥拉模型列表，在主线程上把结果交给 [onDone]。在主线程上调用。 */
    fun relayModels(draft: RelayDraft, onDone: (Result<List<RelayModel>>) -> Unit) {
        val active =
            bridge
                ?: return onDone(
                    Result.failure(
                        ServeError(deviceSettings.unavailableReason(backend)),
                    ),
                )
        val existing = state?.relays?.any { it.name == draft.name.trim() } == true
        active.relayModels(backend, harness, draft, existing, onDone)
    }

    /** 删掉一个不在用的号的存档与记录。 */
    fun remove(target: ClaudeAccount) {
        bridge?.removeAccount(backend, harness, target.id)
    }

    /** 退出当前在用的登录（中枢 `accounts.logout`）；先关掉本包闲着的对话进程，退完刷新账号与额度。在主线程上调用。 */
    fun logout() {
        val active = bridge ?: return
        localBlocker()?.let {
            problem = it
            return
        }
        if (!closeIdleConversations(backend, harness)) {
            problem = Strings.coreAccountsOwnBusy()
            return
        }
        problem = null
        working = Strings.coreMaintainLogout()
        active.logoutAsync(backend, harness) { err ->
            working = null
            if (err != null) {
                problem = err
            } else {
                switched()
            }
        }
    }

    /** 添加账号前的检查：能开始时关掉本包闲着的对话进程，再在主线程上调 [onReady]。 */
    fun prepareLogin(onReady: () -> Unit) {
        val active = bridge ?: return
        localBlocker()?.let {
            problem = it
            return
        }
        problem = null
        working = Strings.coreAccountsChecking()
        active.refreshAccounts(backend, harness) { listed ->
            working = null
            val blocker = listed?.blocker
            when {
                blocker != null -> problem = blocker
                !closeIdleConversations(backend, harness) -> problem = Strings.coreAccountsOwnBusy()
                else -> onReady()
            }
        }
    }

    /** 开始登录前（在主线程上）：本包有对话在进行时不能登录，返回原因；能时关掉闲着的对话进程。 */
    internal fun closeForLogin(): String? =
        if (closeIdleConversations(backend, harness)) null else Strings.coreAccountsOwnBusy()
}

sealed interface LoginState {
    data object Idle : LoginState

    data object Starting : LoginState

    /** [notice] 是上一次提交被退回的原因（比如授权码没复制全）。 */
    data class WaitingCode(val url: String, val notice: String? = null) : LoginState

    data object Verifying : LoginState

    data object Done : LoginState

    data class Failed(val message: String) : LoginState
}

/** 在一台主机上登录一个新的账号（添加账号）；状态由 Go `zeta-hub` 经 [HubBridge.accounts] 驱动。 */
class LoginFlow internal constructor(private val service: AccountService) {
    var state by mutableStateOf<LoginState>(LoginState.Idle)
        private set

    private var hubActive = false

    /** 登录开始了、还没完成或取消。 */
    val inProgress: Boolean
        get() = state.let {
            it != LoginState.Idle && it != LoginState.Done && it !is LoginState.Failed
        }

    /** 将 `zeta-hub` 推来的登录状态投射到 [state]。 */
    internal fun applyHubPatch(patch: HubAccountsPatch) {
        if (patch.loginUrl != null) {
            hubActive = true
            val verifying =
                state == LoginState.Verifying && patch.loginNotice == null && patch.working != null
            if (!verifying) {
                state = LoginState.WaitingCode(patch.loginUrl, patch.loginNotice)
            }
            return
        }
        if (!hubActive || patch.working != null) return
        // 刚点开始、中枢还没收到时推来的旧快照（可能还带着上一次登录的 loginSaved）：只认报错，别的等中枢开始后再说
        if (state == LoginState.Starting && patch.problem == null) return
        hubActive = false
        // 登录成没成以中枢说的为准（贴码完成或登录命令自己完成都带 loginSaved），只认这次拿到过授权网址的登录。
        val sawUrl = state is LoginState.WaitingCode || state == LoginState.Verifying
        state =
            when {
                patch.problem != null -> LoginState.Failed(patch.problem)
                sawUrl && patch.loginSaved != null -> LoginState.Done
                else -> LoginState.Idle
            }
    }

    /** 开始登录：关掉本包闲着的对话进程，请中枢发起登录。在主线程上调用。 */
    fun start() {
        cancel()
        service.closeForLogin()?.let {
            state = LoginState.Failed(it)
            return
        }
        val active = service.bridge ?: return
        hubActive = true
        state = LoginState.Starting
        active.startLogin(service.backend, service.harness)
    }

    /** 把授权码交给中枢。在主线程上调用。 */
    fun submit(code: String) {
        val waiting = state as? LoginState.WaitingCode ?: return
        val trimmed = code.trim()
        // 授权码带着 state 的工具（Claude Code）：没有 # 的是没复制全
        val needsState = Harnesses.desc(service.harness).loginCodeHasState
        if (trimmed.isEmpty() || (needsState && '#' !in trimmed)) {
            state = waiting.copy(notice = Strings.coreAccountsCodeIncomplete())
            return
        }
        state = LoginState.Verifying
        service.bridge?.submitLoginCode(service.backend, service.harness, trimmed)
    }

    /** 取消登录。在主线程上调用。 */
    fun cancel() {
        val waiting = state is LoginState.WaitingCode || state == LoginState.Verifying
        val wasHubActive = hubActive || waiting
        hubActive = false
        state = LoginState.Idle
        if (wasHubActive) {
            service.bridge?.cancelLogin(service.backend, service.harness)
        }
    }

    /** 用户改了授权码，上一次被退回的提示就不该再挂着。 */
    fun clearNotice() {
        (state as? LoginState.WaitingCode)?.let {
            if (it.notice != null) state = it.copy(notice = null)
        }
    }
}
