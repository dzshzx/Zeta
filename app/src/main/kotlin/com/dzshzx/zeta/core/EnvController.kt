package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.conv.ClaudeUpdate
import com.dzshzx.zeta.core.diag.DiagEvents
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import kotlin.concurrent.thread
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject

enum class SetupState {
    Checking,
    NoRoot,
    NoEnvironment,
    Ready,
}

/**
 * Linux 环境这一摊：检查 root 和环境、识别 Linux 用户、安装、修复与可选工具、SSH 服务、Claude 账号的登录状态。
 * 状态都可观察，在主线程上读写；查询和命令在后台线程上跑，结果投递回主线程。
 */
class EnvController(
    private val settings: Settings,
    private val deviceSettings: DeviceSettingsStore,
    private val conversations: ConversationStore,
    private val accountsStore: AccountsStore,
    private val bridgeProvider: () -> HubBridge?,
    private val onEnvironmentReady: () -> Unit,
    assets: (String) -> String,
) {
    /** 检查完了、就绪（可观察）。 */
    val ready: Boolean
        get() = setup == SetupState.Ready

    /** 查过登录状态、手机上的命令行工具 [harness] 没登录（聊天页的空对话里给登录入口）。 */
    fun loggedOut(harness: String): Boolean = account(harness)?.loggedIn == false

    /** 账号页切换后知道了 [harness] 登录着的是 [email]（订阅 [plan]）：聊天页的登录提示、设备页的账号入口跟着变。 */
    fun showAccount(harness: String, email: String, plan: String) {
        setAccount(harness, AccountStatus(loggedIn = true, email = email, plan = plan))
    }

    /** 账号页让 [harness] 换到了中转 [name]（地址 [baseUrl]）：不算未登录，聊天页不给登录提示，账号入口写中转名。 */
    fun showRelay(harness: String, name: String, baseUrl: String) {
        setAccount(harness, AccountStatus.relay(name, baseUrl))
    }

    private val main = MainHandler()

    /** 检查的结果；[SetupState.Checking] 是还没查完。改成别的状态时，等着查完的（[whenChecked]）随后在主线程上接着做。 */
    var setup: SetupState
        get() = setupState
        set(value) {
            setupState = value
            if (value != SetupState.Checking && waiting.isNotEmpty()) main.post(::runWaiting)
        }

    private var setupState by mutableStateOf(SetupState.Checking)

    /** [checkSetup] 起的检查还没回来。只在主线程上碰。 */
    private var checking = false

    /** 等着检查完再做的事（[whenChecked]）。只在主线程上碰。 */
    private val waiting = ArrayList<() -> Unit>()

    /** 这个进程里查过一次了（不论结果）。闹钟、通知把被杀的 Zeta 拉起来、没有界面时没人去查，一直是 false。可观察。 */
    val checked: Boolean
        get() = setup != SetupState.Checking

    /** 查过了就马上做 [action]；还没查完时等查完（就绪、没 root、没环境都算）再做，没在查就先去查。在主线程上调用。 */
    fun whenChecked(action: () -> Unit) {
        if (checked) return action()
        waiting += action
        if (!checking) checkSetup()
    }

    private fun runWaiting() {
        if (!checked) return
        val actions = waiting.toList()
        waiting.clear()
        actions.forEach { it() }
    }

    /** 还没识别出环境时，设置页里显示和下次检测要用的 rootfs 路径。 */
    var rootfsHint by mutableStateOf(LinuxEnv.OWN_ROOTFS)
        private set

    /** 重新检测前设着的默认工作目录：新识别出的环境里还有这个目录就接着用，见 [checkSetup]。 */
    private var keptCwd: String? = null
    /** 重新检测后若原目录在新环境中不存在，需要同步回中枢的新默认工作目录。 */
    @Volatile private var resetLocalCwd: String? = null

    /** 安装 Debian 环境、登录 Claude 账号。 */
    val installer =
        EnvInstaller(
            onActivityChanged = conversations::onActivityChanged,
            setDefaultHarnessIfUnset = deviceSettings::setDefaultHarnessIfUnset,
            onInstalled = ::onEnvironmentInstalled,
            assets = assets,
        )
    private val sshService = SshService(installer, assets)

    /** Zeta 自带环境的磁盘镜像（设置 › Linux 环境 › 磁盘镜像）。 */
    val image =
        DiskImageController(
            conversationsWorking = { conversations.conversationsWorking },
            refreshSsh = ::refreshSsh,
            assets = assets,
        )

    /** 当前环境里 SSH 服务的状态；还没查过是 null。 */
    var ssh by mutableStateOf<SshStatus?>(null)

    var sshWorking by mutableStateOf(false)
        private set

    /** Zeta 自带环境那个位置的安装情况；null 表示还没查过。 */
    var ownStatus by mutableStateOf<EnvStatus?>(null)
        private set

    /** 当前环境里各命令行工具的登录状态，按工具名；没有的是还没查过。 */
    private val accounts = mutableStateMapOf<String, AccountStatus>()

    /** 当前环境里命令行工具 [harness] 的登录状态；null 表示还没查过。 */
    fun account(harness: String): AccountStatus? = accounts[Harnesses.normalize(harness)]

    fun setAccount(harness: String, status: AccountStatus?) {
        val key = Harnesses.normalize(harness)
        if (status == null) accounts.remove(key) else accounts[key] = status
    }

    var health by mutableStateOf<EnvHealth?>(null)

    var healthChecking by mutableStateOf(false)
        private set

    /** 正在进行或刚做完的一项维护（修复、更新 Claude Code）。 */
    data class Maintenance(
        val title: String,
        val running: Boolean,
        val detail: String,
        val ok: Boolean = true,
    )

    var maintenance by mutableStateOf<Maintenance?>(null)

    /** 在装环境或做维护：前台服务据此保持。 */
    val working: Boolean
        get() = installer.running || maintenance?.running == true

    /** 还没检查或没就绪时去检查一次。 */
    fun checkSetup() {
        setup = SetupState.Checking
        checking = true
        thread(name = "zeta-setup", isDaemon = true) {
            val saved = settings.env
            val state = detect(saved)
            val own = installer.status()
            DiagEvents.setupChecked(
                state.name,
                settings.env?.rootfs ?: saved?.rootfs,
                settings.env?.user,
            )
            main.post {
                checking = false
                setup = state
                ownStatus = own
                if (state == SetupState.Ready) onSetupReady(own)
            }
        }
    }

    /** 检查环境的那一步（在后台线程上跑）：查 root、环境还在不在、识别用户。测试换成直接给结果。 */
    internal var detect: (LinuxEnvConfig?) -> SetupState = ::detectSetupState

    private fun detectSetupState(saved: LinuxEnvConfig?): SetupState =
        when {
            !RootExec.hasRoot() -> SetupState.NoRoot
            // 环境可能已经不在了（比如被删掉），不能只凭存下来的设置就当它可用
            saved != null ->
                if (LinuxEnv.exists(saved.rootfs)) SetupState.Ready else SetupState.NoEnvironment
            else -> detectFreshEnv()
        }

    private fun detectFreshEnv(): SetupState {
        val detected = LinuxEnv.detect(rootfsHint) ?: return SetupState.NoEnvironment
        // 默认工作目录：第一次配环境时是用户的家目录（detect 给的）；重新检测前设过的，新环境里还有这个目录就不变
        val previousKept = keptCwd
        val kept = previousKept?.takeIf { cwd ->
            cwd != detected.defaultCwd &&
                runCatching {
                        LinuxEnv.run(detected, "[ -d ${LinuxEnv.quote(cwd)} ]").exitCode == 0
                    }
                    .getOrDefault(false)
        }
        val effectiveCwd = kept ?: detected.defaultCwd
        settings.env = detected.copy(defaultCwd = effectiveCwd)
        resetLocalCwd = effectiveCwd.takeIf { previousKept != null && it != previousKept }
        return SetupState.Ready
    }

    private fun onSetupReady(own: EnvStatus) {
        keptCwd = null
        resetLocalCwd?.let { cwd ->
            resetLocalCwd = null
            deviceSettings.setDefaultCwd(Backends.LOCAL, cwd)
        }
        Harnesses.defaultFor(own.harnesses)?.let {
            deviceSettings.setDefaultHarnessIfUnset(Backends.LOCAL, it)
        }
        // 顺带把磁盘上的镜像脚本换成这个版本的
        image.refresh()
        refreshAccount()
        onEnvironmentReady()
    }

    /** 换一个 rootfs（或原地重来）：丢掉已保存的环境，重新检查 root 并识别用户，默认工作目录在那边还有就留着。有对话在进行时只记下路径。 */
    fun redetect(rootfs: String) {
        rootfsHint = rootfs
        if (conversations.conversationsWorking) return
        if (settings.env != null) keptCwd = deviceSettings.defaultCwd(Backends.LOCAL)
        resetLocalCwd = null
        settings.env = null
        accounts.clear()
        health = null
        ssh = null
        conversations.dropConversations()
        checkSetup()
    }

    /** 有对话正在进行（或还有后台任务在跑）时不能换环境。 */
    val canSwitchEnvironment: Boolean
        get() = !conversations.conversationsWorking && !installer.running

    /** 环境装好了：还没有可用环境就直接用它，已经在用别的环境则由用户自己决定要不要切过来。 */
    fun onEnvironmentInstalled() {
        thread(isDaemon = true) {
            val own = installer.status()
            main.post {
                ownStatus = own
                if (setup != SetupState.Ready || settings.env?.rootfs == LinuxEnv.OWN_ROOTFS)
                    redetect(LinuxEnv.OWN_ROOTFS)
            }
        }
    }

    /** 重新查一次登录着的账号。 */
    fun refreshAccount() {
        val config = settings.env ?: return
        loadAccount("zeta-account", config, { readClaudeAccount(config) }) {
            setAccount(Harnesses.CLAUDE, it)
        }
        loadAccount("zeta-agy-account", config, { readHubAccount(Harnesses.AGY) }) {
            setAccount(Harnesses.AGY, it)
        }
        loadAccount("zeta-codex-account", config, { readHubAccount(Harnesses.CODEX) }) {
            setAccount(Harnesses.CODEX, it)
        }
    }

    /** 另起线程 [read]，读到了、且环境还是 [config] 那一个时在主线程上 [apply]。 */
    private fun loadAccount(
        name: String,
        config: LinuxEnvConfig,
        read: () -> AccountStatus?,
        apply: (AccountStatus) -> Unit,
    ) {
        thread(name = name, isDaemon = true) {
            val shown = read() ?: return@thread
            main.post { if (settings.env?.rootfs == config.rootfs) apply(shown) }
        }
    }

    /** 请中枢重读本机 [harness] 的账号状态，返回等它答的函数（最多等 15 秒）：先发请求、用时再等，好和别的读取同时进行。 */
    private fun requestAccountState(harness: String): () -> AccountsState? {
        val bridge = bridgeProvider()?.accounts ?: return { null }
        val latch = java.util.concurrent.CountDownLatch(1)
        val loaded = java.util.concurrent.atomic.AtomicReference<AccountsState?>()
        bridge.refreshAccounts(Backends.LOCAL, harness) { state ->
            loaded.set(state)
            latch.countDown()
        }
        return {
            latch.await(15, java.util.concurrent.TimeUnit.SECONDS)
            loaded.get()
        }
    }

    private fun readClaudeAccount(config: LinuxEnvConfig): AccountStatus? =
        claudeAccountOf(
            request = { requestAccountState(Harnesses.CLAUDE) },
            authStatus = {
                LinuxEnv.run(
                        config,
                        "PATH=\"\$PATH:\$HOME/.local/bin\"; exec claude auth status",
                        timeoutMs = 60_000,
                    )
                    .stdout
            },
        )

    private fun readHubAccount(harness: String): AccountStatus? {
        val state = runCatching { requestAccountState(harness)() }.getOrNull() ?: return null
        return state.relay?.let { AccountStatus.relay(it.name, it.baseUrl) }
            ?: AccountStatus(
                loggedIn = state.loggedIn,
                email = state.current?.email?.ifBlank { null },
                plan = state.current?.plan?.ifBlank { null },
            )
    }

    fun checkHealth() {
        val config = settings.env ?: return
        if (healthChecking) return
        healthChecking = true
        val effectiveConfig = config.copy(defaultCwd = deviceSettings.defaultCwd(Backends.LOCAL))
        thread(name = "zeta-health", isDaemon = true) {
            val result = installer.health(effectiveConfig)
            main.post {
                healthChecking = false
                health = result
            }
        }
    }

    private fun runMaintenance(
        title: String,
        asRoot: Boolean,
        command: String,
        after: () -> Unit = {},
    ) {
        val config = settings.env ?: return
        runMaintenanceTask(
            title,
            work = { progress ->
                val (ok, output) = installer.maintain(config, asRoot, command, progress)
                ok to output.lines().takeLast(4).joinToString("\n")
            },
            after = after,
        )
    }

    /**
     * 在后台线程做一件维护的事 [work]，进度和结果显示在维护卡片上：[work] 边做边把一行进度交给它拿到的回调，做完答「成没成、卡片上
     * 留什么字」。没有环境或已有一件在做时不做。做完在主线程上调 [after]。
     */
    private fun runMaintenanceTask(
        title: String,
        work: (progress: (String) -> Unit) -> Pair<Boolean, String>,
        after: () -> Unit = {},
    ) {
        if (settings.env == null || maintenance?.running == true) return
        maintenance = Maintenance(title, running = true, detail = "")
        conversations.onActivityChanged()
        thread(name = "zeta-maintain", isDaemon = true) {
            val (ok, detail) =
                work { line ->
                    main.post { maintenance = Maintenance(title, running = true, detail = line) }
                }
            main.post {
                maintenance = Maintenance(title, running = false, detail = detail, ok = ok)
                conversations.onActivityChanged()
                after()
            }
        }
    }

    /** 修复软件包并补齐常用工具。 */
    fun repairEnvironment() =
        runMaintenance(
            Strings.coreMaintainRepair(),
            asRoot = true,
            command = installer.repairCommand,
        ) {
            checkHealth()
        }

    private fun installCli(title: String, optionalStep: String) =
        runMaintenance(title, asRoot = false, command = installer.optionalCommand(optionalStep)) {
            refreshOwnStatus()
            checkHealth()
            refreshAccount()
        }

    fun installClaude() = installCli(Strings.coreMaintainInstallClaude(), "claude")

    fun installAgy() = installCli(Strings.coreMaintainInstallAgy(), "install-agy")

    fun installCodex() = installCli(Strings.coreMaintainInstallCodex(), "install-codex")

    /** 经本机核心跑 `system.<harness>_update`，与远程主机共用更新命令和缓存失效；成功后刷新模型清单并复查体检。 */
    fun updateCli(harness: String, title: String) {
        var outcome: ClaudeUpdate? = null
        runMaintenanceTask(
            title,
            work = {
                runCatching {
                        val active =
                            bridgeProvider()
                                ?: throw ServeError(
                                    deviceSettings.unavailableReason(Backends.LOCAL),
                                )
                        active.updateCli(Backends.LOCAL, harness)
                    }
                    .fold(
                        onSuccess = {
                            outcome = it
                            it.ok to cliActionNote(it, harness)
                        },
                        onFailure = { error ->
                            false to
                                (error.message?.takeIf { it.isNotBlank() }
                                    ?: cliUpdateFallbackError(harness))
                        },
                    )
            },
        ) {
            val updated = outcome
            if (updated != null && updated.ok && updated.version != null) {
                deviceSettings.refreshModelChoices(Backends.LOCAL, harness)
            }
            checkHealth()
        }
    }

    private fun refreshOwnStatus() {
        thread(isDaemon = true) {
            val own = installer.status()
            main.post { ownStatus = own }
        }
    }

    fun refreshSsh() {
        val config = settings.env ?: return
        thread(name = "zeta-sshd-status", isDaemon = true) {
            val status = sshService.status(config)
            main.post { if (settings.env?.rootfs == config.rootfs) ssh = status }
        }
    }

    /** 启动、停止、开机自启这类很快的操作；不成功时把原因放进维护卡片。 */
    private fun sshAction(title: String, action: (LinuxEnvConfig) -> String?) {
        val config = settings.env ?: return
        if (sshWorking) return
        sshWorking = true
        thread(name = "zeta-sshd-status", isDaemon = true) {
            val problem = runCatching {
                action(config)
            }
                .getOrElse { it.message ?: Strings.coreFailed() }
            val status = sshService.status(config)
            main.post {
                sshWorking = false
                ssh = status
                if (problem != null)
                    maintenance = Maintenance(title, running = false, detail = problem, ok = false)
            }
        }
    }

    fun startSsh() = sshAction(Strings.coreSshStart()) { sshService.start(it) }

    fun stopSsh() = sshAction(Strings.coreSshStop()) { sshService.stop(it) }

    fun setSshAutostart(on: Boolean) =
        sshAction(Strings.coreSshAutostart()) { sshService.autostart(it, on) }

    fun setupSsh() {
        val user = settings.env?.user ?: return
        runMaintenance(
            Strings.coreSshSetup(),
            asRoot = true,
            command = installer.optionalCommand("ssh-setup") + " " + LinuxEnv.quote(user),
        ) {
            refreshSsh()
        }
    }

    fun addSshKey(key: String) {
        val user = settings.env?.user ?: return
        val line = key.lineSequence().firstOrNull { it.isNotBlank() }?.trim() ?: return
        runMaintenance(
            Strings.coreSshAddKey(),
            asRoot = true,
            command =
                installer.optionalCommand("ssh-addkey") +
                    " " +
                    LinuxEnv.quote(user) +
                    " " +
                    LinuxEnv.quote(line),
        ) {
            refreshSsh()
        }
    }

    /** 安装一样可选工具（go / node / python）；已经是 Zeta 装的则更新到最新版。 */
    fun installOptional(name: String) =
        runMaintenance(
            title =
                if (name in health?.zetaOwned.orEmpty())
                    Strings.coreOptionalUpdate(optionalName(name))
                else Strings.coreOptionalInstall(optionalName(name)),
            asRoot = name != "python",
            command = installer.optionalCommand(name),
        ) {
            checkHealth()
        }

    /** 卸载一样 Zeta 装的可选工具。别处装的脚本会拒绝。 */
    fun removeOptional(name: String) =
        runMaintenance(
            title = Strings.coreOptionalRemove(optionalName(name)),
            asRoot = name != "python",
            command = installer.optionalCommand("remove") + " " + name,
        ) {
            checkHealth()
        }

    /** 退出本机工具 [harness] 在用的登录：怎么退由核心定（中枢的 `accounts.logout`），进度和结果照别的维护显示在维护卡片上，没退成时卡片上 是核心给的原因。 */
    fun logout(harness: String) =
        runMaintenanceTask(
            Strings.coreMaintainLogout(),
            work = {
                val problem = runCatching {
                    accountsStore.logoutAccount(Backends.LOCAL, harness)
                }
                    .exceptionOrNull()
                (problem == null) to problem?.let { it.message ?: Strings.coreFailed() }.orEmpty()
            },
        ) {
            refreshAccount()
        }

    fun dismissMaintenance() {
        if (maintenance?.running == false) maintenance = null
    }

    /** 改默认工作目录：还没开始的新对话跟着换过去。 */
    fun setDefaultCwd(cwd: String) {
        if (settings.env == null) return
        deviceSettings.setDefaultCwd(Backends.LOCAL, cwd)
    }

    internal companion object {
        private val json = Json {
            ignoreUnknownKeys = true
            isLenient = true
        }

        /**
         * 本机 Claude 账号：两段同时进行，先请中枢重读账号（[request] 发出请求，返回等它答的函数），接着跑 `claude auth
         * status`（[authStatus]，答它的标准输出），最后才等中枢答，总共等两段里较长的那段。 中枢读到的在用账号给套餐名，没登录时看中枢说的在用中转。
         */
        fun claudeAccountOf(
            request: () -> () -> AccountsState?,
            authStatus: () -> String,
        ): AccountStatus? {
            val listing = runCatching(request).getOrDefault { null }
            val out = runCatching(authStatus).getOrNull() ?: return null
            val o =
                runCatching { json.parseToJsonElement(out) as? JsonObject }.getOrNull()
                    ?: return null
            val listed = runCatching { listing() }.getOrNull()
            val status = AccountStatus.fromAuthStatus(o, listed?.current)
            val relay = if (!status.loggedIn) listed?.relay else null
            return relay?.let { AccountStatus.relay(it.name, it.baseUrl) } ?: status
        }
    }
}

/** 可选工具在界面上的名字。 */
fun optionalName(name: String): String =
    when (name) {
        "go" -> "Go"
        "node" -> "Node.js"
        "apk" -> Strings.coreOptionalApk()
        else -> "Python / uv"
    }
