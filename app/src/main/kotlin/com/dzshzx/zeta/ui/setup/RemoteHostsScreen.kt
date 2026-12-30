package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.ssh.ImportedKey
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalSsh
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.ConfirmSheet
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.settings.DeviceNameDialog
import com.dzshzx.zeta.ui.settings.DeviceNameRow
import com.dzshzx.zeta.ui.settings.OwnKeyDialog
import com.dzshzx.zeta.ui.settings.OwnKeyGroup
import com.dzshzx.zeta.ui.settings.shortFingerprint
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

private class ProbeNotice(val title: String, val message: String)

private sealed interface AddStep {
    data object Idle : AddStep

    data class Fetching(val target: String) : AddStep

    data class Confirming(val info: RemoteHosts.HostKeyInfo) : AddStep

    data class Probing(val target: String) : AddStep
}

/**
 * 添加直连远程主机：输入 `用户@主机[:端口]` 地址，由 Zeta 直连探测家目录、CLI 工具、系统和 CPU。
 * 加好的主机列在设置首页，点进去是它的主机页（[RemoteHostScreen]）。
 */
@Composable
fun RemoteHostsScreen(
    onBack: () -> Unit,
    onOpenKeys: (() -> Unit)? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val ssh = LocalSsh.current
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var key by remember { mutableStateOf<Result<SshKey>?>(null) }
    var step by remember { mutableStateOf<AddStep>(AddStep.Idle) }
    val confirming = (step as? AddStep.Confirming)?.info
    val lastConfirming = rememberRetained(confirming)
    var activeJob by remember { mutableStateOf<Job?>(null) }
    var notice by remember { mutableStateOf<ProbeNotice?>(null) }
    val lastNotice = rememberRetained(notice)
    var typing by remember { mutableStateOf(false) }
    var showingKey by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }

    fun cancelActive() {
        val job = activeJob
        activeJob = null
        job?.cancel()
        if (step is AddStep.Fetching || step is AddStep.Probing) {
            step = AddStep.Idle
        }
    }

    fun startStep(
        next: AddStep,
        block: suspend (isCurrent: () -> Boolean) -> Unit,
    ) {
        step = next
        lateinit var job: Job
        job =
            scope.launch(start = CoroutineStart.LAZY) {
                try {
                    block { activeJob === job }
                } finally {
                    if (activeJob === job) activeJob = null
                }
            }
        activeJob = job
        job.start()
    }

    LaunchedEffect(ssh) { key = withContext(Dispatchers.IO) { runCatching { ssh.key } } }
    DisposableEffect(Unit) { onDispose { cancelActive() } }

    suspend fun finishAdd(
        target: String,
        probe: RemoteHosts.Probe.Ok,
    ): ProbeNotice {
        val shownTarget = RemoteHosts.displayTarget(target)
        val added = withContext(Dispatchers.IO) { deviceSettings.addRemoteHost(probe.token) }
        return added.fold(
            onSuccess = {
                deviceSettings.onRemoteHostAdded(it)
                addedNotice(it.host, probe)
            },
            onFailure = { err ->
                ProbeNotice(
                    Strings.setupRemoteAddFailed(shownTarget),
                    err.message ?: Strings.coreNotConnected(),
                )
            },
        )
    }

    fun fetchFingerprint(target: String) {
        if (step is AddStep.Fetching || step is AddStep.Probing) return
        val shownTarget = RemoteHosts.displayTarget(target)
        startStep(AddStep.Fetching(target)) { isCurrent ->
            val fetched = ssh.fetchHostKey(target)
            if (!isCurrent()) return@startStep
            step =
                when (fetched) {
                    is RemoteHosts.HostKeyFetch.Failed -> {
                        notice =
                            ProbeNotice(
                                Strings.setupRemoteAddFailed(shownTarget),
                                fetched.message,
                            )
                        AddStep.Idle
                    }
                    is RemoteHosts.HostKeyFetch.Ok ->
                        AddStep.Confirming(
                            fetched.info.copy(target = fetched.info.target.ifBlank { target }),
                        )
                }
        }
    }

    fun confirmAndAdd(info: RemoteHosts.HostKeyInfo) {
        if (step !is AddStep.Confirming || key?.isSuccess != true) return
        val shownTarget = RemoteHosts.displayTarget(info.target)
        startStep(AddStep.Probing(info.target)) { isCurrent ->
            val probe = withContext(Dispatchers.IO) { ssh.probe(info.target, info.hostKey) }
            if (!isCurrent()) return@startStep
            val resultNotice =
                when (probe) {
                    is RemoteHosts.Probe.Failed ->
                        ProbeNotice(Strings.setupRemoteAddFailed(shownTarget), probe.reason)
                    is RemoteHosts.Probe.HostKeyChanged -> {
                        val newFingerprint = RemoteHosts.fingerprint(probe.hostKey)
                        val detail =
                            if (newFingerprint != null) {
                                Strings.setupRemoteAddFingerprintChanged(
                                    info.fingerprint,
                                    newFingerprint,
                                )
                            } else {
                                Strings.setupRemoteFingerprintMismatch()
                            }
                        ProbeNotice(Strings.setupRemoteFingerprintChanged(), detail)
                    }
                    is RemoteHosts.Probe.Ok -> finishAdd(info.target, probe)
                }
            if (!isCurrent()) return@startStep
            step = AddStep.Idle
            notice = resultNotice
        }
    }

    val keyReady = key?.isSuccess == true
    val keyFailed = key?.isFailure == true
    val statusSummary =
        when (val current = step) {
            is AddStep.Fetching ->
                Strings.setupRemoteFetchingFingerprint(RemoteHosts.displayTarget(current.target))
            is AddStep.Probing ->
                Strings.setupRemoteConnectingTo(RemoteHosts.displayTarget(current.target))
            AddStep.Idle,
            is AddStep.Confirming -> null
        }

    MiuixPage(
        title = Strings.setupRemoteAddTitle(),
        onBack = onBack,
        dialogs = {
            TypeAddressDialog(
                show = typing,
                keyFailed = keyFailed,
                draft = draft,
                onDraftChange = { draft = it },
                idle = step is AddStep.Idle || step is AddStep.Confirming,
                onConfirm = { target ->
                    typing = false
                    target?.let(::fetchFingerprint)
                },
                onDismiss = {
                    if (!typing) return@TypeAddressDialog
                    typing = false
                    if (step is AddStep.Fetching) cancelActive()
                },
            )
            ConfirmHostKeyDialog(
                show = confirming != null,
                info = lastConfirming,
                keyState = key,
                confirmEnabled = keyReady && step is AddStep.Confirming,
                onConfirm = {
                    val current = (step as? AddStep.Confirming)?.info ?: return@ConfirmHostKeyDialog
                    confirmAndAdd(current)
                },
                onDismiss = {
                    if (step is AddStep.Confirming) step = AddStep.Idle
                },
            )
            val authorized = key?.getOrNull()?.authorizedKey
            OwnKeyDialog(
                show = showingKey,
                authorized = authorized,
                onCopy = {
                    showingKey = false
                    authorized?.let { copyText(context, "ssh_public_key", it) }
                },
                onDismiss = { showingKey = false },
            )
            NoticeDialog(
                show = notice != null,
                title = lastNotice?.title,
                summary = lastNotice?.message,
                onDismissRequest = { notice = null },
            )
        },
    ) {
        item(key = "add") {
            AddHostGroup(
                statusSummary = statusSummary,
                onType = {
                    draft = ""
                    typing = true
                },
            )
        }
        item(key = "key") {
            OwnKeyGroup(key, onShow = { showingKey = true }, onOpenKeys = onOpenKeys)
        }
    }
}

