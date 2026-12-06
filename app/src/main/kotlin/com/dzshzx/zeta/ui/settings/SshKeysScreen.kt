package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.ssh.DebianSshKeys
import com.dzshzx.zeta.core.ssh.ImportedKey
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSsh
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.rememberRetained
import java.io.ByteArrayOutputStream
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

/** 等待输入私钥口令的待导入内容（仅驻留内存，不持久化）。 */
internal class PendingKeyImport(val name: String, val rawText: String)

/** 管理导入私钥过程中的异步读取、口令重试与落盘状态。 */
internal class SshKeyImportController(
    private val scope: CoroutineScope,
    private val readUri: suspend (Uri) -> Result<Pair<String, String>>,
    private val readDebian: suspend (String) -> Result<String>,
    private val parseKey: (rawText: String, passphrase: String) -> KeyParseResult,
    private val saveKey: (name: String, parsed: KeyParseResult.Ok) -> ImportedKey,
    private val onImported: (ImportedKey) -> Unit,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) {
    constructor(
        context: Context,
        platform: PlatformCoordinator,
        ssh: SshBridge,
        scope: CoroutineScope,
    ) : this(
        scope = scope,
        readUri = { uri -> readKeyFromUri(context, uri) },
        readDebian = { fileName ->
            runCatching {
                val local =
                    platform.shell(Backends.LOCAL) ?: error(Strings.setupRemoteDebianNotReady())
                DebianSshKeys.read(local, fileName)
            }
        },
        parseKey = { raw, pass -> ssh.parseKey(raw, pass) },
        saveKey = { name, parsed ->
            ssh.keyStore.save(
                name = DebianSshKeys.defaultName(name),
                pem = parsed.pem,
                publicKey = parsed.publicKey,
                fingerprint = parsed.fingerprint,
                algorithm = parsed.algorithm,
            )
        },
        onImported = { context.showToast(Strings.sshKeyImportSuccess(it.name)) },
    )

    var busy by mutableStateOf(false)
    var pendingPassphrase by mutableStateOf<PendingKeyImport?>(null)
    var passphraseDraft by mutableStateOf("")
    var passphraseError by mutableStateOf<String?>(null)
    var errorNotice by mutableStateOf<String?>(null)

    fun importFromUri(uri: Uri) {
        if (busy) return
        busy = true
        scope.launch {
            withContext(ioDispatcher) { readUri(uri) }
                .onSuccess { (name, text) -> importRaw(name, text, "") }
                .onFailure { fail(it.message) }
        }
    }

    fun importFromDebian(fileName: String) {
        if (busy) return
        busy = true
        scope.launch {
            withContext(ioDispatcher) { readDebian(fileName) }
                .onSuccess { text -> importRaw(fileName, text, "") }
                .onFailure { fail(it.message) }
        }
    }

    fun updatePassphraseDraft(value: String) {
        passphraseDraft = value
        if (passphraseError != null) passphraseError = null
    }

    fun submitPassphrase() {
        val pending = pendingPassphrase ?: return
        val secret = passphraseDraft
        passphraseDraft = ""
        passphraseError = null
        importRaw(pending.name, pending.rawText, secret, fromPassphrase = true)
    }

    fun dismissPassphrase() {
        pendingPassphrase = null
        passphraseDraft = ""
        passphraseError = null
    }

    internal fun importRaw(
        name: String,
        rawText: String,
        passphrase: String,
        fromPassphrase: Boolean = false,
    ) {
        busy = true
        scope.launch {
            when (val parsed = withContext(ioDispatcher) { parseKey(rawText, passphrase) }) {
                is KeyParseResult.Ok -> saveParsed(name, parsed)
                KeyParseResult.NeedsPassphrase -> {
                    busy = false
                    pendingPassphrase = PendingKeyImport(name, rawText)
                    passphraseDraft = ""
                    passphraseError = if (fromPassphrase) Strings.sshKeyImportFailed() else null
                }
                is KeyParseResult.Failed -> {
                    if (fromPassphrase && pendingPassphrase != null) {
                        busy = false
                        passphraseError = parsed.reason.ifBlank { Strings.sshKeyImportFailed() }
                    } else {
                        fail(parsed.reason)
                    }
                }
            }
        }
    }

    private suspend fun saveParsed(name: String, parsed: KeyParseResult.Ok) {
        val saved = withContext(ioDispatcher) { runCatching { saveKey(name, parsed) } }
        busy = false
        saved
            .onSuccess {
                dismissPassphrase()
                onImported(it)
            }
            .onFailure { fail(it.message) }
    }

    private fun fail(reason: String?) {
        busy = false
        dismissPassphrase()
        errorNotice = reason ?: Strings.sshKeyImportFailed()
    }
}

