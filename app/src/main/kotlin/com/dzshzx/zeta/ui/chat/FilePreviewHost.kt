package com.dzshzx.zeta.ui.chat

import android.content.Context
import android.widget.Toast
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.classifyFileClickAction
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.FileExporter
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.markdown.FileLinkBase
import com.dzshzx.zeta.ui.markdown.LocalFileLinkBase
import com.dzshzx.zeta.ui.markdown.LocalMarkdownImageRenderer
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.LocalOpenImageViewer
import com.dzshzx.zeta.ui.markdown.LocalOpenWebEmbed
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal val LocalFilePreviewHost = staticCompositionLocalOf<FilePreviewHostState?> { null }

internal data class PendingDownloadTarget(
    val backend: String,
    val path: String,
    val name: String,
    val size: Long,
    val mime: String,
    val tooLargeForPreview: Boolean,
    val mtime: Long = 0L,
) {
    val canOpenDirectly: Boolean
        get() = !FileExport.isApk(name, mime) && !FileExport.isApk(path, mime)
}

@Stable
internal class FilePreviewHostState(
    val backend: String,
    private val context: Context,
    private val hub: HubBridge?,
    private val scope: CoroutineScope,
    val exporter: FileExporter?,
) {
    var viewingImage: ImageRef? by mutableStateOf(null)
    var openDocument: RemoteDocumentTarget? by mutableStateOf(null)
    var openHtml: HtmlPreviewTarget? by mutableStateOf(null)
    var openPdf: PdfPreviewTarget? by mutableStateOf(null)
    var openMedia: MediaPreviewTarget? by mutableStateOf(null)
    var openCsv: CsvPreviewTarget? by mutableStateOf(null)
    var openArchive: ArchivePreviewTarget? by mutableStateOf(null)
    var pendingDownload: PendingDownloadTarget? by mutableStateOf(null)

    private var probeJob: Job? = null

    val hasOverlayOpen: Boolean
        get() =
            viewingImage != null ||
                openDocument != null ||
                openHtml != null ||
                openPdf != null ||
                openMedia != null ||
                openCsv != null ||
                openArchive != null

    fun openFileLink(path: String) = openFileLink(FileLinkTarget(path))

    fun openFileLink(target: FileLinkTarget) {
        val currentBackend = backend
        val bridge = hub
        if (bridge == null || currentBackend.isBlank()) {
            context.showToast(Strings.filePreviewStatFailed(Strings.sshNoResponse()), long = true)
            return
        }
        probeJob?.cancel()
        probeJob = scope.launch {
            var loadingToast: Toast? = null
            val loadingHint = launch {
                delay(250L)
                loadingToast =
                    Toast.makeText(
                            context,
                            Strings.filePreviewLoading(),
                            Toast.LENGTH_SHORT,
                        )
                        .also { it.show() }
            }
            val result =
                try {
                    withContext(Dispatchers.IO) { bridge.files.stat(currentBackend, target.path) }
                } finally {
                    loadingHint.cancel()
                    loadingToast?.cancel()
                }
            result
                .onFailure { err ->
                    context.showToast(Strings.filePreviewStatFailed(errorReason(err)), long = true)
                }
                .onSuccess { stat ->
                    when (val action = classifyFileClickAction(stat)) {
                        FileOpenAction.Directory -> {
                            copyText(context, "path", stat.path)
                            context.showToast(Strings.filePreviewDirCantPreview())
                        }
                        FileOpenAction.Image -> {
                            viewingImage = FileImage(stat.path, stat.mtime, stat.size)
                        }
                        FileOpenAction.Audio,
                        FileOpenAction.Video -> {
                            openMedia =
                                MediaPreviewTarget(
                                    title = stat.name,
                                    backend = currentBackend,
                                    path = stat.path,
                                    isVideo = action == FileOpenAction.Video,
                                    size = stat.size,
                                    mtime = stat.mtime,
                                    mime = FileExport.normalizeMimeType(stat.mime, stat.name),
                                )
                        }
                        FileOpenAction.Document -> {
                            openDocument =
                                RemoteDocumentTarget(
                                    title = stat.name,
                                    backend = currentBackend,
                                    path = stat.path,
                                    size = stat.size,
                                    kind = stat.kind,
                                    mime = stat.mime,
                                    startLine = target.startLine,
                                    endLine = target.endLine,
                                )
                        }
                        FileOpenAction.Csv -> {
                            openCsv =
                                CsvPreviewTarget(
                                    title = stat.name,
                                    backend = currentBackend,
                                    path = stat.path,
                                    size = stat.size,
                                    mime = FileExport.normalizeMimeType(stat.mime, stat.name),
                                )
                        }
                        FileOpenAction.Html -> {
                            openHtml =
                                HtmlPreviewTarget(
                                    title = stat.name,
                                    backend = currentBackend,
                                    path = stat.path,
                                    size = stat.size,
                                    mtime = stat.mtime,
                                )
                        }
                        FileOpenAction.Pdf -> {
                            openPdf =
                                PdfPreviewTarget(
                                    title = stat.name,
                                    backend = currentBackend,
                                    path = stat.path,
                                    size = stat.size,
                                    mtime = stat.mtime,
                                )
                        }
                        FileOpenAction.Archive -> {
                            openArchive =
                                ArchivePreviewTarget(
                                    title = stat.name,
                                    backend = currentBackend,
                                    path = stat.path,
                                    size = stat.size,
                                    mtime = stat.mtime,
                                    mime = FileExport.normalizeMimeType(stat.mime, stat.name),
                                )
                        }
                        is FileOpenAction.ConfirmDownload -> {
                            promptDownload(
                                backend = currentBackend,
                                path = stat.path,
                                name = stat.name,
                                size = stat.size,
                                mime = FileExport.normalizeMimeType(stat.mime, stat.name),
                                tooLargeForPreview = action.tooLargeForPreview,
                                mtime = stat.mtime,
                            )
                        }
                    }
                }
        }
    }

    fun openWebEmbed(path: String, title: String, isFragment: Boolean) {
        val currentBackend = backend
        if (currentBackend.isBlank() || path.isBlank()) {
            context.showToast(Strings.filePreviewStatFailed(Strings.sshNoResponse()), long = true)
            return
        }
        val fallbackName = path.substringAfterLast('/').substringAfterLast('\\')
        openHtml =
            HtmlPreviewTarget(
                title = title.ifBlank { fallbackName },
                backend = currentBackend,
                path = path,
                isFragment = isFragment,
            )
    }

    fun openImage(ref: ImageRef) {
        viewingImage = ref
    }

    fun openDocument(target: RemoteDocumentTarget) {
        openDocument = target
    }

    fun openHtml(target: HtmlPreviewTarget) {
        openHtml = target
    }

    fun openPdf(target: PdfPreviewTarget) {
        openPdf = target
    }

    fun openMedia(target: MediaPreviewTarget) {
        openMedia = target
    }

    fun openCsv(target: CsvPreviewTarget) {
        openCsv = target
    }

    fun openArchive(target: ArchivePreviewTarget) {
        openArchive = target
    }

    fun promptDownload(
        backend: String,
        path: String,
        name: String,
        size: Long,
        mime: String,
        tooLargeForPreview: Boolean,
        mtime: Long = 0L,
    ) {
        pendingDownload =
            PendingDownloadTarget(
                backend = backend,
                path = path,
                name = name,
                size = size,
                mime = FileExport.normalizeMimeType(mime, name),
                tooLargeForPreview = tooLargeForPreview,
                mtime = mtime,
            )
    }
}