private fun addedNotice(
    host: RemoteHost,
    probe: RemoteHosts.Probe.Ok,
): ProbeNotice {
    val fingerprint =
        host.fingerprint?.let { "\n" + Strings.setupRemoteFingerprintLine(it) }.orEmpty()
    return ProbeNotice(
        Strings.setupRemoteAdded(host.name),
        probe.summary + fingerprint + "\n" + Strings.setupRemoteAddedHint(),
    )
}

@Composable
private fun TypeAddressDialog(
    show: Boolean,
    keyFailed: Boolean,
    draft: String,
    onDraftChange: (String) -> Unit,
    idle: Boolean,
    onConfirm: (String?) -> Unit,
    onDismiss: () -> Unit,
) {
    val target = RemoteHosts.directTarget(draft)
    val summary =
        if (keyFailed) Strings.setupRemoteNoKey()
        else Strings.setupRemoteTypeDirect(RemoteHosts.DIRECT_TARGET_HINT)
    ConfirmSheet(
        show = show,
        onDismissRequest = onDismiss,
        title = Strings.setupRemoteTypeAddress(),
        confirmText = Strings.setupRemoteFetchFingerprint(),
        confirmEnabled = target != null && idle && !keyFailed,
        onConfirm = { onConfirm(target) },
    ) {
        DialogSummaryText(summary)
        DialogTextField(
            value = draft,
            onValueChange = onDraftChange,
            hint = "user@example.com",
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
    }
}

@Composable
private fun ConfirmHostKeyDialog(
    show: Boolean,
    info: RemoteHosts.HostKeyInfo?,
    keyState: Result<SshKey>?,
    confirmEnabled: Boolean,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val summary = info?.let {
        Strings.setupRemoteConfirmFingerprintSummary(
            RemoteHosts.displayTarget(it.target),
            it.algorithm.ifBlank { "—" },
            it.fingerprint,
        )
    }
    val keyNote: (@Composable () -> Unit)? =
        when {
            keyState == null -> {
                { SmallNote(Strings.setupRemoteReading()) }
            }
            keyState.isFailure -> {
                { SmallNote(Strings.setupRemoteNoKey(), error = true) }
            }
            else -> null
        }
    ConfirmDialog(
        show = show,
        title = Strings.setupRemoteConfirmFingerprintTitle(),
        summary = summary,
        confirmText = Strings.setupRemoteTrustAndConnect(),
        confirmEnabled = confirmEnabled,
        onConfirm = onConfirm,
        onDismissRequest = onDismiss,
        content = keyNote,
    )
}

@Composable
private fun AddHostGroup(
    statusSummary: String?,
    onType: () -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupRemoteAddGroup(),
        footer = Strings.setupRemoteAddFooterDirect(),
    ) {
        item {
            ArrowPreference(
                title = Strings.setupRemoteTypeAddress(),
                summary = statusSummary,
                enabled = statusSummary == null,
                onClick = onType,
            )
        }
    }
}

