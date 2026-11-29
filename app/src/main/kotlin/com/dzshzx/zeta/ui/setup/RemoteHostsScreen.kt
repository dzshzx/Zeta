package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.CwdProblem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ssh.ImportedKey
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.settings.DangerRow
import com.dzshzx.zeta.ui.settings.DeviceNameDialog
import com.dzshzx.zeta.ui.settings.DeviceNameRow
import com.dzshzx.zeta.ui.settings.ValueRow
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
 * [ConversationHub.defaultVia]）。加之前先连一次，查家目录、claude、系统和 CPU。加好的主机列在设置首页，
 * 点进去是它的主机页（[RemoteHostScreen]）。
 */
@Composable
fun RemoteHostsScreen(
    hub: ConversationHub,
    onBack: () -> Unit,
    onOpenKeys: (() -> Unit)? = null,
) {
    val scope = rememberCoroutineScope()
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    val hosts = hub.settings.remoteHosts
    val debian = hub.usable(Backends.LOCAL)
    // Zeta 的密钥：第一次打开时从 Keystore 取（没有就生成），取不到时是原因
    var key by remember { mutableStateOf<Result<SshKey>?>(null) }
    var probing by remember { mutableStateOf<Probing?>(null) }
    var notice by remember { mutableStateOf<ProbeNotice?>(null) }
    val lastNotice = rememberRetained(notice)
    var typing by remember { mutableStateOf(false) }
    var typedVia by remember { mutableStateOf(hub.defaultVia) }
    var showingKey by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }
    var choosingAlias by remember { mutableStateOf(false) }

    LaunchedEffect(Unit) {
        key =
            withContext(Dispatchers.IO) {
                runCatching { hub.ssh.key }
            }
    }

    fun add(target: String, via: RemoteHost.Via, fromConfig: Boolean) {
        if (probing != null) return
        probing = Probing(target, fromConfig)
        val shownTarget = RemoteHosts.displayTarget(target)
        scope.launch {
            val probe = withContext(Dispatchers.IO) { hub.probeRemote(target, via) }
            probing = null
            notice =
                when (probe) {
                    is RemoteHosts.Probe.Failed ->
                        ProbeNotice(Strings.setupRemoteAddFailed(shownTarget), probe.reason)
                    is RemoteHosts.Probe.HostKeyChanged ->
                        ProbeNotice(
                            Strings.setupRemoteAddFailed(shownTarget),
                            Strings.setupRemoteFingerprintMismatch(),
                        )
                    is RemoteHosts.Probe.Ok -> addProbedHost(hub, target, via, probe)
                }
        }
    }

    val directFlow =
        rememberDebianDirectFlow(
            hub = hub,
            scope = scope,
            allowDebianFallback = true,
            onReady = { ready ->
                notice =
                    addProbedHost(
                        hub,
                        ready.resolvedTarget,
                        RemoteHost.Via.Direct,
                        ready.probe,
                    )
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
            ConfirmDialog(
                show = showingKey,
                title = Strings.setupRemotePublicKey(),
                summary = authorized,
                confirmText = Strings.setupRemoteCopy(),
                onConfirm = {
                    showingKey = false
                    authorized?.let { clipboard.setText(AnnotatedString(it)) }
                },
                onDismissRequest = { showingKey = false },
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
                    typedVia = hub.defaultVia
                    typing = true
                },
            )
        }
        item(key = "key") {
            KeyGroup(key, onShow = { showingKey = true }, onOpenKeys = onOpenKeys)
        }
    }
    SlideInPage(choosingAlias, onBack = { choosingAlias = false }) {
        SshConfigHostsScreen(
            hub = hub,
            known = hosts.mapTo(HashSet()) { it.target },
            onPick = { alias ->
                choosingAlias = false
                directFlow.start(alias)
            },
            onBack = { choosingAlias = false },
        )
    }
}