@Composable
internal fun rememberFilePreviewHost(backend: String, owner: Any = backend): FilePreviewHostState =
    androidx.compose.runtime.key(backend, owner) {
        val context = LocalContext.current
        val hub = LocalHubBridge.current
        val scope = rememberCoroutineScope()
        val exporter = rememberOptionalFileExporter()
        val state =
            remember(context, hub, scope, exporter) {
                FilePreviewHostState(
                    backend = backend,
                    context = context,
                    hub = hub,
                    scope = scope,
                    exporter = exporter,
                )
            }
        state
    }

private val ChatMarkdownImageRenderer: @Composable (ImageRef, Modifier) -> Unit = { ref, mod ->
    ChatImage(ref, mod)
}

/** 统一注入 Markdown 文件跳行、交互嵌入、内联本地图片渲染与 Mermaid 全屏看图所需的 CompositionLocals。 */
@Composable
internal fun ProvideFilePreviewMarkdownLocals(
    filePreview: FilePreviewHostState,
    linkBase: FileLinkBase,
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(
        LocalFilePreviewHost provides filePreview,
        LocalOpenFileLink provides filePreview::openFileLink,
        LocalOpenWebEmbed provides filePreview::openWebEmbed,
        LocalOpenImageViewer provides filePreview::openImage,
        LocalMarkdownImageRenderer provides ChatMarkdownImageRenderer,
        LocalFileLinkBase provides linkBase,
        content = content,
    )
}

