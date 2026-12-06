package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.ssh.ImportedKey
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSsh
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.settings.DeviceNameDialog
import com.dzshzx.zeta.ui.settings.DeviceNameRow
import com.dzshzx.zeta.ui.settings.OwnKeyDialog
import com.dzshzx.zeta.ui.settings.OwnKeyGroup
import com.dzshzx.zeta.ui.settings.shortFingerprint
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

private val Vias = listOf(RemoteHost.Via.Direct, RemoteHost.Via.Debian)

/** 加一台主机时连接检查的结果，给对话框显示。 */
private class ProbeNotice(val title: String, val message: String)

/** 正在连的地址，和是从哪一行加的（那一行显示「正在连接」）。同一时间只连一个。 */
private class Probing(val target: String, val fromConfig: Boolean)

/**
 * 添加远程主机：上面的 Claude Code 也能在 Zeta 里用（侧栏顶部切换）。两种连法（[RemoteHost.via]）：经手机 Debian 的 OpenSSH， 或 Zeta
 * 用自己的密钥直连。加法：从手机 Debian 的 ~/.ssh/config 里选（经 Debian），或输入地址（两种连法都行， 默认
 * [DeviceSettingsStore.defaultVia]）。加之前先连一次，查家目录、claude、系统和 CPU。加好的主机列在设置首页，
 * 点进去是它的主机页（[RemoteHostScreen]）。
 */
@Composable
fun RemoteHostsScreen(
    onBack: () -> Unit,
    onOpenKeys: (() -> Unit)? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val ssh = LocalSsh.current
    val scope = rememberCoroutineScope()
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    val hosts = deviceSettings.remoteHosts
    val debian = deviceSettings.usable(Backends.LOCAL)
    // Zeta 的密钥：第一次打开时从 Keystore 取（没有就生成），取不到时是原因
    var key by remember { mutableStateOf<Result<SshKey>?>(null) }
    var probing by remember { mutableStateOf<Probing?>(null) }
    var notice by remember { mutableStateOf<ProbeNotice?>(null) }
    val lastNotice = rememberRetained(notice)
    var typing by remember { mutableStateOf(false) }
    var typedVia by remember { mutableStateOf(deviceSettings.defaultVia) }
    var showingKey by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }
    var choosingAlias by remember { mutableStateOf(false) }

    LaunchedEffect(ssh) { key = withContext(Dispatchers.IO) { runCatching { ssh.key } } }

    suspend fun finishAdd(
        target: String,
        via: RemoteHost.Via,
        probe: RemoteHosts.Probe.Ok,
    ): ProbeNotice {
        val shownTarget = RemoteHosts.displayTarget(target)
        val added = withContext(Dispatchers.IO) { deviceSettings.addRemoteHost(target, via, probe) }
        return added.fold(
            onSuccess = {
                deviceSettings.onRemoteHostAdded(it)
                addedNotice(it.host, via, probe)
            },
            onFailure = { err ->
                ProbeNotice(
                    Strings.setupRemoteAddFailed(shownTarget),
                    err.message ?: Strings.coreNotConnected(),
                )
            },
        )
    }

    fun add(target: String, via: RemoteHost.Via, fromConfig: Boolean) {
        if (probing != null) return
        probing = Probing(target, fromConfig)
        val shownTarget = RemoteHosts.displayTarget(target)
        scope.launch {
            val probe = withContext(Dispatchers.IO) { ssh.probe(target, via) }
            val resultNotice =
                when (probe) {
                    is RemoteHosts.Probe.Failed ->
                        ProbeNotice(Strings.setupRemoteAddFailed(shownTarget), probe.reason)
                    is RemoteHosts.Probe.HostKeyChanged ->
                        ProbeNotice(
                            Strings.setupRemoteAddFailed(shownTarget),
                            Strings.setupRemoteFingerprintMismatch(),
                        )
                    is RemoteHosts.Probe.Ok -> finishAdd(target, via, probe)
                }
            probing = null
            notice = resultNotice
        }
    }

    val directFlow =
        rememberDebianDirectFlow(
            scope = scope,
            allowDebianFallback = true,
            onReady = { ready ->
                probing = Probing(ready.resolvedTarget, fromConfig = true)
                scope.launch {
                    val resultNotice =
                        finishAdd(ready.resolvedTarget, RemoteHost.Via.Direct, ready.probe)
                    probing = null
                    notice = resultNotice
                }
            },
            onFallbackDebian = { alias -> add(alias, RemoteHost.Via.Debian, fromConfig = true) },
            onNotice = { title, message -> notice = ProbeNotice(title, message) },
        )

    val effectiveProbing =
        probing ?: directFlow.activeTarget?.let { Probing(it, fromConfig = true) }

    MiuixPage(
        title = Strings.setupRemoteAddTitle(),
        onBack = onBack,
        dialogs = {
            TypeAddressDialog(
                show = typing,
                debian = debian,
                keyReady = key?.isSuccess == true,
                via = typedVia,
                onViaChange = { typedVia = it },
                draft = draft,
                onDraftChange = { draft = it },
                idle = effectiveProbing == null,
                onConfirm = { target ->
                    typing = false
                    target?.let { add(it, typedVia, fromConfig = false) }
                },
                onDismiss = { typing = false },
            )
            val authorized = key?.getOrNull()?.authorizedKey
            OwnKeyDialog(
                show = showingKey,
                authorized = authorized,
                onCopy = {
                    showingKey = false
                    authorized?.let { clipboard.setText(AnnotatedString(it)) }
                },
                onDismiss = { showingKey = false },
            )
            DebianDirectDialogs(directFlow)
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
                debian = debian,
                adding = effectiveProbing,
                onChooseAlias = { choosingAlias = true },
                onType = {
                    draft = ""
                    typedVia = deviceSettings.defaultVia
                    typing = true
                },
            )
        }
        item(key = "key") {
            OwnKeyGroup(key, onShow = { showingKey = true }, onOpenKeys = onOpenKeys)
        }
    }
    SlideInPage(choosingAlias, onBack = { choosingAlias = false }) {
        SshConfigHostsScreen(
            known = hosts.mapTo(HashSet()) { it.target },
            onPick = { alias ->
                choosingAlias = false
                directFlow.start(alias)
            },
            onBack = { choosingAlias = false },
        )
    }
}