/** 一台已添加的远程主机页：CLI 配置入口、连接开关、设备名、地址、密钥、指纹、默认目录、连通性检查与移除。 */
@Composable
internal fun RemoteHostScreen(
    id: String,
    onBack: () -> Unit,
    cli: LazyListScope.() -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    val scope = rememberCoroutineScope()
    val host = deviceSettings.remoteHost(id)
    val shown = rememberRetained(host) ?: return
    var renaming by remember { mutableStateOf(false) }
    var cwdEditing by remember { mutableStateOf(false) }
    var cwdOpenKey by remember { mutableIntStateOf(0) }
    var removing by remember { mutableStateOf(false) }
    var disconnecting by remember { mutableStateOf(false) }
    var checking by remember { mutableStateOf(false) }
    var check by remember { mutableStateOf<String?>(null) }
    var changedKey by remember { mutableStateOf<String?>(null) }
    val lastChangedKey = rememberRetained(changedKey)
    LaunchedEffect(host) { if (host == null) onBack() }

    fun checkConnection() {
        checking = true
        check = null
        scope.launch {
            val result = withContext(Dispatchers.IO) { deviceSettings.checkRemoteHost(id) }
            checking = false
            check =
                when (result) {
                    is DeviceCheckResult.Failed -> Strings.setupRemoteCheckFailed(result.reason)
                    is DeviceCheckResult.HostKeyChanged -> {
                        changedKey = result.hostKey
                        Strings.setupRemoteCheckFingerprint()
                    }
                    is DeviceCheckResult.Ok -> Strings.setupRemoteCheckOk(result.summary)
                }
        }
    }

    fun trustChangedKey() {
        val fresh = changedKey
        changedKey = null
        if (fresh != null) {
            deviceSettings.trustHostKey(id, fresh)
            check = Strings.setupRemoteTrusted()
        }
    }

    MiuixPage(
        title = shown.name,
        onBack = onBack,
        dialogs = {
            RemoteHostDialogs(
                id = id,
                shown = shown,
                renaming = renaming,
                changedKey = changedKey,
                lastChangedKey = lastChangedKey,
                disconnecting = disconnecting,
                removing = removing,
                onDismissRename = { renaming = false },
                onTrustChangedKey = ::trustChangedKey,
                onDismissChangedKey = { changedKey = null },
                onDismissDisconnect = { disconnecting = false },
                onRemove = {
                    removing = false
                    deviceSettings.removeRemoteHost(id)
                },
                onDismissRemove = { removing = false },
            )
        },
    ) {
        cli()
        item(key = "host") {
            ConnectionGroup(
                host = shown,
                checking = checking,
                onConnect = { on ->
                    connectOrAsk(deviceSettings, conversations, id, on) { disconnecting = true }
                },
                onRename = { renaming = true },
                onEditCwd = {
                    cwdOpenKey++
                    cwdEditing = true
                },
            )
        }
        item(key = "check") {
            CheckGroup(
                check = check,
                checking = checking,
                onCheck = ::checkConnection,
            )
        }
        item(key = "remove") {
            PreferenceGroup {
                item { DangerRow(Strings.setupRemoteRemoveRow()) { removing = true } }
            }
        }
    }
    SlideInPage(cwdEditing, onBack = { cwdEditing = false }) {
        RemoteDirPickerScreen(
            backend = id,
            mode = RemoteDirPickerMode.DefaultCwd,
            initialPath = shown.defaultCwd,
            openKey = cwdOpenKey,
            active = cwdEditing,
            onSelected = { cwdEditing = false },
            onBack = { cwdEditing = false },
        )
    }
}

