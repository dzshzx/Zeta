package com.dzshzx.zeta.ui.chat

import android.content.Context
import android.widget.Toast
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.BoundedTextRead
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.ToolTerminalBlock
import com.dzshzx.zeta.core.classifyFileClickAction
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.fileBaseName
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.FileExporter
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.markdown.FileLinkBase
import com.dzshzx.zeta.ui.markdown.LocalFileLinkBase
import com.dzshzx.zeta.ui.markdown.LocalMarkdownImageRenderer
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.LocalOpenImageViewer
import com.dzshzx.zeta.ui.markdown.LocalOpenMathFullScreen
import com.dzshzx.zeta.ui.markdown.LocalOpenTableFullScreen
import com.dzshzx.zeta.ui.markdown.LocalOpenWebEmbed
import com.dzshzx.zeta.ui.markdown.MarkdownMath
import com.dzshzx.zeta.ui.markdown.MarkdownTable
import java.io.File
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

/** 待预览的文件；各类预览页只取自己用得到的字段。[localFile] 有值时直接读本地文件，不再按 [path] 下载。 */
internal class PreviewSource(
    val title: String,
    val path: String,
    val size: Long,
    val kind: String = "",
    val mime: String = "",
    val mtime: Long = 0L,
    val startLine: Int? = null,
    val endLine: Int? = null,
    val localFile: File? = null,
    val fallbackReadText: (() -> BoundedTextRead?)? = null,
)