/** 构造添加成功后的提示。 */
private fun addedNotice(
    host: RemoteHost,
    via: RemoteHost.Via,
    probe: RemoteHosts.Probe.Ok,
): ProbeNotice {
    val fingerprint =
        host.fingerprint?.let { "\n" + Strings.setupRemoteFingerprintLine(it) }.orEmpty()
    return ProbeNotice(
        Strings.setupRemoteAdded(host.name),
        probeSummary(probe) +
            " · " +
            via.label +
            fingerprint +
            "\n" +
            Strings.setupRemoteAddedHint(),
    )
}

/** 输入地址加设备：有 Debian 时能选连法；直连要 Zeta 的密钥读得到。 */
@Composable
private fun TypeAddressDialog(
    show: Boolean,
    debian: Boolean,
    keyReady: Boolean,
    via: RemoteHost.Via,
    onViaChange: (RemoteHost.Via) -> Unit,
    draft: String,
    onDraftChange: (String) -> Unit,
    idle: Boolean,
    onConfirm: (String?) -> Unit,
    onDismiss: () -> Unit,
) {
    val target = RemoteHosts.targetFor(draft, via)
    val viaDebian = via == RemoteHost.Via.Debian
    val summary =
        when {
            viaDebian -> Strings.setupRemoteTypeViaDebian(RemoteHosts.DEBIAN_TARGET_HINT)
            keyReady -> Strings.setupRemoteTypeDirect(RemoteHosts.DIRECT_TARGET_HINT)
            else -> Strings.setupRemoteNoKey()
        }
    PageBottomSheet(
        show = show,
        onDismissRequest = onDismiss,
        title = Strings.setupRemoteTypeAddress(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                ButtonBarAction(
                    Strings.setupRemoteConnectAndAdd(),
                    enabled = target != null && idle && (viaDebian || keyReady),
                    role = ButtonRole.Primary,
                    onClick = { onConfirm(target) },
                ),
            )
        },
    ) {
        DialogSummaryText(summary)
        if (debian) {
            SegmentedTabs(
                tabs = Vias.map { it.label },
                selectedIndex = Vias.indexOf(via),
                onSelect = { index -> Vias.getOrNull(index)?.let(onViaChange) },
                modifier = Modifier.fillMaxWidth(),
            )
        }
        DialogTextField(
            value = draft,
            onValueChange = onDraftChange,
            hint = if (viaDebian) Strings.setupRemoteAddressHintAlias() else "user@example.com",
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        )
    }
}