private fun connectOrAsk(
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    id: String,
    on: Boolean,
    ask: () -> Unit,
) {
    if (!on && conversations.hostWorking(id)) ask() else deviceSettings.setConnected(id, on)
}

@Composable
private fun RemoteHostDialogs(
    id: String,
    shown: RemoteHost,
    renaming: Boolean,
    changedKey: String?,
    lastChangedKey: String?,
    disconnecting: Boolean,
    removing: Boolean,
    onDismissRename: () -> Unit,
    onTrustChangedKey: () -> Unit,
    onDismissChangedKey: () -> Unit,
    onDismissDisconnect: () -> Unit,
    onRemove: () -> Unit,
    onDismissRemove: () -> Unit,
) {
    DeviceNameDialog(id, show = renaming, onDismiss = onDismissRename)
    ConfirmDialog(
        show = changedKey != null,
        title = Strings.setupRemoteFingerprintChanged(),
        summary =
            Strings.setupRemoteFingerprintChangedSummary(
                shown.fingerprint ?: "—",
                lastChangedKey?.let(RemoteHosts::fingerprint) ?: "—",
            ),
        confirmText = Strings.setupRemoteTrustNew(),
        destructive = true,
        onConfirm = onTrustChangedKey,
        onDismissRequest = onDismissChangedKey,
    )
    DisconnectDialog(shown, show = disconnecting, onDismiss = onDismissDisconnect)
    ConfirmDialog(
        show = removing,
        title = Strings.setupRemoteRemoveTitle(shown.name),
        summary = Strings.setupRemoteRemoveSummary(),
        confirmText = Strings.setupRemoteRemove(),
        destructive = true,
        onConfirm = onRemove,
        onDismissRequest = onDismissRemove,
    )
}

