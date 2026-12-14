package com.dzshzx.zeta.ui.app

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContract
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.NoAppToOpenException
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

data class CreateTypedDocumentRequest(val fileName: String, val mimeType: String)

class CreateTypedDocumentContract : ActivityResultContract<CreateTypedDocumentRequest, Uri?>() {
    override fun createIntent(context: Context, input: CreateTypedDocumentRequest): Intent =
        Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            type = FileExport.normalizeMimeType(input.mimeType, input.fileName)
            putExtra(Intent.EXTRA_TITLE, FileExport.safeDownloadName(input.fileName))
        }

    override fun parseResult(resultCode: Int, intent: Intent?): Uri? =
        if (resultCode == Activity.RESULT_OK) intent?.data else null
}

private enum class PendingExportMode {
    LocalFile,
    RemoteDownload,
    TextContent,
}

@Immutable
class FileExporter
internal constructor(
    private val context: Context,
    private val scope: kotlinx.coroutines.CoroutineScope,
    private val onSaveLocalFile: (File, String, String?) -> Unit,
    private val onSaveText: (String, String, String?) -> Unit,
    private val onSaveRemoteFile: (String, String, String, String?) -> Unit,
) {
    fun saveLocalFile(file: File, fileName: String = file.name, mime: String? = null) {
        onSaveLocalFile(file, fileName, mime)
    }

    fun saveText(text: String, fileName: String, mime: String? = null) {
        onSaveText(text, fileName, mime)
    }

    fun saveRemoteFile(
        backend: String,
        remotePath: String,
        fileName: String,
        mime: String? = null,
    ) {
        onSaveRemoteFile(backend, remotePath, fileName, mime)
    }

    fun shareLocalFile(file: File, mime: String?, title: String = file.name) {
        FileExport.shareFile(context, file, mime, title).onFailure {
            context.showToast(Strings.chatShareFailed())
        }
    }

    fun openLocalWithOtherApp(file: File, mime: String?) {
        FileExport.openWithOtherApp(context, file, mime).onFailure { err ->
            showOpenFailureToast(context, err)
        }
    }

    fun shareTextAsFile(
        keySeed: String,
        text: String,
        fileName: String,
        mime: String?,
        title: String = fileName,
    ) {
        scope.launch {
            val file =
                withContext(Dispatchers.IO) {
                    writeShareableTextFile(context, keySeed, text, fileName)
                }
            if (file == null) {
                context.showToast(Strings.chatShareFailed())
                return@launch
            }
            shareLocalFile(file, mime, title)
        }
    }

    fun openTextWithOtherApp(keySeed: String, text: String, fileName: String, mime: String?) {
        scope.launch {
            val file =
                withContext(Dispatchers.IO) {
                    writeShareableTextFile(context, keySeed, text, fileName)
                }
            if (file == null) {
                context.showToast(Strings.fileOpenOtherAppFailed(Strings.chatSaveFailed()))
                return@launch
            }
            openLocalWithOtherApp(file, mime)
        }
    }
}

@Composable
fun rememberOptionalFileExporter(): FileExporter? {
    val registryOwner = LocalActivityResultRegistryOwner.current
    if (registryOwner == null) return null
    return rememberFileExporter()
}

