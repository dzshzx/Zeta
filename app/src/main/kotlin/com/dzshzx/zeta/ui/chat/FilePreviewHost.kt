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
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.classifyFileClickAction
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
)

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
    var pendingDownload: PendingDownloadTarget? by mutableStateOf(null)

    private var probeJob: Job? = null

    val hasOverlayOpen: Boolean
        get() = viewingImage != null || openDocument != null || openHtml != null || openPdf != null

    fun openFileLink(path: String) {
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
                    withContext(Dispatchers.IO) { bridge.files.stat(currentBackend, path) }
                } finally {
                    loadingHint.cancel()
                    loadingToast?.cancel()
                }
            result
                .onFailure { err ->
                    val reason = err.message?.takeIf { it.isNotBlank() } ?: err.javaClass.simpleName
                    context.showToast(Strings.filePreviewStatFailed(reason), long = true)
                }
                .onSuccess { stat ->
                    when (val action = classifyFileClickAction(stat)) {
                        FileOpenAction.Directory -> {
                            copyText(context, "path", stat.path)
                            context.showToast(Strings.filePreviewDirCantPreview())
                        }
                        FileOpenAction.Image -> {
                            viewingImage =
                                FileImage(
                                    path = stat.path,
                                    version = "${stat.mtime}:${stat.size}",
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
                        is FileOpenAction.ConfirmDownload -> {
                            promptDownload(
                                backend = currentBackend,
                                path = stat.path,
                                name = stat.name,
                                size = stat.size,
                                mime = FileExport.normalizeMimeType(stat.mime, stat.name),
                                tooLargeForPreview = action.tooLargeForPreview,
                            )
                        }
                    }
                }
        }
    }

    fun openHtml(target: HtmlPreviewTarget) {
        openHtml = target
    }

    fun openPdf(target: PdfPreviewTarget) {
        openPdf = target
    }

    fun promptDownload(
        backend: String,
        path: String,
        name: String,
        size: Long,
        mime: String,
        tooLargeForPreview: Boolean,
    ) {
        pendingDownload =
            PendingDownloadTarget(
                backend = backend,
                path = path,
                name = name,
                size = size,
                mime = FileExport.normalizeMimeType(mime, name),
                tooLargeForPreview = tooLargeForPreview,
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
    ConfirmDialog(
        show = pending != null,
        title = Strings.fileDownloadConfirmTitle(),
        summary = summary,
        confirmText = Strings.fileDownloadAction(),
        onConfirm = {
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
        },
        onDismissRequest = { state.pendingDownload = null },
    )
}

@Composable
internal fun FilePreviewOverlays(state: FilePreviewHostState) {
    CompositionLocalProvider(LocalBackend provides state.backend) {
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
    }
}
