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
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.ApkOpenBlockedException
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.NoAppToOpenException
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import java.io.File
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
}

@Immutable
class FileExporter
internal constructor(
    private val context: Context,
    private val scope: kotlinx.coroutines.CoroutineScope,
    private val onSaveLocalFile: (File, String, String?) -> Unit,
    private val hub: HubBridge?,
    private val onSaveRemoteFile: (String, String, String, String?) -> Unit,
) {
    fun saveLocalFile(file: File, fileName: String = file.name, mime: String? = null) {
        onSaveLocalFile(file, fileName, mime)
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

    fun openLocalWithOtherApp(file: File, mime: String?, title: String = file.name) {
        FileExport.openWithOtherApp(context, file, mime, chooserTitle = title).onFailure { err ->
            showOpenFailureToast(context, err)
        }
    }

    fun openLocalUriWithOtherApp(
        uri: Uri,
        mime: String?,
        fileName: String = "",
        title: String = fileName,
    ) {
        FileExport.openUriWithOtherApp(
                context,
                uri,
                mime,
                fileName = fileName,
                chooserTitle = title,
            )
            .onFailure { err -> showOpenFailureToast(context, err) }
    }

    /** 将远端文件下载至受管临时缓存目录后唤起系统应用选择器打开（`.apk` 禁止直接打开）。 */
    fun openRemoteWithOtherApp(
        backend: String,
        remotePath: String,
        fileName: String,
        mime: String?,
        mtime: Long = 0L,
        size: Long = 0L,
    ) {
        if (FileExport.isApk(fileName, mime)) {
            context.showToast(Strings.fileOpenApkBlocked(), long = true)
            return
        }
        scope.launch {
            context.showToast(Strings.fileDownloading(fileName))
            val result =
                withContext(Dispatchers.IO) {
                    val files =
                        hub?.files
                            ?: return@withContext Result.failure(
                                IllegalStateException(Strings.sshNoResponse()),
                            )
                    PreviewFileCache.getOrDownload(
                        context = context,
                        files = files,
                        backend = backend,
                        path = remotePath,
                        mtime = mtime,
                        size = size,
                        limitBytes = 0L,
                    )
                }
            result
                .onSuccess { cached ->
                    openLocalWithOtherApp(
                        cached,
                        FileExport.normalizeMimeType(mime, fileName),
                        fileName,
                    )
                }
                .onFailure { err ->
                    context.showToast(Strings.fileDownloadFailed(errorReason(err)), long = true)
                }
        }
    }

    /** 对外授权的文件每次使用独立路径，不覆盖仍在被其他应用读取的副本；已有可用的 [localFile] 时直接复用。 */
    fun withDocumentFile(
        backend: String,
        path: String,
        name: String,
        text: String,
        localFile: File? = null,
        use: (File) -> Unit,
    ) {
        val existing = localFile?.takeIf { it.isFile }
        if (existing != null) {
            use(existing)
            return
        }
        scope.launch {
            val result =
                withContext(Dispatchers.IO) {
                    val suffix = "-" + FileExport.safeDownloadName(name)
                    PreviewFileCache.newFile(
                        PreviewFileCache.cacheDir(context),
                        "export-",
                        suffix,
                    ) { file ->
                        if (path.isNotEmpty()) {
                            val files = hub?.files ?: error(Strings.sshNoResponse())
                            val bytes = files.download(backend, path, file).getOrThrow()
                            check(bytes == file.length())
                        } else {
                            file.writeText(text)
                        }
                    }
                }
            result.onSuccess(use).onFailure {
                context.showToast(Strings.fileDownloadFailed(errorReason(it)), long = true)
            }
        }
    }
}

internal val LocalFileExporter = staticCompositionLocalOf<FileExporter?> { null }

@Composable
fun rememberOptionalFileExporter(): FileExporter? {
    LocalFileExporter.current?.let {
        return it
    }
    val registryOwner = LocalActivityResultRegistryOwner.current
    if (registryOwner == null) return null
    return rememberFileExporter()
}

@Composable
fun rememberFileExporter(): FileExporter {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val scope = rememberCoroutineScope()

    var pendingMode by rememberSaveable { mutableStateOf<PendingExportMode?>(null) }
    var pendingPath by rememberSaveable { mutableStateOf("") }
    var pendingBackend by rememberSaveable { mutableStateOf("") }
    var pendingName by rememberSaveable { mutableStateOf("") }

    fun clearPending() {
        pendingMode = null
        pendingPath = ""
        pendingBackend = ""
        pendingName = ""
    }

    fun failed(err: Throwable) {
        context.showToast(Strings.fileDownloadFailed(errorReason(err)), long = true)
    }

    val launcher =
        rememberLauncherForActivityResult(CreateTypedDocumentContract()) { uri ->
            val mode = pendingMode
            val path = pendingPath
            val backend = pendingBackend
            val fileName = pendingName
            clearPending()
            if (uri == null || mode == null) return@rememberLauncherForActivityResult
            scope.launch {
                val remote = mode == PendingExportMode.RemoteDownload
                if (remote) context.showToast(Strings.fileDownloading(fileName))
                val result =
                    withContext(Dispatchers.IO) {
                        when (mode) {
                            PendingExportMode.LocalFile ->
                                FileExport.copyFileToUri(context, File(path), uri)
                            PendingExportMode.RemoteDownload ->
                                downloadRemoteToUri(context, hub, backend, path, uri)
                        }
                    }
                result
                    .onSuccess {
                        context.showToast(
                            if (remote) Strings.fileDownloadSaved(fileName)
                            else Strings.fileSavedLocally(),
                        )
                    }
                    .onFailure(::failed)
            }
        }

    fun launch(
        mode: PendingExportMode,
        name: String,
        mime: String?,
        path: String = "",
        backend: String = "",
    ) {
        pendingMode = mode
        pendingPath = path
        pendingBackend = backend
        pendingName = name
        runCatching {
            launcher.launch(
                CreateTypedDocumentRequest(name, FileExport.normalizeMimeType(mime, name)),
            )
        }
            .onFailure { err ->
                clearPending()
                failed(err)
            }
    }

    return remember(context, hub, scope, launcher) {
        FileExporter(
            context = context,
            scope = scope,
            onSaveLocalFile = { file, fileName, mime ->
                launch(
                    PendingExportMode.LocalFile,
                    FileExport.safeDownloadName(fileName, file.name),
                    mime,
                    file.absolutePath,
                )
            },
            hub = hub,
            onSaveRemoteFile = { backend, remotePath, fileName, mime ->
                launch(
                    PendingExportMode.RemoteDownload,
                    FileExport.safeDownloadName(fileName, "download"),
                    mime,
                    remotePath,
                    backend,
                )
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

private fun showOpenFailureToast(context: Context, err: Throwable) {
    val msg =
        when (err) {
            is ApkOpenBlockedException -> Strings.fileOpenApkBlocked()
            is NoAppToOpenException -> Strings.fileNoAppToOpen()
            else -> Strings.fileOpenOtherAppFailed(errorReason(err))
        }
    context.showToast(msg, long = true)
}