/** 连上了：记下这台主机；当前对话的主机用不了时（手机本机没配好），直接用上加的这台。 */
fun applyProbedHost(
    hub: ConversationHub,
    target: String,
    via: RemoteHost.Via,
    probe: RemoteHosts.Probe.Ok,
): RemoteHost {
    val host =
        RemoteHost(
            Backends.newId(),
            null,
            target,
            probe.home,
            probe.home,
            via,
            probe.hostKey,
            probe.hostname,
            key = probe.matchedKey.takeIf { via == RemoteHost.Via.Direct },
        )
    hub.updateRemoteHosts(hub.settings.remoteHosts + host)
    if (probe.claude.isEmpty() && probe.agy.isNotEmpty()) {
        hub.settings.setDefaultHarness(host.id, Harnesses.AGY)
        if (hub.current.backend == host.id) hub.renewBlank()
    }
    if (!hub.usable(hub.current.backend)) hub.selectBackend(host.id)
    return host
}

/** 连上了：记下这台主机，返回给用户看的结果。 */
private fun addProbedHost(
    hub: ConversationHub,
    target: String,
    via: RemoteHost.Via,
    probe: RemoteHosts.Probe.Ok,
): ProbeNotice {
    val host = applyProbedHost(hub, target, via, probe)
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
    ConfirmDialog(
        show = show,
        title = Strings.setupRemoteTypeAddress(),
        summary =
            when {
                viaDebian -> Strings.setupRemoteTypeViaDebian(RemoteHosts.DEBIAN_TARGET_HINT)
                keyReady -> Strings.setupRemoteTypeDirect(RemoteHosts.DIRECT_TARGET_HINT)
                else -> Strings.setupRemoteNoKey()
            },
        confirmText = Strings.setupRemoteConnectAndAdd(),
        confirmEnabled = target != null && idle && (viaDebian || keyReady),
        onConfirm = { onConfirm(target) },
        onDismissRequest = onDismiss,
    ) {
        Column(
            verticalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier.fillMaxWidth(),
        ) {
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
            if (debian) Strings.setupRemoteAddFooterVia() else Strings.setupRemoteAddFooterDirect(),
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

/** 「Zeta 直连用的密钥」一组：公钥的指纹，点开看整行、复制；另可进入独立 SSH 密钥管理页。 */
@Composable
private fun KeyGroup(
    key: Result<SshKey>?,
    onShow: () -> Unit,
    onOpenKeys: (() -> Unit)? = null,
) {
    PreferenceGroup(
        title = Strings.setupRemoteKeyGroup(),
        footer = Strings.setupRemoteKeyFooter(),
    ) {
        item {
            BasicComponent(
                title = Strings.setupRemotePublicKey(),
                summary =
                    when {
                        key == null -> Strings.setupRemoteReading()
                        key.isFailure ->
                            Strings.setupRemoteKeyError(
                                key.exceptionOrNull()?.message.orEmpty().take(120),
                            )
                        else -> SshKey.ALGORITHM + " · " + key.getOrNull()?.fingerprint
                    },
                enabled = key?.isSuccess == true,
                onClick = onShow,
            )
        }
        if (onOpenKeys != null) {
            item { ArrowPreference(title = Strings.sshKeyManage(), onClick = onOpenKeys) }
        }
    }
}

/** 手机 Debian 的 ~/.ssh/config 里能选的主机：读之前是 null，读不到时是原因。 */
@Composable
private fun rememberConfigHosts(hub: ConversationHub): Result<List<String>>? {
    val local = hub.shell(Backends.LOCAL)?.takeIf { hub.usable(Backends.LOCAL) }
    var hosts by remember { mutableStateOf<Result<List<String>>?>(null) }
    LaunchedEffect(local != null) {
        hosts =
            withContext(Dispatchers.IO) {
                if (local == null)
                    Result.failure(
                        IllegalStateException(
                            hub.unavailable(Backends.LOCAL) ?: Strings.setupRemoteDebianNotReady(),
                        ),
                    )
                else runCatching { RemoteHosts.readAliases(local) }
            }
    }
    return hosts
}

/** 从手机 Debian 的 ~/.ssh/config 里选一台（经 Debian 的 OpenSSH 连）：Host 行里的具体主机，[known] 里已经加过的不列。 */
@Composable
private fun SshConfigHostsScreen(
    hub: ConversationHub,
    known: Set<String>,
    onPick: (String) -> Unit,
    onBack: () -> Unit,
) {
    val read = rememberConfigHosts(hub)
    MiuixPage(title = Strings.setupRemoteFromConfig(), onBack = onBack) {
        item(key = "aliases") {
            val choices = read?.getOrNull()?.filter { it !in known && it != "localhost" }
            PreferenceGroup(footer = Strings.setupRemoteConfigFooter()) {
                when {
                    read == null ->
                        item {
                            BasicComponent(
                                title = Strings.setupRemoteConfigReading(),
                                enabled = false,
                            )
                        }
                    choices == null ->
                        item {
                            BasicComponent(
                                title = Strings.setupRemoteConfigUnreadable(),
                                summary = read.exceptionOrNull()?.message,
                                enabled = false,
                            )
                        }
                    choices.isEmpty() ->
                        item {
                            BasicComponent(
                                title = Strings.setupRemoteConfigEmpty(),
                                enabled = false,
                            )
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
    listOfNotNull(
            probe.claude.takeIf { it.isNotBlank() }?.let { "Claude Code $it" },
            probe.agy.takeIf { it.isNotBlank() }?.let { "Antigravity $it" },
            probe.system.takeIf { it.isNotBlank() },
        )
        .joinToString(" · ")

/**
 * 设置 › 一台远程主机：上面是 [claude]（这台上新对话的默认值、Claude Code 自己的配置，见
 * [com.dzshzx.zeta.ui.settings.HostSettingsScreen]）， 下面是连接：「连接」开关（关掉时 Zeta
 * 不连它，[ConversationHub.setConnected]），自定义设备名、地址、 连接方式（能改：先按新的连法连一次，连上了才改）、默认工作目录，
 * 重新检查连接（直连的主机指纹变了可以改认新的），删掉。
 */
@Composable
fun RemoteHostScreen(
    hub: ConversationHub,
    id: String,
    onBack: () -> Unit,
    claude: LazyListScope.() -> Unit,
) {
    val scope = rememberCoroutineScope()
    val host = hub.settings.remoteHosts.firstOrNull { it.id == id }
    val shown = rememberRetained(host) ?: return
    var renaming by remember { mutableStateOf(false) }
    var cwdEditing by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }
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

    fun save(change: (RemoteHost) -> RemoteHost) {
        hub.updateRemoteHosts(hub.settings.remoteHosts.replacing(id, change))
    }

    val directFlow =
        rememberDebianDirectFlow(
            hub = hub,
            scope = scope,
            allowDebianFallback = false,
            onReady = { ready ->
                notice =
                    switchNotice(
                        hub,
                        id,
                        RemoteHost.Via.Direct,
                        ready.resolvedTarget,
                        ready.probe,
                    )
            },
            onNotice = { title, message -> notice = ProbeNotice(title, message) },
        )

    fun switchTo(via: RemoteHost.Via) =
        launchViaSwitch(
            hub = hub,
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
            val probe =
                withContext(Dispatchers.IO) {
                    hub.probeRemote(shown.target, shown.via, shown.hostKey, key = shown.key)
                }
            checking = false
            check =
                checkMessage(
                    probe,
                    shown,
                    onKeyChanged = { changedKey = it },
                    onRefresh = { ok -> save { it.refreshedBy(ok) } },
                )
        }
    }

    fun trustChangedKey() {
        val fresh = changedKey
        changedKey = null
        if (fresh != null) {
            save { it.copy(hostKey = fresh) }
            check = Strings.setupRemoteTrusted()
        }
    }

    val cwd = AttachedPaths.normalize(draft, shown.home)
    MiuixPage(
        title = shown.name,
        onBack = onBack,
        dialogs = {
            RemoteHostDialogs(
                hub = hub,
                scope = scope,
                id = id,
                shown = shown,
                renaming = renaming,
                cwdEditing = cwdEditing,
                draft = draft,
                cwd = cwd,
                changedKey = changedKey,
                lastChangedKey = lastChangedKey,
                disconnecting = disconnecting,
                removing = removing,
                notice = notice,
                lastNotice = lastNotice,
                directFlow = directFlow,
                onDismissRename = { renaming = false },
                onDraftChange = { draft = it },
                onDismissCwd = { cwdEditing = false },
                onSaveCwd = { path ->
                    cwdEditing = false
                    save { it.copy(defaultCwd = path) }
                },
                onTrustChangedKey = ::trustChangedKey,
                onDismissChangedKey = { changedKey = null },
                onDismissDisconnect = { disconnecting = false },
                onRemove = {
                    removing = false
                    hub.updateRemoteHosts(hub.settings.remoteHosts.filter { it.id != id })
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
                hub = hub,
                host = shown,
                switching = activeSwitching,
                checking = checking,
                onConnect = { on -> connectOrAsk(hub, id, on) { disconnecting = true } },
                onRename = { renaming = true },
                onSwitch = ::switchTo,
                onEditCwd = {
                    draft = shown.defaultCwd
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
}

/** 「连接」开关拨了：打开、或那台上没有对话在进行时直接照做；有对话在进行时先 [ask] 确认再断开。 */
private fun connectOrAsk(hub: ConversationHub, id: String, on: Boolean, ask: () -> Unit) {
    if (!on && hub.hostWorking(id)) ask() else hub.setConnected(id, on)
}

@Composable
private fun RemoteHostDialogs(
    hub: ConversationHub,
    scope: kotlinx.coroutines.CoroutineScope,
    id: String,
    shown: RemoteHost,
    renaming: Boolean,
    cwdEditing: Boolean,
    draft: String,
    cwd: String?,
    changedKey: String?,
    lastChangedKey: String?,
    disconnecting: Boolean,
    removing: Boolean,
    notice: ProbeNotice?,
    lastNotice: ProbeNotice?,
    directFlow: DebianDirectFlow,
    onDismissRename: () -> Unit,
    onDraftChange: (String) -> Unit,
    onDismissCwd: () -> Unit,
    onSaveCwd: (String) -> Unit,
    onTrustChangedKey: () -> Unit,
    onDismissChangedKey: () -> Unit,
    onDismissDisconnect: () -> Unit,
    onRemove: () -> Unit,
    onDismissRemove: () -> Unit,
    onDismissNotice: () -> Unit,
) {
    DeviceNameDialog(hub, id, show = renaming, onDismiss = onDismissRename)
    TextInputDialog(
        show = cwdEditing,
        title = Strings.setupDefaultCwd(),
        summary = Strings.setupRemoteCwdSummary(shown.home),
        value = draft,
        onValueChange = onDraftChange,
        label = shown.home,
        confirmText = Strings.setupOk(),
        confirmEnabled = cwd != null,
        onConfirm = {
            cwd?.let { path ->
                scope.launch {
                    val problem = withContext(Dispatchers.IO) { CwdProblem.check(hub, id, path) }
                    if (problem == null) onSaveCwd(path)
                    else hub.platform.toast(problem, long = true)
                }
            }
        },
        onDismissRequest = onDismissCwd,
    )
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
    DisconnectDialog(hub, shown, show = disconnecting, onDismiss = onDismissDisconnect)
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
    hub: ConversationHub,
    host: RemoteHost,
    show: Boolean,
    onDismiss: () -> Unit,
) {
    ConfirmDialog(
        show = show,
        title = Strings.setupRemoteDisconnectTitle(host.name),
        summary = Strings.setupRemoteDisconnectBusy(),
        confirmText = Strings.setupRemoteDisconnect(),
        onConfirm = {
            onDismiss()
            hub.setConnected(host.id, false)
        },
        onDismissRequest = onDismiss,
    )
}

/** 发起连接方式切换：经 Debian 转直连走统一 Debian 配置迁移流程，其余先按目标连法探测再改。 */
private fun launchViaSwitch(
    hub: ConversationHub,
    scope: kotlinx.coroutines.CoroutineScope,
    id: String,
    shown: RemoteHost,
    via: RemoteHost.Via,
    directFlow: DebianDirectFlow,
    onSwitching: (RemoteHost.Via?) -> Unit,
    onNotice: (ProbeNotice) -> Unit,
) {
    if (via == RemoteHost.Via.Direct && shown.via == RemoteHost.Via.Debian) {
        val refused = switchToDirectFromDebianRefusal(hub, id)
        if (refused != null) {
            onNotice(ProbeNotice(Strings.setupRemoteSwitchFailed(via.label), refused))
        } else {
            directFlow.start(shown.target)
        }
        return
    }
    val target = RemoteHosts.targetFor(shown.target, via)
    val refused = switchRefusal(hub, id, shown.target, target, via)
    if (refused != null || target == null) {
        onNotice(ProbeNotice(Strings.setupRemoteSwitchFailed(via.label), refused.orEmpty()))
        return
    }
    onSwitching(via)
    scope.launch {
        val probe = withContext(Dispatchers.IO) { hub.probeRemote(target, via) }
        onSwitching(null)
        onNotice(switchNotice(hub, id, via, target, probe))
    }
}

/** 经 Debian 的主机切直连前检查：Debian 需就绪（读配置和私钥）且该主机没有进行中的对话。 */
private fun switchToDirectFromDebianRefusal(hub: ConversationHub, id: String): String? =
    when {
        !hub.usable(Backends.LOCAL) ->
            hub.unavailable(Backends.LOCAL) ?: Strings.setupRemoteDebianNotReady()
        hub.hostWorking(id) -> Strings.setupRemoteBusy()
        else -> null
    }

/** 改连法前先看能不能改：别名不能直连，Debian 要就绪，有对话在进行时不改。能改时为 null。 */
private fun switchRefusal(
    hub: ConversationHub,
    id: String,
    current: String,
    target: String?,
    via: RemoteHost.Via,
): String? =
    when {
        target == null -> Strings.setupRemoteAliasNoDirect(current)
        via == RemoteHost.Via.Debian && !hub.usable(Backends.LOCAL) ->
            hub.unavailable(Backends.LOCAL) ?: Strings.setupRemoteDebianNotReady()
        hub.hostWorking(id) -> Strings.setupRemoteBusy()
        else -> null
    }

/** 按新连法连过以后：连上了就改（这时又有对话在进行则不改），给用户看结果。 */
private fun switchNotice(
    hub: ConversationHub,
    id: String,
    via: RemoteHost.Via,
    target: String,
    probe: RemoteHosts.Probe,
): ProbeNotice =
    when (probe) {
        is RemoteHosts.Probe.Ok ->
            if (hub.changeVia(id, via, target, probe.hostKey, probe.matchedKey)) {
                ProbeNotice(
                    Strings.setupRemoteSwitched(via.label),
                    probeSummary(probe) +
                        probe.hostKey
                            ?.let(RemoteHosts::fingerprint)
                            ?.let { "\n" + Strings.setupRemoteFingerprintLine(it) }
                            .orEmpty() +
                        "\n" +
                        Strings.setupRemoteSwitchedIdle(),
                )
            } else {
                ProbeNotice(Strings.setupRemoteSwitchFailed(via.label), Strings.setupRemoteBusy())
            }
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

private fun List<RemoteHost>.replacing(id: String, change: (RemoteHost) -> RemoteHost) = map {
    if (it.id == id) change(it) else it
}

/** 检查连接的结果，显示在那一组下面。指纹变了交给 [onKeyChanged] 等用户决定；连上了而家目录或主机名变了交给 [onRefresh] 跟着改。 */
private fun checkMessage(
    probe: RemoteHosts.Probe,
    host: RemoteHost,
    onKeyChanged: (String) -> Unit,
    onRefresh: (RemoteHosts.Probe.Ok) -> Unit,
): String =
    when (probe) {
        is RemoteHosts.Probe.Failed -> Strings.setupRemoteCheckFailed(probe.reason)
        is RemoteHosts.Probe.HostKeyChanged -> {
            onKeyChanged(probe.hostKey)
            Strings.setupRemoteCheckFingerprint()
        }
        is RemoteHosts.Probe.Ok -> {
            // 家目录变了（换了用户）就跟着改，默认工作目录还在原来家目录下的一起换；主机名变了（改过名、重装过）也跟着改；自动模式试通密钥也一并记下
            val keyLearned =
                host.via == RemoteHost.Via.Direct &&
                    host.key.isNullOrEmpty() &&
                    !probe.matchedKey.isNullOrEmpty()
            if (probe.home != host.home || probe.hostname != host.hostname || keyLearned) {
                onRefresh(probe)
            }
            Strings.setupRemoteCheckOk(probeSummary(probe))
        }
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

/** 检查连接时发现家目录、主机名变了或自动试通了登录密钥：跟着改，默认工作目录原来是家目录的一起换。 */
private fun RemoteHost.refreshedBy(probe: RemoteHosts.Probe.Ok): RemoteHost =
    copy(
        home = probe.home,
        defaultCwd = if (defaultCwd == home) probe.home else defaultCwd,
        hostname = probe.hostname ?: hostname,
        key = if (via == RemoteHost.Via.Direct && key.isNullOrEmpty()) probe.matchedKey else key,
    )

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
    val selectedIndex = values.indexOf(current).coerceAtLeast(0)
    DropdownPreference(
        title = Strings.sshKeyLoginKey(),
        summary = if (selectedInvalid) Strings.sshImportedKeyInvalid() else null,
        items = labels,
        selectedIndex = selectedIndex,
        enabled = enabled,
        onSelectedIndexChange = { index ->
            if (index in values.indices) onSelect(values[index])
        },
    )
}

/** 主机页的「连接」一组：「连接」开关、自定义设备名、地址、连接方式、登录密钥、主机指纹、家目录、默认工作目录。 */
@Composable
private fun ConnectionGroup(
    hub: ConversationHub,
    host: RemoteHost,
    switching: RemoteHost.Via?,
    checking: Boolean,
    onConnect: (Boolean) -> Unit,
    onRename: () -> Unit,
    onSwitch: (RemoteHost.Via) -> Unit,
    onEditCwd: () -> Unit,
) {
    val imported = hub.ssh.keyStore.entries
    PreferenceGroup(title = Strings.setupRemoteConnectionGroup()) {
        item {
            SwitchPreference(
                title = Strings.setupRemoteConnect(),
                summary =
                    if (host.connected) Strings.setupRemoteConnectOn()
                    else Strings.setupRemoteConnectOff(RemoteHosts.OFF_NOTE),
                checked = host.connected,
                onCheckedChange = onConnect,
            )
        }
        item { DeviceNameRow(hub, host.id) { onRename() } }
        item {
            ValueRow(Strings.setupRemoteAddress(), RemoteHosts.displayTarget(host.target))
        }
        item { ViaChoice(host, switching, enabled = switching == null && !checking, onSwitch) }
        if (host.via == RemoteHost.Via.Direct) {
            item {
                LoginKeyChoice(
                    host = host,
                    imported = imported,
                    store = hub.ssh.keyStore,
                    enabled = switching == null && !checking,
                    onSelect = { hub.setHostKey(host.id, it) },
                )
            }
        }
        host.fingerprint?.let { fingerprint ->
            item { BasicComponent(title = Strings.setupRemoteFingerprint(), summary = fingerprint) }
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
