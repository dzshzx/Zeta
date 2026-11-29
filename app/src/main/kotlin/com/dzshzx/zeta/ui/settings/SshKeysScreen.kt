package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.ssh.DebianSshKeys
import com.dzshzx.zeta.core.ssh.ImportedKey
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogButtonBar
import com.dzshzx.zeta.ui.components.miuix.DialogButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.rememberRetained
import java.io.ByteArrayOutputStream
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 等待输入私钥口令的待导入内容（仅驻留内存，不持久化）。 */
private class PendingKeyImport(val name: String, val rawText: String)

/** 管理导入私钥过程中的异步读取、口令重试与落盘状态。 */
private class SshKeyImportController(
    private val context: Context,
    private val hub: ConversationHub,
    private val scope: CoroutineScope,
) {
    var busy by mutableStateOf(false)
    var pendingPassphrase by mutableStateOf<PendingKeyImport?>(null)
    var passphraseDraft by mutableStateOf("")
    var errorNotice by mutableStateOf<String?>(null)

    fun importFromUri(uri: Uri) {
        if (busy) return
        busy = true
        scope.launch {
            readKeyFromUri(context, uri)
                .onSuccess { (name, text) -> importRaw(name, text, "") }
                .onFailure { fail(it.message) }
        }
    }

    fun importFromDebian(fileName: String) {
        if (busy) return
        busy = true
        scope.launch {
            runCatching {
                withContext(Dispatchers.IO) {
                    val local =
                        hub.shell(Backends.LOCAL) ?: error(Strings.setupRemoteDebianNotReady())
                    DebianSshKeys.read(local, fileName)
                }
            }
                .onSuccess { text -> importRaw(fileName, text, "") }
                .onFailure { fail(it.message) }
        }
    }

    fun submitPassphrase() {
        val pending = pendingPassphrase ?: return
        val secret = passphraseDraft
        passphraseDraft = ""
        importRaw(pending.name, pending.rawText, secret)
    }

    fun dismissPassphrase() {
        pendingPassphrase = null
        passphraseDraft = ""
    }

    private fun importRaw(name: String, rawText: String, passphrase: String) {
        busy = true
        scope.launch {
            when (
                val parsed = withContext(Dispatchers.IO) { hub.ssh.parseKey(rawText, passphrase) }
            ) {
                is KeyParseResult.Ok -> saveParsed(name, parsed)
                KeyParseResult.NeedsPassphrase -> {
                    busy = false
                    pendingPassphrase = PendingKeyImport(name, rawText)
                    passphraseDraft = ""
                }
                is KeyParseResult.Failed -> fail(parsed.reason)
            }
        }
    }

    private suspend fun saveParsed(name: String, parsed: KeyParseResult.Ok) {
        val saved =
            withContext(Dispatchers.IO) {
                runCatching {
                    hub.ssh.keyStore.save(
                        name = DebianSshKeys.defaultName(name),
                        pem = parsed.pem,
                        publicKey = parsed.publicKey,
                        fingerprint = parsed.fingerprint,
                        algorithm = parsed.algorithm,
                    )
                }
            }
        busy = false
        saved
            .onSuccess {
                dismissPassphrase()
                context.showToast(Strings.sshKeyImportSuccess(it.name))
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
internal fun SshKeysScreen(hub: ConversationHub, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    val importer = remember(hub) { SshKeyImportController(context, hub, scope) }
    val debianReady = hub.usable(Backends.LOCAL)

    var ownKey by remember { mutableStateOf<Result<SshKey>?>(null) }
    var showingOwn by remember { mutableStateOf(false) }
    var inspected by remember { mutableStateOf<ImportedKey?>(null) }
    var deleting by remember { mutableStateOf<ImportedKey?>(null) }
    var pickingDebian by remember { mutableStateOf(false) }

    LaunchedEffect(Unit) {
        ownKey = withContext(Dispatchers.IO) { runCatching { hub.ssh.key } }
    }

    val filePicker =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            if (uri != null) importer.importFromUri(uri)
        }

    fun copyPublic(line: String) {
        clipboard.setText(AnnotatedString(line))
        context.showToast(Strings.sshKeyCopied())
    }

    MiuixPage(
        title = Strings.sshKeyTitle(),
        onBack = onBack,
        dialogs = {
            SshKeysDialogs(
                hub = hub,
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
        item(key = "own") { OwnKeyGroup(ownKey) { showingOwn = true } }
        item(key = "imported") {
            ImportedKeysGroup(hub.ssh.keyStore.entries, hub.ssh.keyStore) { inspected = it }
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
            hub = hub,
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
    hub: ConversationHub,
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
        readable = lastInspected?.let { hub.ssh.keyStore.isReadable(it.id) } ?: true,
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
        usingHosts = lastDeleting?.let { hub.hostsUsingKey(it.id).map { h -> h.name } }.orEmpty(),
        onConfirm = {
            onDismissDeleting()
            deleting?.let { hub.deleteImportedKey(it.id) }
        },
        onDismiss = onDismissDeleting,
    )
    PassphraseDialog(
        show = importer.pendingPassphrase != null,
        name = lastPending?.name.orEmpty(),
        value = importer.passphraseDraft,
        enabled = !importer.busy,
        onValueChange = { importer.passphraseDraft = it },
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

@Composable
private fun OwnKeyGroup(key: Result<SshKey>?, onShow: () -> Unit) {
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
    }
}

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
        else -> SshKey.ALGORITHM + " · " + key.getOrNull()?.fingerprint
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
            item { BasicComponent(title = Strings.sshKeyImportedEmpty(), enabled = false) }
        } else {
            keys.forEach { entry ->
                val ok = store.isReadable(entry.id)
                item(key = entry.id) {
                    BasicComponent(
                        title = entry.name,
                        summary =
                            if (ok) {
                                listOfNotNull(
                                        entry.algorithm.takeIf { it.isNotEmpty() },
                                        entry.fingerprint,
                                    )
                                    .joinToString(" · ")
                            } else {
                                Strings.sshImportedKeyInvalid()
                            },
                        summaryColor =
                            if (ok) BasicComponentDefaults.summaryColor()
                            else
                                BasicComponentDefaults.summaryColor(
                                    color = MiuixTheme.colorScheme.error,
                                ),
                        onClick = { onSelect(entry) },
                    )
                }
            }
        }
    }
}

@Composable
private fun OwnKeyDialog(
    show: Boolean,
    authorized: String?,
    onCopy: () -> Unit,
    onDismiss: () -> Unit,
) {
    ConfirmDialog(
        show = show,
        title = Strings.setupRemotePublicKey(),
        summary = authorized,
        confirmText = Strings.setupRemoteCopy(),
        onConfirm = onCopy,
        onDismissRequest = onDismiss,
    )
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
    val summary =
        when {
            item == null -> null
            readable -> item.publicKey
            else -> Strings.sshImportedKeyInvalid() + "\n\n" + item.publicKey
        }
    PageDialog(
        show = show,
        onDismissRequest = onDismiss,
        title = item?.name,
        summary = summary,
    ) {
        DialogButtonBar(
            negative =
                DialogButtonBarAction(
                    text = Strings.sshKeyDelete(),
                    destructive = true,
                    onClick = onDelete,
                ),
            positive =
                DialogButtonBarAction(
                    text = Strings.sshKeyCopyPublic(),
                    recommended = true,
                    onClick = onCopy,
                ),
        )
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
        DialogTextField(
            value = value,
            onValueChange = onValueChange,
            hint = Strings.sshKeyPassphraseHint(),
            enabled = enabled,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        )
    }
}

@Composable
private fun DebianSshKeysScreen(
    hub: ConversationHub,
    onPick: (String) -> Unit,
    onBack: () -> Unit,
) {
    val local = hub.shell(Backends.LOCAL)?.takeIf { hub.usable(Backends.LOCAL) }
    var read by remember { mutableStateOf<Result<List<String>>?>(null) }
    LaunchedEffect(local != null) {
        read =
            withContext(Dispatchers.IO) {
                if (local == null) {
                    Result.failure(
                        IllegalStateException(
                            hub.unavailable(Backends.LOCAL) ?: Strings.setupRemoteDebianNotReady(),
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
                            BasicComponent(title = Strings.sshKeyDebianReading(), enabled = false)
                        }
                    files == null ->
                        item {
                            BasicComponent(
                                title = Strings.sshKeyDebianUnreadable(),
                                summary = read?.exceptionOrNull()?.message,
                                enabled = false,
                            )
                        }
                    files.isEmpty() ->
                        item {
                            BasicComponent(title = Strings.sshKeyDebianEmpty(), enabled = false)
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