@Composable
fun rememberFileExporter(): FileExporter {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val scope = rememberCoroutineScope()

    var pendingMode by rememberSaveable { mutableStateOf<String?>(null) }
    var pendingLocalPath by rememberSaveable { mutableStateOf("") }
    var pendingBackend by rememberSaveable { mutableStateOf("") }
    var pendingRemotePath by rememberSaveable { mutableStateOf("") }
    var pendingName by rememberSaveable { mutableStateOf("") }
    var pendingMime by rememberSaveable { mutableStateOf("") }
    var pendingTextRef by remember { mutableStateOf<String?>(null) }

    fun clearPending() {
        pendingMode = null
        pendingLocalPath = ""
        pendingBackend = ""
        pendingRemotePath = ""
        pendingName = ""
        pendingMime = ""
        pendingTextRef = null
    }

    val launcher =
        rememberLauncherForActivityResult(CreateTypedDocumentContract()) { uri ->
            val modeName = pendingMode
            val localPath = pendingLocalPath
            val backend = pendingBackend
            val remotePath = pendingRemotePath
            val fileName = pendingName.ifBlank { "download" }
            val textPayload = pendingTextRef
            clearPending()
            if (uri == null || modeName == null) return@rememberLauncherForActivityResult
            val mode =
                runCatching { PendingExportMode.valueOf(modeName) }.getOrNull()
                    ?: return@rememberLauncherForActivityResult
            when (mode) {
                PendingExportMode.LocalFile -> {
                    scope.launch {
                        val result =
                            withContext(Dispatchers.IO) {
                                FileExport.copyFileToUri(context, File(localPath), uri)
                            }
                        result
                            .onSuccess { context.showToast(Strings.fileSavedLocally()) }
                            .onFailure { err ->
                                context.showToast(
                                    Strings.fileDownloadFailed(errorReason(err)),
                                    long = true,
                                )
                            }
                    }
                }
                PendingExportMode.TextContent -> {
                    val text = textPayload ?: return@rememberLauncherForActivityResult
                    scope.launch {
                        val result =
                            withContext(Dispatchers.IO) {
                                FileExport.writeTextToUri(context, text, uri)
                            }
                        result
                            .onSuccess { context.showToast(Strings.fileSavedLocally()) }
                            .onFailure { err ->
                                context.showToast(
                                    Strings.fileDownloadFailed(errorReason(err)),
                                    long = true,
                                )
                            }
                    }
                }
                PendingExportMode.RemoteDownload -> {
                    scope.launch {
                        context.showToast(Strings.fileDownloading(fileName))
                        val result =
                            withContext(Dispatchers.IO) {
                                downloadRemoteToUri(context, hub, backend, remotePath, uri)
                            }
                        result
                            .onSuccess { context.showToast(Strings.fileDownloadSaved(fileName)) }
                            .onFailure { err ->
                                context.showToast(
                                    Strings.fileDownloadFailed(errorReason(err)),
                                    long = true,
                                )
                            }
                    }
                }
            }
        }

    return remember(context, hub, scope, launcher) {
        FileExporter(
            context = context,
            scope = scope,
            onSaveLocalFile = { file, fileName, mime ->
                val cleanName = FileExport.safeDownloadName(fileName, fallback = file.name)
                val resolvedMime = FileExport.normalizeMimeType(mime, cleanName)
                clearPending()
                pendingMode = PendingExportMode.LocalFile.name
                pendingLocalPath = file.absolutePath
                pendingName = cleanName
                pendingMime = resolvedMime
                runCatching { launcher.launch(CreateTypedDocumentRequest(cleanName, resolvedMime)) }
                    .onFailure { err ->
                        clearPending()
                        context.showToast(Strings.fileDownloadFailed(errorReason(err)), long = true)
                    }
            },
            onSaveText = { text, fileName, mime ->
                val cleanName = FileExport.safeDownloadName(fileName, fallback = "document.txt")
                val resolvedMime = FileExport.normalizeMimeType(mime, cleanName)
                clearPending()
                pendingMode = PendingExportMode.TextContent.name
                pendingName = cleanName
                pendingMime = resolvedMime
                pendingTextRef = text
                runCatching { launcher.launch(CreateTypedDocumentRequest(cleanName, resolvedMime)) }
                    .onFailure { err ->
                        clearPending()
                        context.showToast(Strings.fileDownloadFailed(errorReason(err)), long = true)
                    }
            },
            onSaveRemoteFile = { backend, remotePath, fileName, mime ->
                val cleanName = FileExport.safeDownloadName(fileName, fallback = "download")
                val resolvedMime = FileExport.normalizeMimeType(mime, cleanName)
                clearPending()
                pendingMode = PendingExportMode.RemoteDownload.name
                pendingBackend = backend
                pendingRemotePath = remotePath
                pendingName = cleanName
                pendingMime = resolvedMime
                runCatching { launcher.launch(CreateTypedDocumentRequest(cleanName, resolvedMime)) }
                    .onFailure { err ->
                        clearPending()
                        context.showToast(Strings.fileDownloadFailed(errorReason(err)), long = true)
                    }
            },
        )
    }
}

private fun downloadRemoteToUri(
    context: Context,
    hub: HubBridge?,
    backend: String,
    remotePath: String,
    destUri: Uri,
): Result<Long> = runCatching {
    val files = hub?.files ?: error(Strings.sshNoResponse())
    val cacheDir = PreviewFileCache.cacheDir(context).apply { mkdirs() }
    val temp = File.createTempFile("download-", ".tmp", cacheDir)
    try {
        val bytes = files.download(backend, remotePath, temp, limitBytes = 0L).getOrThrow()
        if (bytes < 0L) error("download failed")
        FileExport.copyFileToUri(context, temp, destUri).getOrThrow()
    } finally {
        temp.delete()
    }
}

private fun writeShareableTextFile(
    context: Context,
    keySeed: String,
    text: String,
    fileName: String,
): File? = runCatching {
    val cacheDir = PreviewFileCache.cacheDir(context).apply { mkdirs() }
    val cleanName = FileExport.safeDownloadName(fileName, fallback = "document.txt")
    val digest =
        MessageDigest.getInstance("SHA-256")
            .digest(keySeed.toByteArray(Charsets.UTF_8))
            .take(8)
            .joinToString("") { "%02x".format(it) }
    val outFile = File(cacheDir, "share_${digest}_$cleanName")
    outFile.writeText(text, Charsets.UTF_8)
    outFile
}
    .getOrNull()

private fun showOpenFailureToast(context: Context, err: Throwable) {
    val msg =
        if (err is NoAppToOpenException) Strings.fileNoAppToOpen()
        else Strings.fileOpenOtherAppFailed(errorReason(err))
    context.showToast(msg, long = true)
}

private fun errorReason(err: Throwable): String =
    err.message?.takeIf { it.isNotBlank() } ?: err.javaClass.simpleName