/** 独立 SSH 密钥管理页：查看/复制 Zeta 公钥、管理已导入密钥（查看公钥与删除）、从文件或本机 Debian 导入。 */
@Composable
internal fun SshKeysScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val ssh = LocalSsh.current
    val scope = rememberCoroutineScope()
    val importer = remember(platform, ssh) { SshKeyImportController(context, platform, ssh, scope) }
    val debianReady = deviceSettings.usable(Backends.LOCAL)

    var ownKey by remember { mutableStateOf<Result<SshKey>?>(null) }
    var showingOwn by remember { mutableStateOf(false) }
    var inspected by remember { mutableStateOf<ImportedKey?>(null) }
    var deleting by remember { mutableStateOf<ImportedKey?>(null) }
    var pickingDebian by remember { mutableStateOf(false) }

    LaunchedEffect(ssh) { ownKey = withContext(Dispatchers.IO) { runCatching { ssh.key } } }

    val filePicker =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            if (uri != null) importer.importFromUri(uri)
        }

    fun copyPublic(line: String) {
        copyText(context, "ssh_public_key", line)
    }

    MiuixPage(
        title = Strings.sshKeyTitle(),
        onBack = onBack,
        dialogs = {
            SshKeysDialogs(
                ownKey = ownKey,
                showingOwn = showingOwn,
                inspected = inspected,
                deleting = deleting,
                importer = importer,
                onCopy = ::copyPublic,
                onDismissOwn = { showingOwn = false },
                onDismissInspected = { inspected = null },
                onRequestDelete = {
                    inspected = null
                    deleting = it
                },
                onDismissDeleting = { deleting = null },
            )
        },
    ) {
        item(key = "own") { OwnKeyGroup(ownKey, onShow = { showingOwn = true }) }
        item(key = "imported") {
            ImportedKeysGroup(ssh.keyStore.entries, ssh.keyStore) { inspected = it }
        }
        item(key = "import") {
            ImportSourceGroup(
                debianReady = debianReady,
                busy = importer.busy,
                onPickFile = { runCatching { filePicker.launch(arrayOf("*/*")) } },
                onPickDebian = { pickingDebian = true },
            )
        }
    }

    SlideInPage(pickingDebian, onBack = { pickingDebian = false }) {
        DebianSshKeysScreen(
            onPick = { fileName ->
                pickingDebian = false
                importer.importFromDebian(fileName)
            },
            onBack = { pickingDebian = false },
        )
    }
}