@Composable
internal fun FilePreviewDialogs(state: FilePreviewHostState) {
    val pending = state.pendingDownload
    val summary =
        when {
            pending == null -> null
            pending.tooLargeForPreview ->
                Strings.fileDownloadTooLargeSummary(formatBytes(pending.size), pending.path)
            else ->
                Strings.fileDownloadConfirmSummary(
                    pending.name,
                    formatBytes(pending.size),
                    pending.path,
                )
        }
    val canDirectOpen = pending?.canOpenDirectly == true
    ConfirmDialog(
        show = pending != null,
        title = Strings.fileDownloadConfirmTitle(),
        summary = summary,
        secondaryText = if (canDirectOpen) Strings.fileSaveAsAction() else null,
        onSecondary =
            if (canDirectOpen) {
                {
                    val target = state.pendingDownload
                    state.pendingDownload = null
                    if (target != null) {
                        state.exporter?.saveRemoteFile(
                            backend = target.backend,
                            remotePath = target.path,
                            fileName = target.name,
                            mime = target.mime,
                        )
                    }
                }
            } else {
                null
            },
        confirmText =
            if (canDirectOpen) Strings.fileOpenDirectAction() else Strings.fileDownloadAction(),
        onConfirm = {
            val target = state.pendingDownload
            state.pendingDownload = null
            if (target != null) {
                if (target.canOpenDirectly) {
                    state.exporter?.openRemoteWithOtherApp(
                        backend = target.backend,
                        remotePath = target.path,
                        fileName = target.name,
                        mime = target.mime,
                        mtime = target.mtime,
                        size = target.size,
                    )
                } else {
                    state.exporter?.saveRemoteFile(
                        backend = target.backend,
                        remotePath = target.path,
                        fileName = target.name,
                        mime = target.mime,
                    )
                }
            }
        },
        onDismissRequest = { state.pendingDownload = null },
    )
}

@Composable
internal fun FilePreviewOverlays(state: FilePreviewHostState) {
    CompositionLocalProvider(
        LocalBackend provides state.backend,
        LocalFilePreviewHost provides state,
    ) {
        state.viewingImage?.let { ref ->
            ImageViewer(listOf(ref), 0) { state.viewingImage = null }
        }
        SlideInPage(state.openDocument, onBack = { state.openDocument = null }) { doc ->
            ArtifactDocumentPage(target = doc, onBack = { state.openDocument = null })
        }
        SlideInPage(state.openHtml, onBack = { state.openHtml = null }) { html ->
            HtmlPreviewPage(target = html, onBack = { state.openHtml = null })
        }
        SlideInPage(state.openPdf, onBack = { state.openPdf = null }) { pdf ->
            PdfPreviewPage(target = pdf, onBack = { state.openPdf = null })
        }
        SlideInPage(state.openMedia, onBack = { state.openMedia = null }) { media ->
            MediaPreviewPage(target = media, onBack = { state.openMedia = null })
        }
        SlideInPage(state.openCsv, onBack = { state.openCsv = null }) { csv ->
            CsvPreviewPage(target = csv, onBack = { state.openCsv = null })
        }
        SlideInPage(state.openArchive, onBack = { state.openArchive = null }) { archive ->
            ArchivePreviewPage(target = archive, onBack = { state.openArchive = null })
        }
    }
}