/** 「加设备」一组：从手机 Debian 的 ~/.ssh/config 选（有 Debian 时）、输入地址；正在连的那一行写着在连谁。 */
@Composable
private fun AddHostGroup(
    debian: Boolean,
    adding: Probing?,
    onChooseAlias: () -> Unit,
    onType: () -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupRemoteAddGroup(),
        footer =
            if (debian) Strings.setupRemoteAddFooter() else Strings.setupRemoteAddFooterDirect(),
    ) {
        if (debian) {
            item {
                ArrowPreference(
                    title = Strings.setupRemoteFromConfig(),
                    summary = connecting(adding, fromConfig = true) ?: RemoteHost.Via.Debian.label,
                    enabled = adding == null,
                    onClick = onChooseAlias,
                )
            }
        }
        item {
            ArrowPreference(
                title = Strings.setupRemoteTypeAddress(),
                summary = connecting(adding, fromConfig = false),
                enabled = adding == null,
                onClick = onType,
            )
        }
    }
}

/** 正在从那一行（[fromConfig]：从 ~/.ssh/config 选的，还是输入的）加的设备：「正在连接 …」；不是这一行时是 null。 */
private fun connecting(adding: Probing?, fromConfig: Boolean): String? =
    adding
        ?.takeIf { it.fromConfig == fromConfig }
        ?.let { Strings.setupRemoteConnectingTo(RemoteHosts.displayTarget(it.target)) }

/** 手机 Debian 的 ~/.ssh/config 里能选的主机：读之前是 null，读不到时是原因。 */
@Composable
private fun rememberConfigHosts(reload: Int): Result<List<String>>? {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val usable = deviceSettings.usable(Backends.LOCAL)
    var hosts by remember { mutableStateOf<Result<List<String>>?>(null) }
    LaunchedEffect(usable, reload, bridge) {
        hosts = null
        hosts =
            withContext(Dispatchers.IO) {
                if (!usable) {
                    Result.failure(
                        IllegalStateException(
                            deviceSettings.unavailable(Backends.LOCAL)
                                ?: Strings.setupRemoteDebianNotReady(),
                        ),
                    )
                } else {
                    bridge?.sessions?.configHosts()
                        ?: Result.failure(IllegalStateException(Strings.sshNoResponse()))
                }
            }
    }
    return hosts
}

/** 从手机 Debian 的 ~/.ssh/config 里选一台（经 Debian 的 OpenSSH 连）：Host 行里的具体主机，[known] 里已经加过的不列。 */
@Composable
private fun SshConfigHostsScreen(
    known: Set<String>,
    onPick: (String) -> Unit,
    onBack: () -> Unit,
) {
    var reload by remember { mutableIntStateOf(0) }
    val read = rememberConfigHosts(reload)
    MiuixPage(title = Strings.setupRemoteFromConfig(), onBack = onBack) {
        item(key = "aliases") {
            val choices = read?.getOrNull()?.filter { it !in known && it != "localhost" }
            PreferenceGroup(footer = Strings.setupRemoteConfigFooter()) {
                when {
                    read == null ->
                        item {
                            LoadingRow(Strings.setupRemoteConfigReading())
                        }
                    choices == null ->
                        item {
                            ErrorRow(
                                Strings.setupRemoteConfigUnreadable(),
                                summary = read.exceptionOrNull()?.message,
                                onRetry = { reload++ },
                            )
                        }
                    choices.isEmpty() ->
                        item {
                            EmptyRow(Strings.setupRemoteConfigEmpty())
                        }
                    else ->
                        choices.forEach { alias ->
                            item { ArrowPreference(title = alias, onClick = { onPick(alias) }) }
                        }
                }
            }
        }
    }
}

fun probeSummary(probe: RemoteHosts.Probe.Ok): String =
    RemoteHosts.probeSummary(probe.claude, probe.agy, probe.system, probe.codex)