@Composable
private fun SshKeysDialogs(
    ownKey: Result<SshKey>?,
    showingOwn: Boolean,
    inspected: ImportedKey?,
    deleting: ImportedKey?,
    importer: SshKeyImportController,
    onCopy: (String) -> Unit,
    onDismissOwn: () -> Unit,
    onDismissInspected: () -> Unit,
    onRequestDelete: (ImportedKey) -> Unit,
    onDismissDeleting: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val ssh = LocalSsh.current
    val lastInspected = rememberRetained(inspected)
    val lastDeleting = rememberRetained(deleting)
    val lastPending = rememberRetained(importer.pendingPassphrase)
    val lastError = rememberRetained(importer.errorNotice)
    OwnKeyDialog(
        show = showingOwn,
        authorized = ownKey?.getOrNull()?.authorizedKey,
        onCopy = {
            onDismissOwn()
            ownKey?.getOrNull()?.authorizedKey?.let(onCopy)
        },
        onDismiss = onDismissOwn,
    )
    ImportedKeyDialog(
        show = inspected != null,
        item = lastInspected,
        readable = lastInspected?.let { ssh.keyStore.isReadable(it.id) } ?: true,
        onCopy = {
            onDismissInspected()
            lastInspected?.publicKey?.let(onCopy)
        },
        onDelete = { inspected?.let(onRequestDelete) },
        onDismiss = onDismissInspected,
    )
    DeleteKeyDialog(
        show = deleting != null,
        item = lastDeleting,
        usingHosts =
            lastDeleting?.let { deviceSettings.hostsUsingKey(it.id).map { h -> h.name } }.orEmpty(),
        onConfirm = {
            onDismissDeleting()
            deleting?.let { deviceSettings.deleteImportedKey(it.id) }
        },
        onDismiss = onDismissDeleting,
    )
    PassphraseDialog(
        show = importer.pendingPassphrase != null,
        name = lastPending?.name.orEmpty(),
        value = importer.passphraseDraft,
        enabled = !importer.busy,
        error = importer.passphraseError,
        onValueChange = importer::updatePassphraseDraft,
        onConfirm = importer::submitPassphrase,
        onDismiss = importer::dismissPassphrase,
    )
    NoticeDialog(
        show = importer.errorNotice != null,
        title = Strings.sshKeyImportFailed(),
        summary = lastError,
        onDismissRequest = { importer.errorNotice = null },
    )
}

/** 「Zeta 直连密钥」一组：公钥的指纹，点开看整行、复制；[onOpenKeys] 不为 null 时多一行进 SSH 密钥页（添加远程设备页用）。 */
@Composable
fun OwnKeyGroup(key: Result<SshKey>?, onShow: () -> Unit, onOpenKeys: (() -> Unit)? = null) {
    PreferenceGroup(
        title = Strings.setupRemoteKeyGroup(),
        footer = Strings.setupRemoteKeyFooter(),
    ) {
        item {
            BasicComponent(
                title = Strings.setupRemotePublicKey(),
                summary = ownKeySummary(key),
                enabled = key?.isSuccess == true,
                onClick = onShow,
            )
        }
        if (onOpenKeys != null) {
            item { ArrowPreference(title = Strings.sshKeyManage(), onClick = onOpenKeys) }
        }
    }
}

/** 行里显示的指纹：SHA256 指纹整串有 50 个字符，在行的副标题里会折成两三行，所以只留开头和结尾，中间用省略号。要核对整串的地方（认主机指纹的确认框）照旧显示全文。 */
fun shortFingerprint(fingerprint: String): String {
    val hash = fingerprint.substringAfter(':')
    if (hash.length <= SHORT_FINGERPRINT_HEAD + SHORT_FINGERPRINT_TAIL + 1) return fingerprint
    return fingerprint.dropLast(hash.length) +
        hash.take(SHORT_FINGERPRINT_HEAD) +
        "…" +
        hash.takeLast(SHORT_FINGERPRINT_TAIL)
}

private const val SHORT_FINGERPRINT_HEAD = 12
private const val SHORT_FINGERPRINT_TAIL = 6

@Composable
private fun ImportSourceGroup(
    debianReady: Boolean,
    busy: Boolean,
    onPickFile: () -> Unit,
    onPickDebian: () -> Unit,
) {
    PreferenceGroup(title = Strings.sshKeyImportGroup()) {
        item {
            ArrowPreference(
                title = Strings.sshKeyImportFromFile(),
                summary = if (busy) Strings.sshKeyImportReading() else null,
                enabled = !busy,
                onClick = onPickFile,
            )
        }
        if (debianReady) {
            item {
                ArrowPreference(
                    title = Strings.sshKeyImportFromDebian(),
                    enabled = !busy,
                    onClick = onPickDebian,
                )
            }
        }
    }
}