@Composable
private fun DisconnectDialog(
    host: RemoteHost,
    show: Boolean,
    onDismiss: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    ConfirmDialog(
        show = show,
        title = Strings.setupRemoteDisconnectTitle(host.name),
        summary = Strings.setupRemoteDisconnectBusy(),
        confirmText = Strings.setupRemoteDisconnect(),
        onConfirm = {
            onDismiss()
            deviceSettings.setConnected(host.id, false)
        },
        onDismissRequest = onDismiss,
    )
}

@Composable
private fun CheckGroup(check: String?, checking: Boolean, onCheck: () -> Unit) {
    PreferenceGroup(footer = check) {
        item {
            ActionRow(
                title =
                    if (checking) Strings.setupRemoteConnecting() else Strings.setupRemoteCheck(),
                enabled = !checking,
                onClick = onCheck,
            )
        }
    }
}

@Composable
private fun LoginKeyChoice(
    host: RemoteHost,
    imported: List<ImportedKey>,
    store: ImportedKeyStore,
    enabled: Boolean,
    onSelect: (String?) -> Unit,
) {
    val current = host.key?.takeIf { it.isNotEmpty() }
    val missingSelected =
        current != null &&
            current != ImportedKeyStore.KEY_ZETA &&
            imported.none { it.id == current }
    val selectedInvalid =
        missingSelected ||
            (current != null && current != ImportedKeyStore.KEY_ZETA && !store.isReadable(current))
    val values =
        buildList<String?> {
            add(null)
            add(ImportedKeyStore.KEY_ZETA)
            imported.forEach { add(it.id) }
            if (missingSelected) add(current)
        }
    val labels = buildList {
        add(Strings.sshKeyAuto())
        add(Strings.sshKeyOwn())
        imported.forEach { add(it.name) }
        if (missingSelected) add(Strings.sshKeyMissingLabel())
    }
    DropdownPreference(
        title = Strings.sshKeyLoginKey(),
        summary = if (selectedInvalid) CoreStrings.sshImportedKeyInvalid() else null,
        items = labels,
        selectedIndex = values.indexOf(current),
        enabled = enabled,
        onSelectedIndexChange = { index ->
            if (index in values.indices) onSelect(values[index])
        },
    )
}

@Composable
private fun ConnectionGroup(
    host: RemoteHost,
    checking: Boolean,
    onConnect: (Boolean) -> Unit,
    onRename: () -> Unit,
    onEditCwd: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val ssh = LocalSsh.current
    val imported = ssh.keyStore.entries
    PreferenceGroup(
        title = Strings.setupRemoteConnectionGroup(),
        footer =
            if (host.connected) Strings.setupRemoteConnectOn() else Strings.setupRemoteConnectOff(),
    ) {
        item {
            SwitchPreference(
                title = Strings.setupRemoteConnect(),
                checked = host.connected,
                enabled = !checking,
                onCheckedChange = onConnect,
            )
        }
        item { DeviceNameRow(host.id) { onRename() } }
        item {
            ValueRow(Strings.setupRemoteAddress(), RemoteHosts.displayTarget(host.target))
        }
        item {
            LoginKeyChoice(
                host = host,
                imported = imported,
                store = ssh.keyStore,
                enabled = !checking,
                onSelect = { deviceSettings.setHostKey(host.id, it) },
            )
        }
        host.fingerprint?.let { fingerprint ->
            item {
                BasicComponent(
                    title = Strings.setupRemoteFingerprint(),
                    summary = shortFingerprint(fingerprint),
                )
            }
        }
        item { ValueRow(Strings.setupRemoteHome(), host.home) }
        item {
            ArrowPreference(
                title = Strings.setupDefaultCwd(),
                summary = host.defaultCwd,
                onClick = onEditCwd,
            )
        }
    }
}
