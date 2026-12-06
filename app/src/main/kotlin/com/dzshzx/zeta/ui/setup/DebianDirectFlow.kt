package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ssh.DebianDirectMigration
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSsh
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.settings.PassphraseDialog
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** 从 Debian SSH 配置建立直连受阻时询问是否改为经 Debian 添加的弹窗状态。 */
internal class DebianFallbackPrompt(
    val targetOrAlias: String,
    val title: String,
    val summary: String,
)

/** 统一编排「加主机从 ~/.ssh/config 选」与「已有主机转直连」的探测、信任确认与口令输入流程。 */
internal class DebianDirectFlow(
    private val scope: CoroutineScope,
    private val allowDebianFallback: Boolean,
    private val onReady: (DebianDirectMigration.Outcome.Ready) -> Unit,
    private val onFallbackDebian: ((String) -> Unit)? = null,
    private val onNotice: (title: String, message: String) -> Unit,
    /** 探测一次（在 IO 线程上调用）：目标、已确认的主机公钥、各候选私钥的口令。 */
    private val probe: (String, String?, Map<String, String>) -> DebianDirectMigration.Outcome,
) {
    var activeTarget by mutableStateOf<String?>(null)
        private set

    var trustConfirm by mutableStateOf<DebianDirectMigration.Outcome.ConfirmTrust?>(null)
        private set

    var passphrasePrompt by mutableStateOf<DebianDirectMigration.Outcome.NeedsPassphrase?>(null)
        private set

    var passphraseDraft by mutableStateOf("")

    var fallbackPrompt by mutableStateOf<DebianFallbackPrompt?>(null)
        private set

    private var currentTargetOrAlias: String = ""
    private var acceptedHostKey: String? = null
    private val passphrases = HashMap<String, String>()

    val busy: Boolean
        get() = activeTarget != null

    fun start(targetOrAlias: String) {
        if (busy) return
        currentTargetOrAlias = targetOrAlias
        acceptedHostKey = null
        passphrases.clear()
        runProbe()
    }

    fun confirmTrust() {
        val confirm = trustConfirm ?: return
        trustConfirm = null
        acceptedHostKey = confirm.seenHostKey
        runProbe()
    }

    fun dismissTrust() {
        trustConfirm = null
        clearSession()
    }

    fun submitPassphrase() {
        val prompt = passphrasePrompt ?: return
        val secret = passphraseDraft
        passphrasePrompt = null
        passphraseDraft = ""
        passphrases[prompt.candidateId] = secret
        runProbe()
    }

    fun dismissPassphrase() {
        passphrasePrompt = null
        passphraseDraft = ""
        clearSession()
    }

    fun confirmFallbackDebian() {
        val prompt = fallbackPrompt ?: return
        fallbackPrompt = null
        clearSession()
        onFallbackDebian?.invoke(prompt.targetOrAlias)
    }

    fun dismissFallbackDebian() {
        fallbackPrompt = null
        clearSession()
    }

    private fun runProbe() {
        val target = currentTargetOrAlias
        val accept = acceptedHostKey
        val secrets = passphrases.toMap()
        activeTarget = target
        scope.launch {
            val outcome = withContext(Dispatchers.IO) { probe(target, accept, secrets) }
            activeTarget = null
            handleOutcome(target, outcome)
        }
    }

    private fun handleOutcome(target: String, outcome: DebianDirectMigration.Outcome) {
        when (outcome) {
            is DebianDirectMigration.Outcome.Ready -> {
                clearSession()
                onReady(outcome)
            }
            is DebianDirectMigration.Outcome.ConfirmTrust -> trustConfirm = outcome
            is DebianDirectMigration.Outcome.NeedsPassphrase -> {
                passphraseDraft = ""
                passphrasePrompt = outcome
            }
            is DebianDirectMigration.Outcome.UnsupportedProxy -> handleProxy(target, outcome.proxy)
            is DebianDirectMigration.Outcome.Failed -> handleFailed(target, outcome.reason)
        }
    }

    private fun handleProxy(target: String, proxy: String) {
        if (allowDebianFallback && onFallbackDebian != null) {
            fallbackPrompt =
                DebianFallbackPrompt(
                    targetOrAlias = target,
                    title = Strings.setupRemoteDirectProxyTitle(),
                    summary = Strings.setupRemoteDirectProxyFallback(proxy),
                )
        } else {
            clearSession()
            onNotice(
                Strings.setupRemoteDirectProxyTitle(),
                Strings.setupRemoteDirectProxyKeepDebian(proxy),
            )
        }
    }

    private fun handleFailed(target: String, reason: String) {
        if (allowDebianFallback && onFallbackDebian != null) {
            fallbackPrompt =
                DebianFallbackPrompt(
                    targetOrAlias = target,
                    title = Strings.setupRemoteAddFailed(RemoteHosts.displayTarget(target)),
                    summary = Strings.setupRemoteDirectFailedFallback(reason),
                )
        } else {
            clearSession()
            onNotice(
                Strings.setupRemoteSwitchFailed(com.dzshzx.zeta.core.RemoteHost.Via.Direct.label),
                Strings.setupRemoteSwitchUnreachable(reason),
            )
        }
    }

    private fun clearSession() {
        acceptedHostKey = null
        passphrases.clear()
        passphraseDraft = ""
    }
}