private fun ownKeySummary(key: Result<SshKey>?): String =
    when {
        key == null -> Strings.setupRemoteReading()
        key.isFailure ->
            Strings.setupRemoteKeyError(key.exceptionOrNull()?.message.orEmpty().take(120))
        else -> SshKey.ALGORITHM + " · " + key.getOrNull()?.fingerprint?.let(::shortFingerprint)
    }

@Composable
private fun ImportedKeysGroup(
    keys: List<ImportedKey>,
    store: ImportedKeyStore,
    onSelect: (ImportedKey) -> Unit,
) {
    PreferenceGroup(
        title = Strings.sshKeyImportedGroup(),
        footer = Strings.sshKeyImportedFooter(),
    ) {
        if (keys.isEmpty()) {
            item { EmptyRow(Strings.sshKeyImportedEmpty()) }
        } else {
            keys.forEach { entry ->
                val ok = store.isReadable(entry.id)
                item(key = entry.id) {
                    if (ok) {
                        BasicComponent(
                            title = entry.name,
                            summary =
                                listOfNotNull(
                                        entry.algorithm.takeIf { it.isNotEmpty() },
                                        shortFingerprint(entry.fingerprint),
                                    )
                                    .joinToString(" · "),
                            onClick = { onSelect(entry) },
                        )
                    } else {
                        NoticeRow(
                            title = entry.name,
                            tone = StatusTone.Error,
                            summary = Strings.sshImportedKeyInvalid(),
                            onClick = { onSelect(entry) },
                        )
                    }
                }
            }
        }
    }
}

/** Zeta 的公钥整行（authorized_keys 的写法），放在等宽块里，带复制键。 */
@Composable
fun OwnKeyDialog(
    show: Boolean,
    authorized: String?,
    onCopy: () -> Unit,
    onDismiss: () -> Unit,
) {
    PageBottomSheet(
        show = show,
        onDismissRequest = onDismiss,
        title = Strings.setupRemotePublicKey(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                ButtonBarAction(
                    text = Strings.setupRemoteCopy(),
                    role = ButtonRole.Primary,
                    onClick = onCopy,
                ),
            )
        },
    ) {
        GlassSectionCard(insideMargin = PaddingValues(12.dp)) {
            MonoBlock(authorized.orEmpty())
        }
    }
}

@Composable
private fun ImportedKeyDialog(
    show: Boolean,
    item: ImportedKey?,
    readable: Boolean,
    onCopy: () -> Unit,
    onDelete: () -> Unit,
    onDismiss: () -> Unit,
) {
    PageBottomSheet(
        show = show,
        onDismissRequest = onDismiss,
        title = item?.name,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    text = Strings.sshKeyDelete(),
                    role = ButtonRole.Destructive,
                    onClick = onDelete,
                ),
                ButtonBarAction(
                    text = Strings.sshKeyCopyPublic(),
                    role = ButtonRole.Primary,
                    onClick = onCopy,
                ),
            )
        },
    ) {
        if (!readable) SmallNote(Strings.sshImportedKeyInvalid(), error = true)
        GlassSectionCard(insideMargin = PaddingValues(12.dp)) {
            MonoBlock(item?.publicKey.orEmpty())
        }
    }
}

@Composable
private fun DeleteKeyDialog(
    show: Boolean,
    item: ImportedKey?,
    usingHosts: List<String>,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val summary =
        if (usingHosts.isEmpty()) Strings.sshKeyDeleteSummary()
        else Strings.sshKeyDeleteInUseSummary(usingHosts.joinToString("\n") { "• $it" })
    ConfirmDialog(
        show = show,
        title = item?.let { Strings.sshKeyDeleteTitle(it.name) },
        summary = summary,
        confirmText = Strings.sshKeyDelete(),
        destructive = true,
        onConfirm = onConfirm,
        onDismissRequest = onDismiss,
    )
}

