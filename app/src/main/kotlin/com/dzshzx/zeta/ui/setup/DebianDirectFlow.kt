package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ssh.DebianDirectMigration
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.rememberRetained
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
    private val hub: ConversationHub,
    private val scope: CoroutineScope,
    private val allowDebianFallback: Boolean,
    private val onReady: (DebianDirectMigration.Outcome.Ready) -> Unit,
    private val onFallbackDebian: ((String) -> Unit)? = null,
    private val onNotice: (title: String, message: String) -> Unit,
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
            val outcome =
                withContext(Dispatchers.IO) {
                    DebianDirectMigration.probe(hub, target, accept, secrets)
                }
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

@Composable
internal fun rememberDebianDirectFlow(
    hub: ConversationHub,
    scope: CoroutineScope,
    allowDebianFallback: Boolean,
    onReady: (DebianDirectMigration.Outcome.Ready) -> Unit,
    onFallbackDebian: ((String) -> Unit)? = null,
    onNotice: (title: String, message: String) -> Unit,
): DebianDirectFlow =
    remember(hub, allowDebianFallback) {
        DebianDirectFlow(
            hub = hub,
            scope = scope,
            allowDebianFallback = allowDebianFallback,
            onReady = onReady,
            onFallbackDebian = onFallbackDebian,
            onNotice = onNotice,
        )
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

    ConfirmDialog(
        show = flow.passphrasePrompt != null,
        title = Strings.sshKeyPassphraseTitle(),
        summary = Strings.sshKeyPassphraseSummary(lastPass?.candidateName.orEmpty()),
        confirmText = Strings.sshKeyPassphraseConfirm(),
        confirmEnabled = !flow.busy && flow.passphraseDraft.isNotEmpty(),
        onConfirm = flow::submitPassphrase,
        onDismissRequest = flow::dismissPassphrase,
    ) {
        DialogTextField(
            value = flow.passphraseDraft,
            onValueChange = { flow.passphraseDraft = it },
            hint = Strings.sshKeyPassphraseHint(),
            enabled = !flow.busy,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        )
    }

    ConfirmDialog(
        show = flow.fallbackPrompt != null,
        title = lastFallback?.title,
        summary = lastFallback?.summary,
        confirmText = Strings.setupRemoteAddViaDebian(),
        onConfirm = flow::confirmFallbackDebian,
        onDismissRequest = flow::dismissFallbackDebian,
    )
}