/**
 * 从 Debian SSH 配置建立直连时探测一次的做法（在 IO 线程上调用）：主机、目标、已确认的主机公钥、各候选私钥的口令。界面上用真的； 单元测试里进不了
 * Debian，换成假的，走的还是设置页同一套流程。
 */
internal val LocalDebianDirectProbe =
    staticCompositionLocalOf<
        (
            PlatformCoordinator,
            SshBridge,
            String,
            String?,
            Map<String, String>,
        ) -> DebianDirectMigration.Outcome,
    > {
        { platform, ssh, target, accept, secrets ->
            DebianDirectMigration.probe(platform, ssh, target, accept, secrets)
        }
    }

@Composable
internal fun rememberDebianDirectFlow(
    scope: CoroutineScope,
    allowDebianFallback: Boolean,
    onReady: (DebianDirectMigration.Outcome.Ready) -> Unit,
    onFallbackDebian: ((String) -> Unit)? = null,
    onNotice: (title: String, message: String) -> Unit,
): DebianDirectFlow {
    val platform = LocalPlatform.current
    val ssh = LocalSsh.current
    val probe = LocalDebianDirectProbe.current
    return remember(platform, ssh, allowDebianFallback) {
        DebianDirectFlow(
            scope = scope,
            allowDebianFallback = allowDebianFallback,
            onReady = onReady,
            onFallbackDebian = onFallbackDebian,
            onNotice = onNotice,
            probe = { target, accept, secrets -> probe(platform, ssh, target, accept, secrets) },
        )
    }
}

/** 渲染 [DebianDirectFlow] 的指纹信任确认框、口令输入框与改走 Debian 确认框。 */
@Composable
internal fun DebianDirectDialogs(flow: DebianDirectFlow) {
    val lastTrust = rememberRetained(flow.trustConfirm)
    val lastPass = rememberRetained(flow.passphrasePrompt)
    val lastFallback = rememberRetained(flow.fallbackPrompt)

    val trustTitle =
        if (lastTrust?.mismatch == true) Strings.setupRemoteTrustMismatchTitle()
        else Strings.setupRemoteTrustUnknownTitle()
    val seenFp = lastTrust?.seenHostKey?.let(RemoteHosts::fingerprint).orEmpty()
    val trustSummary =
        if (lastTrust == null) null
        else if (lastTrust.mismatch) {
            Strings.setupRemoteTrustMismatchSummary(
                lastTrust.knownFingerprints.joinToString("\n"),
                seenFp,
            )
        } else {
            Strings.setupRemoteTrustUnknownSummary(lastTrust.resolvedTarget, seenFp)
        }

    ConfirmDialog(
        show = flow.trustConfirm != null,
        title = trustTitle,
        summary = trustSummary,
        confirmText = Strings.setupRemoteTrustConfirm(),
        destructive = lastTrust?.mismatch == true,
        onConfirm = flow::confirmTrust,
        onDismissRequest = flow::dismissTrust,
    )

    PassphraseDialog(
        show = flow.passphrasePrompt != null,
        name = lastPass?.candidateName.orEmpty(),
        value = flow.passphraseDraft,
        enabled = !flow.busy,
        onValueChange = { flow.passphraseDraft = it },
        onConfirm = flow::submitPassphrase,
        onDismiss = flow::dismissPassphrase,
    )

    ConfirmDialog(
        show = flow.fallbackPrompt != null,
        title = lastFallback?.title,
        summary = lastFallback?.summary,
        confirmText = Strings.setupRemoteAddViaDebian(),
        onConfirm = flow::confirmFallbackDebian,
        onDismissRequest = flow::dismissFallbackDebian,
    )
}