/** 解锁加了密码短语的私钥 [name]：密钥页导入、直连 Debian 时遇到带密码的密钥都用它。 */
@Composable
internal fun PassphraseDialog(
    show: Boolean,
    name: String,
    value: String,
    enabled: Boolean,
    onValueChange: (String) -> Unit,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    error: String? = null,
) {
    ConfirmDialog(
        show = show,
        title = Strings.sshKeyPassphraseTitle(),
        summary = Strings.sshKeyPassphraseSummary(name),
        confirmText = Strings.sshKeyPassphraseConfirm(),
        confirmEnabled = enabled && value.isNotEmpty(),
        onConfirm = onConfirm,
        onDismissRequest = onDismiss,
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            DialogTextField(
                value = value,
                onValueChange = onValueChange,
                hint = Strings.sshKeyPassphraseHint(),
                enabled = enabled,
                password = true,
            )
            error?.let { SmallNote(it, error = true) }
        }
    }
}

@Composable
private fun DebianSshKeysScreen(
    onPick: (String) -> Unit,
    onBack: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val local = platform.shell(Backends.LOCAL)?.takeIf { deviceSettings.usable(Backends.LOCAL) }
    var read by remember { mutableStateOf<Result<List<String>>?>(null) }
    LaunchedEffect(local != null) {
        read =
            withContext(Dispatchers.IO) {
                if (local == null) {
                    Result.failure(
                        IllegalStateException(
                            deviceSettings.unavailable(Backends.LOCAL)
                                ?: Strings.setupRemoteDebianNotReady(),
                        ),
                    )
                } else {
                    runCatching { DebianSshKeys.list(local) }
                }
            }
    }
    MiuixPage(title = Strings.sshKeyImportFromDebian(), onBack = onBack) {
        item(key = "debian-keys") {
            val files = read?.getOrNull()
            PreferenceGroup(footer = Strings.sshKeyDebianFooter()) {
                when {
                    read == null ->
                        item {
                            LoadingRow(Strings.sshKeyDebianReading())
                        }
                    files == null ->
                        item {
                            EmptyRow(
                                Strings.sshKeyDebianUnreadable(),
                                read?.exceptionOrNull()?.message,
                            )
                        }
                    files.isEmpty() ->
                        item {
                            EmptyRow(Strings.sshKeyDebianEmpty())
                        }
                    else ->
                        files.forEach { fileName ->
                            item(key = fileName) {
                                ArrowPreference(title = fileName, onClick = { onPick(fileName) })
                            }
                        }
                }
            }
        }
    }
}

private fun readKeyFromUri(context: Context, uri: Uri): Result<Pair<String, String>> = runCatching {
    val name = queryDisplayName(context, uri) ?: uri.lastPathSegment.orEmpty().ifEmpty { "id_key" }
    val stream =
        context.contentResolver.openInputStream(uri)
            ?: error(Strings.sshKeyImportReadFailed("openInputStream returned null"))
    val out = ByteArrayOutputStream()
    val buf = ByteArray(8192)
    stream.use { input ->
        while (true) {
            val n = input.read(buf)
            if (n < 0) break
            if (out.size() + n > ImportedKeyStore.MAX_KEY_BYTES) {
                error(Strings.sshKeyImportTooLarge())
            }
            out.write(buf, 0, n)
        }
    }
    name to out.toString(Charsets.UTF_8.name())
}

private fun queryDisplayName(context: Context, uri: Uri): String? = runCatching {
    context.contentResolver
        .query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)
        ?.use { cursor ->
            if (cursor.moveToFirst()) cursor.getString(0)?.trim()?.ifEmpty { null } else null
        }
}
    .getOrNull()
