package com.dzshzx.zeta.ui.chat

import android.content.Context
import android.widget.Toast
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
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
import com.dzshzx.zeta.ui.SlideInPageStack
import com.dzshzx.zeta.ui.app.FileExporter
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.SettledPageSet
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.LocalScaffoldExtraDialogs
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

/** 预览宿主内 12 类全屏滑入子页的槽位标识，每类在栈中至多占一槽，按打开顺序排定 Z-order。 */
internal enum class PreviewKind {
    FileActivity,
    Document,
    Html,
    Pdf,
    Media,
    Csv,
    Archive,
    Diff,
    MultiDiff,
    Terminal,
    Table,
    Math,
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
    var pendingDownload: PendingDownloadTarget? by mutableStateOf(null)

    internal var stackPages by mutableStateOf<List<PreviewKind>>(emptyList())
        private set

    internal var shownPages by mutableStateOf<List<PreviewKind>>(emptyList())
        private set

    internal val settledOpaquePages = SettledPageSet<PreviewKind>()

    private val activePayloads = Array(PreviewKind.entries.size) { mutableStateOf<Any?>(null) }
    private val exitingPayloads = Array(PreviewKind.entries.size) { mutableStateOf<Any?>(null) }

    var openDocument: RemoteDocumentTarget?
        get() = activePayload(PreviewKind.Document)
        set(value) = setPayload(PreviewKind.Document, value)

    var openHtml: HtmlPreviewTarget?
        get() = activePayload(PreviewKind.Html)
        set(value) = setPayload(PreviewKind.Html, value)

    var openPdf: PdfPreviewTarget?
        get() = activePayload(PreviewKind.Pdf)
        set(value) = setPayload(PreviewKind.Pdf, value)

    var openMedia: MediaPreviewTarget?
        get() = activePayload(PreviewKind.Media)
        set(value) = setPayload(PreviewKind.Media, value)

    var openCsv: CsvPreviewTarget?
        get() = activePayload(PreviewKind.Csv)
        set(value) = setPayload(PreviewKind.Csv, value)

    var openArchive: ArchivePreviewTarget?
        get() = activePayload(PreviewKind.Archive)
        set(value) = setPayload(PreviewKind.Archive, value)

    var openDiff: FileDiff?
        get() = activePayload(PreviewKind.Diff)
        set(value) = setPayload(PreviewKind.Diff, value)

    var openMultiDiff: MultiFileDiffTarget?
        get() = activePayload(PreviewKind.MultiDiff)
        set(value) = setPayload(PreviewKind.MultiDiff, value)

    var openTerminal: ToolTerminalBlock?
        get() = activePayload(PreviewKind.Terminal)
        set(value) = setPayload(PreviewKind.Terminal, value)

    var openTable: MarkdownTable?
        get() = activePayload(PreviewKind.Table)
        set(value) = setPayload(PreviewKind.Table, value)

    var openMath: MarkdownMath?
        get() = activePayload(PreviewKind.Math)
        set(value) = setPayload(PreviewKind.Math, value)

    var openFileActivity: FileActivityPageTarget?
        get() = activePayload(PreviewKind.FileActivity)
        set(value) = setPayload(PreviewKind.FileActivity, value)

    private var probeJob: Job? = null

    val topStackKind: PreviewKind? by derivedStateOf { stackPages.lastOrNull() }

    /** `viewingImage` 走独立顶层 `Dialog`，淡入淡出期间不遮挡底层绘制，避免露黑。 */
    val occludesUnderlying: Boolean by derivedStateOf {
        settledOpaquePages.anySettledIn(stackPages)
    }

    val hasOverlayOpen: Boolean by derivedStateOf {
        stackPages.isNotEmpty() || viewingImage != null
    }

    val hasVisibleOverlay: Boolean by derivedStateOf { hasOverlayOpen || shownPages.isNotEmpty() }

    @Suppress("UNCHECKED_CAST")
    private fun <T : Any> activePayload(kind: PreviewKind): T? =
        activePayloads[kind.ordinal].value as? T

    @Suppress("UNCHECKED_CAST")
    internal fun <T : Any> displayPayload(kind: PreviewKind): T? =
        (activePayloads[kind.ordinal].value ?: exitingPayloads[kind.ordinal].value) as? T

    private fun setPayload(kind: PreviewKind, value: Any?) {
        val idx = kind.ordinal
        if (value == null) {
            val previous = activePayloads[idx].value
            if (previous != null) {
                activePayloads[idx].value = null
                if (kind in shownPages) {
                    exitingPayloads[idx].value = previous
                }
            }
            if (kind in stackPages) {
                stackPages = stackPages.filterNot { it == kind }
            }
        } else {
            if (exitingPayloads[idx].value != null) {
                exitingPayloads[idx].value = null
            }
            activePayloads[idx].value = value
            if (stackPages.lastOrNull() != kind) {
                stackPages = stackPages.filterNot { it == kind } + kind
            }
        }
    }

    internal fun closeKind(kind: PreviewKind) {
        setPayload(kind, null)
    }