/**
 * 设置 › 一台远程主机：上面是 [claude]（这台上新对话的默认值、Claude Code 自己的配置，见
 * [com.dzshzx.zeta.ui.settings.HostSettingsScreen]）， 下面是连接：「连接」开关（关掉时 Zeta
 * 不连它，[DeviceSettingsStore.setConnected]），自定义设备名、地址、 连接方式（能改：先按新的连法连一次，连上了才改）、默认工作目录，
 * 重新检查连接（直连的主机指纹变了可以改认新的），删掉。
 */
@Composable
fun RemoteHostScreen(
    id: String,
    onBack: () -> Unit,
    claude: LazyListScope.() -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    val ssh = LocalSsh.current
    val scope = rememberCoroutineScope()
    val host = deviceSettings.remoteHost(id)
    val shown = rememberRetained(host) ?: return
    var renaming by remember { mutableStateOf(false) }
    var cwdEditing by remember { mutableStateOf(false) }
    var cwdOpenKey by remember { mutableStateOf(0) }
    var removing by remember { mutableStateOf(false) }
    var disconnecting by remember { mutableStateOf(false) }
    var checking by remember { mutableStateOf(false) }
    var check by remember { mutableStateOf<String?>(null) }
    // 正在试着改成的连法
    var switching by remember { mutableStateOf<RemoteHost.Via?>(null) }
    var notice by remember { mutableStateOf<ProbeNotice?>(null) }
    val lastNotice = rememberRetained(notice)
    // 直连时对方现在的主机公钥（和记下的不一样），等用户决定认不认
    var changedKey by remember { mutableStateOf<String?>(null) }
    val lastChangedKey = rememberRetained(changedKey)
    // 删掉以后退场动画期间 host 已经是 null：用最后一份画
    LaunchedEffect(host) { if (host == null) onBack() }

    val directFlow =
        rememberDebianDirectFlow(
            scope = scope,
            allowDebianFallback = false,
            onReady = { ready ->
                switching = RemoteHost.Via.Direct
                scope.launch {
                    val resultNotice =
                        applyViaSwitch(
                            deviceSettings = deviceSettings,
                            conversations = conversations,
                            id = id,
                            via = RemoteHost.Via.Direct,
                            target = ready.resolvedTarget,
                            probe = ready.probe,
                        )
                    switching = null
                    notice = resultNotice
                }
            },
            onNotice = { title, message -> notice = ProbeNotice(title, message) },
        )

    fun switchTo(via: RemoteHost.Via) =
        launchViaSwitch(
            deviceSettings = deviceSettings,
            conversations = conversations,
            ssh = ssh,
            scope = scope,
            id = id,
            shown = shown,
            via = via,
            directFlow = directFlow,
            onSwitching = { switching = it },
            onNotice = { notice = it },
        )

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
                notice = notice,
                lastNotice = lastNotice,
                directFlow = directFlow,
                onDismissRename = { renaming = false },
                onTrustChangedKey = ::trustChangedKey,
                onDismissChangedKey = { changedKey = null },
                onDismissDisconnect = { disconnecting = false },
                onRemove = {
                    removing = false
                    deviceSettings.removeRemoteHost(id)
                },
                onDismissRemove = { removing = false },
                onDismissNotice = { notice = null },
            )
        },
    ) {
        claude()
        val activeSwitching = switching ?: if (directFlow.busy) RemoteHost.Via.Direct else null
        item(key = "host") {
            ConnectionGroup(
                host = shown,
                switching = activeSwitching,
                checking = checking,
                onConnect = { on ->
                    connectOrAsk(deviceSettings, conversations, id, on) { disconnecting = true }
                },
                onRename = { renaming = true },
                onSwitch = ::switchTo,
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
                switching = activeSwitching != null,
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

/** 「连接」开关拨了：打开、或那台上没有对话在进行时直接照做；有对话在进行时先 [ask] 确认再断开。 */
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
    notice: ProbeNotice?,
    lastNotice: ProbeNotice?,
    directFlow: DebianDirectFlow,
    onDismissRename: () -> Unit,
    onTrustChangedKey: () -> Unit,
    onDismissChangedKey: () -> Unit,
    onDismissDisconnect: () -> Unit,
    onRemove: () -> Unit,
    onDismissRemove: () -> Unit,
    onDismissNotice: () -> Unit,
) {
    DeviceNameDialog(id, show = renaming, onDismiss = onDismissRename)
    ConfirmDialog(
        show = changedKey != null,
        title = Strings.setupRemoteFingerprintChanged(),
        summary =
            Strings.setupRemoteFingerprintChangedSummary(
                "${shown.fingerprint}",
                "${lastChangedKey?.let(RemoteHosts::fingerprint)}",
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
    DebianDirectDialogs(directFlow)
    NoticeDialog(
        show = notice != null,
        title = lastNotice?.title,
        summary = lastNotice?.message,
        onDismissRequest = onDismissNotice,
    )
}

/** 断开有对话在进行的主机前的确认：它们在那边接着跑。 */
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

/** 发起连接方式切换：经 Debian 转直连走统一 Debian 配置迁移流程，其余先按目标连法探测再改。 */
private fun launchViaSwitch(
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    ssh: SshBridge,
    scope: CoroutineScope,
    id: String,
    shown: RemoteHost,
    via: RemoteHost.Via,
    directFlow: DebianDirectFlow,
    onSwitching: (RemoteHost.Via?) -> Unit,
    onNotice: (ProbeNotice) -> Unit,
) {
    if (via == RemoteHost.Via.Direct && shown.via == RemoteHost.Via.Debian) {
        val refused = switchToDirectFromDebianRefusal(deviceSettings, conversations, id)
        if (refused != null) {
            onNotice(ProbeNotice(Strings.setupRemoteSwitchFailed(via.label), refused))
        } else {
            directFlow.start(shown.target)
        }
        return
    }
    val target = RemoteHosts.targetFor(shown.target, via)
    val refused = switchRefusal(deviceSettings, conversations, id, shown.target, target, via)
    if (refused != null || target == null) {
        onNotice(ProbeNotice(Strings.setupRemoteSwitchFailed(via.label), refused.orEmpty()))
        return
    }
    onSwitching(via)
    scope.launch {
        val probe = withContext(Dispatchers.IO) { ssh.probe(target, via) }
        val resultNotice =
            when (probe) {
                is RemoteHosts.Probe.Ok ->
                    applyViaSwitch(deviceSettings, conversations, id, via, target, probe)
                is RemoteHosts.Probe.Failed ->
                    ProbeNotice(
                        Strings.setupRemoteSwitchFailed(via.label),
                        Strings.setupRemoteSwitchUnreachable(probe.reason),
                    )
                is RemoteHosts.Probe.HostKeyChanged ->
                    ProbeNotice(
                        Strings.setupRemoteSwitchFailed(via.label),
                        Strings.setupRemoteFingerprintMismatch(),
                    )
            }
        onSwitching(null)
        onNotice(resultNotice)
    }
}

/** 经 Debian 的主机切直连前检查：Debian 需就绪（读配置和私钥）且该主机没有进行中的对话。 */
private fun switchToDirectFromDebianRefusal(
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    id: String,
): String? =
    when {
        !deviceSettings.usable(Backends.LOCAL) ->
            deviceSettings.unavailable(Backends.LOCAL) ?: Strings.setupRemoteDebianNotReady()
        conversations.hostWorking(id) -> Strings.setupRemoteBusy()
        else -> null
    }

/** 改连法前先看能不能改：别名不能直连，Debian 要就绪，有对话在进行时不改。能改时为 null。 */
private fun switchRefusal(
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    id: String,
    current: String,
    target: String?,
    via: RemoteHost.Via,
): String? =
    when {
        target == null -> Strings.setupRemoteAliasNoDirect(current)
        via == RemoteHost.Via.Debian && !deviceSettings.usable(Backends.LOCAL) ->
            deviceSettings.unavailable(Backends.LOCAL) ?: Strings.setupRemoteDebianNotReady()
        conversations.hostWorking(id) -> Strings.setupRemoteBusy()
        else -> null
    }

/** 探测成功后向中枢写回连法切换并更新本地状态，返回给用户看的结果。 */
private suspend fun applyViaSwitch(
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    id: String,
    via: RemoteHost.Via,
    target: String,
    probe: RemoteHosts.Probe.Ok,
): ProbeNotice {
    if (conversations.hostWorking(id)) {
        return ProbeNotice(Strings.setupRemoteSwitchFailed(via.label), Strings.setupRemoteBusy())
    }
    val saved =
        withContext(Dispatchers.IO) {
            deviceSettings.changeViaRemote(id, via, target, probe.hostKey, probe.matchedKey)
        }
    if (saved.isFailure) {
        return ProbeNotice(
            Strings.setupRemoteSwitchFailed(via.label),
            saved.exceptionOrNull()?.message ?: Strings.setupRemoteBusy(),
        )
    }
    deviceSettings.applyViaChanged(id, via, target, probe.hostKey, probe.matchedKey)
    return ProbeNotice(
        Strings.setupRemoteSwitched(via.label),
        probeSummary(probe) +
            probe.hostKey
                ?.let(RemoteHosts::fingerprint)
                ?.let { "\n" + Strings.setupRemoteFingerprintLine(it) }
                .orEmpty() +
            "\n" +
            Strings.setupRemoteSwitchedIdle(),
    )
}

/** 「检查连接」一组；上次检查的结果写在下面。 */
@Composable
private fun CheckGroup(check: String?, checking: Boolean, switching: Boolean, onCheck: () -> Unit) {
    PreferenceGroup(footer = check) {
        item {
            BasicComponent(
                title =
                    if (checking) Strings.setupRemoteConnecting() else Strings.setupRemoteCheck(),
                enabled = !checking && !switching,
                onClick = onCheck,
            )
        }
    }
}

/** 「连接方式」下拉：经手机 Debian 或 Zeta 直连；[switching] 是正在试着改成的。 */
@Composable
private fun ViaChoice(
    host: RemoteHost,
    switching: RemoteHost.Via?,
    enabled: Boolean,
    onSwitch: (RemoteHost.Via) -> Unit,
) {
    DropdownPreference(
        title = Strings.setupRemoteVia(),
        summary = switching?.let { Strings.setupRemoteSwitching(it.label) },
        items = Vias.map { it.label },
        selectedIndex = Vias.indexOf(host.via),
        enabled = enabled,
        onSelectedIndexChange = { index ->
            Vias.getOrNull(index)?.takeIf { it != host.via }?.let(onSwitch)
        },
    )
}

/** 直连设备的「登录密钥」下拉：自动 / Zeta 的密钥 / 各已导入密钥。 */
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
        summary = if (selectedInvalid) Strings.sshImportedKeyInvalid() else null,
        items = labels,
        selectedIndex = values.indexOf(current),
        enabled = enabled,
        onSelectedIndexChange = { index ->
            if (index in values.indices) onSelect(values[index])
        },
    )
}

/** 主机页的「连接」一组：「连接」开关、自定义设备名、地址、连接方式、登录密钥、主机指纹、家目录、默认工作目录。 */
@Composable
private fun ConnectionGroup(
    host: RemoteHost,
    switching: RemoteHost.Via?,
    checking: Boolean,
    onConnect: (Boolean) -> Unit,
    onRename: () -> Unit,
    onSwitch: (RemoteHost.Via) -> Unit,
    onEditCwd: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val ssh = LocalSsh.current
    val imported = ssh.keyStore.entries
    PreferenceGroup(title = Strings.setupRemoteConnectionGroup()) {
        item {
            SwitchPreference(
                title = Strings.setupRemoteConnect(),
                summary =
                    if (host.connected) Strings.setupRemoteConnectOn() else RemoteHosts.OFF_NOTE,
                checked = host.connected,
                onCheckedChange = onConnect,
            )
        }
        item { DeviceNameRow(host.id) { onRename() } }
        item {
            ValueRow(Strings.setupRemoteAddress(), RemoteHosts.displayTarget(host.target))
        }
        item { ViaChoice(host, switching, enabled = switching == null && !checking, onSwitch) }
        if (host.via == RemoteHost.Via.Direct) {
            item {
                LoginKeyChoice(
                    host = host,
                    imported = imported,
                    store = ssh.keyStore,
                    enabled = switching == null && !checking,
                    onSelect = { deviceSettings.setHostKey(host.id, it) },
                )
            }
        }
        host.fingerprint?.let { fingerprint ->
            item {
                BasicComponent(
                    title = Strings.setupRemoteFingerprint(),
                    summary = shortFingerprint(fingerprint),
                )
            }
        }
        // 和上面的地址一样是只读的值，放在右侧（太长时省略）；默认工作目录点进去能改，路径放在说明里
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