internal data class FileActivityPageTarget(
    val step: ToolStep,
    val activity: FileActivity,
    val previewDetail: ToolDetailData? = null,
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
    var openMedia: MediaPreviewTarget? by mutableStateOf(null)
    var openCsv: CsvPreviewTarget? by mutableStateOf(null)
    var openArchive: ArchivePreviewTarget? by mutableStateOf(null)
    var openDiff: FileDiff? by mutableStateOf(null)
    var openMultiDiff: MultiFileDiffTarget? by mutableStateOf(null)
    var openTerminal: ToolTerminalBlock? by mutableStateOf(null)
    var openTable: MarkdownTable? by mutableStateOf(null)
    var openMath: MarkdownMath? by mutableStateOf(null)
    var openFileActivity: FileActivityPageTarget? by mutableStateOf(null)
    var pendingDownload: PendingDownloadTarget? by mutableStateOf(null)

    private var probeJob: Job? = null
    private val activeOverlays = mutableStateMapOf<String, PreviewOverlaySlot>()

    internal fun attachOverlay(key: String, slot: PreviewOverlaySlot) {
        activeOverlays[key] = slot
    }

    internal fun detachOverlay(key: String, slot: PreviewOverlaySlot) {
        if (activeOverlays[key] === slot) activeOverlays.remove(key)
    }

    val occludesUnderlying: Boolean
        get() =
            viewingImage != null ||
                activeOverlays.values.any {
                    it.isOpen() && it.transition.isSettledVisible && !it.scrubbing
                }

    val hasVisibleOverlay: Boolean
        get() =
            hasOverlayOpen || activeOverlays.values.any { it.transition.isVisibleOrTransitioning }

    val hasOverlayOpen: Boolean
        get() =
            viewingImage != null ||
                openDocument != null ||
                openHtml != null ||
                openPdf != null ||
                openMedia != null ||
                openCsv != null ||
                openArchive != null ||
                openDiff != null ||
                openMultiDiff != null ||
                openTerminal != null ||
                openTable != null ||
                openMath != null ||
                openFileActivity != null

    fun openFileLink(target: FileLinkTarget) {
        if (hub == null || backend.isBlank()) {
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
                    withContext(Dispatchers.IO) { hub.files.stat(backend, target.path) }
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
                        is FileOpenAction.ConfirmDownload ->
                            promptDownload(
                                path = stat.path,
                                name = stat.name,
                                size = stat.size,
                                mime = stat.mime,
                                tooLargeForPreview = action.tooLargeForPreview,
                                mtime = stat.mtime,
                            )
                        else ->
                            openPreview(
                                action,
                                PreviewSource(
                                    title = stat.name,
                                    path = stat.path,
                                    size = stat.size,
                                    kind = stat.kind,
                                    mime = stat.mime,
                                    mtime = stat.mtime,
                                    startLine = target.startLine,
                                    endLine = target.endLine,
                                ),
                            )
                    }
                }
        }
    }

    /** 打开 [action] 对应的预览页。目录、图片和需要先确认下载的文件没有预览页，返回 false，由调用方处理。 */
    fun openPreview(action: FileOpenAction, src: PreviewSource): Boolean {
        val mime = FileExport.normalizeMimeType(src.mime, src.title)
        when (action) {
            FileOpenAction.Document ->
                openDocument =
                    RemoteDocumentTarget(
                        title = src.title,
                        backend = backend,
                        path = src.path,
                        size = src.size,
                        kind = src.kind,
                        mime = src.mime,
                        startLine = src.startLine,
                        endLine = src.endLine,
                        localFile = src.localFile,
                    )
            FileOpenAction.Csv ->
                openCsv =
                    CsvPreviewTarget(
                        title = src.title,
                        backend = backend,
                        path = src.path,
                        size = src.size,
                        mime = mime,
                        localFile = src.localFile,
                        fallbackReadText = src.fallbackReadText,
                    )
            FileOpenAction.Html ->
                openHtml =
                    HtmlPreviewTarget(
                        title = src.title,
                        backend = backend,
                        path = src.path,
                        size = src.size,
                        mtime = src.mtime,
                        localFile = src.localFile,
                        fallbackReadText = src.fallbackReadText,
                    )
            FileOpenAction.Pdf ->
                openPdf =
                    PdfPreviewTarget(
                        title = src.title,
                        backend = backend,
                        path = src.path,
                        size = src.size,
                        mtime = src.mtime,
                        localFile = src.localFile,
                    )
            FileOpenAction.Audio,
            FileOpenAction.Video ->
                openMedia =
                    MediaPreviewTarget(
                        title = src.title,
                        backend = backend,
                        path = src.path,
                        isVideo = action == FileOpenAction.Video,
                        size = src.size,
                        mtime = src.mtime,
                        mime = mime,
                        localFile = src.localFile,
                    )
            FileOpenAction.Archive ->
                openArchive =
                    ArchivePreviewTarget(
                        title = src.title,
                        backend = backend,
                        path = src.path,
                        size = src.size,
                        mtime = src.mtime,
                        mime = mime,
                    )
            FileOpenAction.Directory,
            FileOpenAction.Image,
            is FileOpenAction.ConfirmDownload -> return false
        }
        return true
    }

    fun openWebEmbed(path: String, title: String) {
        if (backend.isBlank() || path.isBlank()) {
            context.showToast(Strings.filePreviewStatFailed(Strings.sshNoResponse()), long = true)
            return
        }
        openHtml =
            HtmlPreviewTarget(
                title = title.ifBlank { fileBaseName(path) },
                backend = backend,
                path = path,
            )
    }

    fun openImage(ref: ImageRef) {
        viewingImage = ref
    }

    fun takePendingDownload(): PendingDownloadTarget? = pendingDownload.also {
        pendingDownload = null
    }

    fun promptDownload(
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

/** [conversation] 里相对路径与 `~/` 的解析基准。 */
@Composable
internal fun rememberFileLinkBase(conversation: Conversation?): FileLinkBase {
    val cwd = conversation?.cwd.orEmpty()
    val home = LocalDeviceSettings.current.home(conversation?.backend.orEmpty()).orEmpty()
    return remember(cwd, home) { FileLinkBase(cwd, home) }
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
        LocalOpenTableFullScreen provides { filePreview.openTable = it },
        LocalOpenMathFullScreen provides { filePreview.openMath = it },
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
    fun save() {
        val target = state.takePendingDownload() ?: return
        state.exporter?.saveRemoteFile(
            backend = target.backend,
            remotePath = target.path,
            fileName = target.name,
            mime = target.mime,
        )
    }
    fun open() {
        val target = state.takePendingDownload() ?: return
        state.exporter?.openRemoteWithOtherApp(
            backend = target.backend,
            remotePath = target.path,
            fileName = target.name,
            mime = target.mime,
            mtime = target.mtime,
            size = target.size,
        )
    }
    ConfirmDialog(
        show = pending != null,
        title = Strings.fileDownloadConfirmTitle(),
        summary = summary,
        secondaryText = if (canDirectOpen) Strings.fileSaveAsAction() else null,
        onSecondary = if (canDirectOpen) ::save else null,
        confirmText =
            if (canDirectOpen) Strings.fileOpenDirectAction() else Strings.fileDownloadAction(),
        onConfirm = if (canDirectOpen) ::open else ::save,
        onDismissRequest = { state.pendingDownload = null },
    )
}

@Stable
internal class PreviewOverlaySlot(
    val transition: MutableTransitionState<Boolean>,
    val isOpen: () -> Boolean,
) {
    var scrubbing by mutableStateOf(false)
}

@Composable
private fun <T : Any> PreviewSlideInPage(
    host: FilePreviewHostState,
    key: String,
    value: () -> T?,
    onBack: () -> Unit,
    content: @Composable (T) -> Unit,
) {
    val current = value()
    val shown = rememberRetained(current)
    val transition = remember { MutableTransitionState(current != null) }
    transition.targetState = current != null
    val slot = remember(transition) { PreviewOverlaySlot(transition) { value() != null } }
    if (current != null || transition.isVisibleOrTransitioning) {
        DisposableEffect(host, key, slot) {
            host.attachOverlay(key, slot)
            onDispose {
                slot.scrubbing = false
                host.detachOverlay(key, slot)
            }
        }
    }
    SlideInPage(
        state = transition,
        onBack = onBack,
        onBackScrubChange = { slot.scrubbing = it },
    ) {
        shown?.let { content(it) }
    }
}

@Composable
internal fun FilePreviewOverlays(state: FilePreviewHostState) {
    androidx.compose.runtime.key(state) {
        CompositionLocalProvider(LocalBackend provides state.backend) {
            PreviewSlideInPage(
                host = state,
                key = "file_activity",
                value = { state.openFileActivity },
                onBack = { state.openFileActivity = null },
            ) { target ->
                androidx.compose.runtime.key(
                    target.step.id,
                    target.step.filePath,
                    target.activity.kind,
                ) {
                    FileActivityPage(target = target, onBack = { state.openFileActivity = null })
                }
            }
            state.viewingImage?.let { ref ->
                ImageViewer(listOf(ref), 0) { state.viewingImage = null }
            }
            PreviewSlideInPage(
                host = state,
                key = "document",
                value = { state.openDocument },
                onBack = { state.openDocument = null },
            ) { doc ->
                ArtifactDocumentPage(target = doc, onBack = { state.openDocument = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "html",
                value = { state.openHtml },
                onBack = { state.openHtml = null },
            ) { html ->
                HtmlPreviewPage(target = html, onBack = { state.openHtml = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "pdf",
                value = { state.openPdf },
                onBack = { state.openPdf = null },
            ) { pdf ->
                PdfPreviewPage(target = pdf, onBack = { state.openPdf = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "media",
                value = { state.openMedia },
                onBack = { state.openMedia = null },
            ) { media ->
                MediaPreviewPage(target = media, onBack = { state.openMedia = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "csv",
                value = { state.openCsv },
                onBack = { state.openCsv = null },
            ) { csv ->
                CsvPreviewPage(target = csv, onBack = { state.openCsv = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "archive",
                value = { state.openArchive },
                onBack = { state.openArchive = null },
            ) { archive ->
                ArchivePreviewPage(target = archive, onBack = { state.openArchive = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "diff",
                value = { state.openDiff },
                onBack = { state.openDiff = null },
            ) { diff ->
                DiffPreviewPage(diff = diff, onBack = { state.openDiff = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "multi_diff",
                value = { state.openMultiDiff },
                onBack = { state.openMultiDiff = null },
            ) { multi ->
                androidx.compose.runtime.key(multi) {
                    MultiFileDiffPage(target = multi, onBack = { state.openMultiDiff = null })
                }
            }
            PreviewSlideInPage(
                host = state,
                key = "terminal",
                value = { state.openTerminal },
                onBack = { state.openTerminal = null },
            ) { term ->
                TerminalFullScreenPage(terminal = term, onBack = { state.openTerminal = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "table",
                value = { state.openTable },
                onBack = { state.openTable = null },
            ) { table ->
                TableFullScreenPage(table = table, onBack = { state.openTable = null })
            }
            PreviewSlideInPage(
                host = state,
                key = "math",
                value = { state.openMath },
                onBack = { state.openMath = null },
            ) { math ->
                MathFullScreenPage(math = math, onBack = { state.openMath = null })
            }
        }
    }
}