    internal fun popTopStack() {
        stackPages.lastOrNull()?.let(::closeKind)
    }

    internal fun updateShownPages(order: List<PreviewKind>) {
        if (shownPages != order) shownPages = order
        for (kind in PreviewKind.entries) {
            val slot = exitingPayloads[kind.ordinal]
            if (slot.value != null && kind !in order) {
                slot.value = null
            }
        }
    }

    internal fun clearOverlayTracking() {
        shownPages = emptyList()
        for (slot in exitingPayloads) {
            if (slot.value != null) slot.value = null
        }
        settledOpaquePages.retainOnly(emptyList())
    }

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

/** 为全屏子页按可见性与顶层状态单挂文件下载确认框，并始终覆写 [LocalScaffoldExtraDialogs] 防止外层透传。 */
@Composable
internal fun ProvideFilePreviewScaffoldDialogs(
    filePreview: FilePreviewHostState?,
    enabled: () -> Boolean = { filePreview != null && !filePreview.hasVisibleOverlay },
    content: @Composable () -> Unit,
) {
    val extraDialogs: (@Composable () -> Unit)? =
        remember(filePreview) {
            filePreview?.let { host -> @Composable { FilePreviewDialogs(host) } }
        }
    val showExtraDialogs =
        extraDialogs != null && !LocalPageLeaving.current && !LocalPageOccluded.current && enabled()
    CompositionLocalProvider(
        LocalScaffoldExtraDialogs provides if (showExtraDialogs) extraDialogs else null,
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

@Composable
internal fun FilePreviewOverlays(state: FilePreviewHostState) {
    androidx.compose.runtime.key(state) {
        DisposableEffect(state) { onDispose { state.clearOverlayTracking() } }
        LaunchedEffect(state.stackPages) { state.settledOpaquePages.retainOnly(state.stackPages) }
        CompositionLocalProvider(LocalBackend provides state.backend) {
            // 常驻组合 SlideInPageStack（严禁用 if 包裹），避免首次打开被误判为进程恢复而跳过滑入动画。
            SlideInPageStack(
                pages = state.stackPages,
                onBack = state::popTopStack,
                onSettledChange = state.settledOpaquePages::setSettled,
                onShownChange = state::updateShownPages,
            ) { kind ->
                ProvideFilePreviewScaffoldDialogs(
                    filePreview = state,
                    enabled = { kind == state.topStackKind },
                ) {
                    PreviewKindContent(state = state, kind = kind)
                }
            }
            state.viewingImage?.let { ref ->
                ImageViewer(listOf(ref), 0) { state.viewingImage = null }
            }
        }
    }
}

@Composable
private fun PreviewKindContent(state: FilePreviewHostState, kind: PreviewKind) {
    when (kind) {
        PreviewKind.FileActivity -> {
            val target = state.displayPayload<FileActivityPageTarget>(kind) ?: return
            androidx.compose.runtime.key(
                target.step.id,
                target.step.filePath,
                target.activity.kind,
            ) {
                FileActivityPage(target = target, onBack = { state.closeKind(kind) })
            }
        }
        PreviewKind.Document -> {
            val doc = state.displayPayload<RemoteDocumentTarget>(kind) ?: return
            ArtifactDocumentPage(target = doc, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Html -> {
            val html = state.displayPayload<HtmlPreviewTarget>(kind) ?: return
            HtmlPreviewPage(target = html, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Pdf -> {
            val pdf = state.displayPayload<PdfPreviewTarget>(kind) ?: return
            PdfPreviewPage(target = pdf, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Media -> {
            val media = state.displayPayload<MediaPreviewTarget>(kind) ?: return
            MediaPreviewPage(target = media, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Csv -> {
            val csv = state.displayPayload<CsvPreviewTarget>(kind) ?: return
            CsvPreviewPage(target = csv, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Archive -> {
            val archive = state.displayPayload<ArchivePreviewTarget>(kind) ?: return
            ArchivePreviewPage(target = archive, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Diff -> {
            val diff = state.displayPayload<FileDiff>(kind) ?: return
            DiffPreviewPage(diff = diff, onBack = { state.closeKind(kind) })
        }
        PreviewKind.MultiDiff -> {
            val multi = state.displayPayload<MultiFileDiffTarget>(kind) ?: return
            androidx.compose.runtime.key(multi) {
                MultiFileDiffPage(target = multi, onBack = { state.closeKind(kind) })
            }
        }
        PreviewKind.Terminal -> {
            val term = state.displayPayload<ToolTerminalBlock>(kind) ?: return
            TerminalFullScreenPage(terminal = term, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Table -> {
            val table = state.displayPayload<MarkdownTable>(kind) ?: return
            TableFullScreenPage(table = table, onBack = { state.closeKind(kind) })
        }
        PreviewKind.Math -> {
            val math = state.displayPayload<MarkdownMath>(kind) ?: return
            MathFullScreenPage(math = math, onBack = { state.closeKind(kind) })
        }
    }
}
