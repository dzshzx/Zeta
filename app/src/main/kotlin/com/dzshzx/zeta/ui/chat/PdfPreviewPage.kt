package com.dzshzx.zeta.ui.chat

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Color as AndroidColor
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.invalidateBackdropOnLayoutChange
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.scrollableBlurBlocked
import com.dzshzx.zeta.ui.components.miuix.scrollableBlurPositionKey
import java.io.File
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
data class PdfPreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val mtime: Long = 0L,
)

private data class PdfPageCacheKey(val pageIndex: Int, val widthPx: Int)

private class PdfRenderSession(
    val file: File,
    private val pfd: ParcelFileDescriptor,
    private val renderer: PdfRenderer,
    val pageRatios: List<Float>,
) {
    val pageCount: Int
        get() = pageRatios.size

    private val mutex = Mutex()
    private var closed = false
    private val cache =
        object : LruCache<PdfPageCacheKey, Bitmap>(CACHE_MAX_BYTES) {
            override fun sizeOf(key: PdfPageCacheKey, value: Bitmap): Int =
                value.allocationByteCount
        }

    suspend fun renderPage(pageIndex: Int, targetWidthPx: Int): Bitmap? {
        val clampedWidth = targetWidthPx.coerceIn(120, MAX_BITMAP_WIDTH_PX)
        val key = PdfPageCacheKey(pageIndex, clampedWidth)
        cache.get(key)?.let {
            return it
        }
        return withContext(Dispatchers.IO) {
            mutex.withLock {
                if (closed || pageIndex !in 0 until renderer.pageCount) return@withLock null
                cache.get(key)?.let {
                    return@withLock it
                }
                renderer.openPage(pageIndex).use { page ->
                    val pw = page.width.coerceAtLeast(1)
                    val ph = page.height.coerceAtLeast(1)
                    var outW = clampedWidth
                    var outH = (outW.toLong() * ph / pw).toInt().coerceAtLeast(1)
                    if (outH > MAX_BITMAP_HEIGHT_PX) {
                        outH = MAX_BITMAP_HEIGHT_PX
                        outW = (outH.toLong() * pw / ph).toInt().coerceAtLeast(1)
                    }
                    val bitmap = Bitmap.createBitmap(outW, outH, Bitmap.Config.ARGB_8888)
                    bitmap.eraseColor(AndroidColor.WHITE)
                    page.render(bitmap, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                    cache.put(key, bitmap)
                    bitmap
                }
            }
        }
    }

    suspend fun close() {
        mutex.withLock {
            if (closed) return
            closed = true
            cache.evictAll()
            closeQuietly()
        }
    }

    private fun closeQuietly() {
        try {
            renderer.close()
        } catch (_: Throwable) {}
        try {
            pfd.close()
        } catch (_: Throwable) {}
    }

    companion object {
        private const val CACHE_MAX_BYTES = 36 * 1024 * 1024
        private const val MAX_BITMAP_WIDTH_PX = 2400
        private const val MAX_BITMAP_HEIGHT_PX = 3400
    }
}

private sealed interface PdfLoadState {
    data object Loading : PdfLoadState

    data class Failed(val file: File?, val reason: String) : PdfLoadState

    data class Ready(val session: PdfRenderSession) : PdfLoadState
}

@Composable
internal fun PdfPreviewPage(target: PdfPreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()

    var retryKey by remember(target.backend, target.path, target.mtime) { mutableIntStateOf(0) }
    val state by
        produceState<PdfLoadState>(
            PdfLoadState.Loading,
            target.backend,
            target.path,
            target.mtime,
            target.size,
            retryKey,
        ) {
            value = PdfLoadState.Loading
            withContext(Dispatchers.IO) {
                val loaded = openPdfSession(context, hub, target)
                try {
                    value = loaded
                    if (loaded is PdfLoadState.Ready) awaitCancellation()
                } finally {
                    if (loaded is PdfLoadState.Ready)
                        withContext(NonCancellable) { loaded.session.close() }
                }
            }
        }

    val ready = state as? PdfLoadState.Ready
    val listState = rememberLazyListState()
    val hScroll = rememberScrollState()
    val pageCount = ready?.session?.pageCount ?: 0
    val currentPage by
        remember(listState, pageCount) {
            derivedStateOf { computeCurrentPage(listState, pageCount) }
        }
    val scrolled by
        remember(ready, listState) {
            derivedStateOf { ready != null && listState.canScrollBackward }
        }

    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val subtitle =
        if (ready != null && pageCount > 0) {
            Strings.filePreviewPdfPageCounter(currentPage, pageCount)
        } else {
            ""
        }
    val activeFile = ready?.session?.file ?: (state as? PdfLoadState.Failed)?.file

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        blurBlocked = {
            scrollableBlurBlocked(
                usesLazyList = true,
                listState = listState,
                verticalScroll = hScroll,
            )
        },
        blurExtraKey = {
            Triple(
                state,
                currentPage,
                scrollableBlurPositionKey(
                    usesLazyList = true,
                    listState = listState,
                    verticalScroll = hScroll,
                ),
            )
        },
        actions = {
            PdfPreviewTopBarMenu(
                target = target,
                file = activeFile,
                pageTitle = pageTitle,
                onSaveLocal = { pdfFile ->
                    val name =
                        FileExport.safeDownloadName(
                                target.path.ifBlank { pageTitle },
                                fallback = "document.pdf",
                            )
                            .let { if (it.contains('.')) it else "$it.pdf" }
                    exporter?.saveLocalFile(pdfFile, name, "application/pdf")
                },
                onOpenOther = { pdfFile ->
                    exporter?.openLocalWithOtherApp(pdfFile, "application/pdf")
                },
                onShare = { pdfFile ->
                    exporter?.shareLocalFile(pdfFile, "application/pdf", pageTitle)
                },
            )
        },
    ) { scope ->
        when (val current = state) {
            PdfLoadState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is PdfLoadState.Failed ->
                PageMessage(
                    message = current.reason,
                    modifier = Modifier.padding(scope.contentPadding),
                ) {
                    val failedFile = current.file
                    if (failedFile != null && failedFile.isFile) {
                        ButtonBar(
                            ButtonBarAction(Strings.commonRetry()) { retryKey += 1 },
                            ButtonBarAction(
                                Strings.fileOpenWithOtherApp(),
                                role = ButtonRole.Primary,
                            ) {
                                exporter?.openLocalWithOtherApp(failedFile, "application/pdf")
                            },
                        )
                    } else {
                        ButtonBar(
                            ButtonBarAction(Strings.commonRetry(), role = ButtonRole.Primary) {
                                retryKey += 1
                            },
                        )
                    }
                }
            is PdfLoadState.Ready -> {
                if (current.session.pageCount <= 0) {
                    PageMessage(
                        message = Strings.filePreviewPdfEmpty(),
                        modifier = Modifier.padding(scope.contentPadding),
                    )
                } else {
                    PdfPagesViewport(
                        session = current.session,
                        listState = listState,
                        hScroll = hScroll,
                        contentPadding = scope.contentPadding,
                    )
                }
            }
        }
    }
}

@Composable
private fun PdfPagesViewport(
    session: PdfRenderSession,
    listState: LazyListState,
    hScroll: androidx.compose.foundation.ScrollState,
    contentPadding: PaddingValues,
) {
    var scale by remember(session) { mutableFloatStateOf(1f) }
    val density = LocalDensity.current

    BoxWithConstraints(
        modifier =
            Modifier.fillMaxSize()
                .pointerInput(session) {
                    pdfPinchGestures(
                        getScale = { scale },
                        setScale = { next -> scale = next.coerceIn(1f, 3f) },
                    )
                }
                .pointerInput(session) {
                    detectTapGestures(
                        onDoubleTap = { scale = if (scale > 1.05f) 1f else 2f },
                    )
                },
    ) {
        val viewportWidth = maxWidth
        val horizontalSidePadding = 16.dp
        val pageWidthDp = (viewportWidth - horizontalSidePadding * 2).coerceAtLeast(120.dp) * scale
        val renderScaleBucket =
            when {
                scale >= 2.15f -> 2.5f
                scale >= 1.65f -> 2.0f
                scale >= 1.2f -> 1.5f
                else -> 1.0f
            }
        val targetWidthPx =
            with(density) {
                (((viewportWidth - horizontalSidePadding * 2).coerceAtLeast(120.dp) *
                            renderScaleBucket)
                        .toPx())
                    .roundToInt()
            }

        Box(
            modifier = Modifier.fillMaxSize().horizontalScroll(hScroll, enabled = scale > 1.02f),
        ) {
            LazyColumn(
                state = listState,
                modifier =
                    Modifier.width(viewportWidth * scale)
                        .fillMaxHeight()
                        .miuixPageScroll()
                        .invalidateBackdropOnLayoutChange(listState),
                contentPadding = contentPadding,
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                items(
                    count = session.pageCount,
                    key = { index -> index },
                ) { pageIndex ->
                    val ratio = session.pageRatios.getOrElse(pageIndex) { 0.707f }
                    PdfPageCard(
                        session = session,
                        pageIndex = pageIndex,
                        ratio = ratio,
                        targetWidthPx = targetWidthPx,
                        modifier = Modifier.width(pageWidthDp),
                    )
                }
            }
        }
    }
}

@Composable
private fun PdfPageCard(
    session: PdfRenderSession,
    pageIndex: Int,
    ratio: Float,
    targetWidthPx: Int,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    var bitmap by remember(session, pageIndex) { mutableStateOf<Bitmap?>(null) }

    var failed by remember(session, pageIndex, targetWidthPx) { mutableStateOf(false) }
    LaunchedEffect(session, pageIndex, targetWidthPx) {
        try {
            val rendered = session.renderPage(pageIndex, targetWidthPx)
            if (rendered != null) bitmap = rendered
        } catch (err: CancellationException) {
            throw err
        } catch (_: Exception) {
            failed = true
        }
    }

    Box(
        modifier =
            modifier.aspectRatio(ratio.coerceIn(0.25f, 4f)).shadow(2.dp).background(Color.White),
        contentAlignment = Alignment.Center,
    ) {
        val currentBitmap = bitmap
        if (currentBitmap != null) {
            Image(
                bitmap = currentBitmap.asImageBitmap(),
                contentDescription =
                    Strings.filePreviewPdfPageCounter(pageIndex + 1, session.pageCount),
                contentScale = ContentScale.Fit,
                modifier = Modifier.fillMaxSize(),
            )
        } else {
            Box(
                Modifier.fillMaxSize().background(colors.surfaceContainer),
                contentAlignment = Alignment.Center,
            ) {
                if (failed)
                    PageMessage(
                        message = Strings.filePreviewPdfLoadFailed(),
                        modifier = Modifier.fillMaxSize(),
                    )
                else LoadingPlaceholder(fill = false)
            }
        }
    }
}

@Composable
private fun PdfPreviewTopBarMenu(
    target: PdfPreviewTarget,
    file: File?,
    pageTitle: String,
    onSaveLocal: (File) -> Unit,
    onOpenOther: (File) -> Unit,
    onShare: (File) -> Unit,
) {
    val context = LocalContext.current
    val items = buildList {
        if (target.path.isNotBlank()) {
            add(
                MenuItem(
                    text = Strings.chatCopyFilePath(),
                    icon = MiuixSymbolIcons.Copy,
                    onClick = { copyText(context, "path", target.path) },
                ),
            )
        }
        if (file != null && file.isFile) {
            add(
                MenuItem(
                    text = Strings.fileSaveToDevice(),
                    icon = MiuixSymbolIcons.Download,
                    onClick = { onSaveLocal(file) },
                ),
            )
            add(
                MenuItem(
                    text = Strings.fileOpenWithOtherApp(),
                    icon = MiuixSymbolIcons.GeneratePdf,
                    onClick = { onOpenOther(file) },
                ),
            )
            add(
                MenuItem(
                    text = Strings.chatShare(),
                    icon = MiuixSymbolIcons.Share,
                    onClick = { onShare(file) },
                ),
            )
        }
    }
    if (items.isNotEmpty()) TopBarMoreMenu(listOf(MenuEntry(items = items)))
}

private fun computeCurrentPage(listState: LazyListState, pageCount: Int): Int {
    if (pageCount <= 0) return 0
    val info = listState.layoutInfo
    val visible = info.visibleItemsInfo
    if (visible.isEmpty()) return (listState.firstVisibleItemIndex + 1).coerceIn(1, pageCount)
    val viewportCenter = (info.viewportStartOffset + info.viewportEndOffset) / 2
    val centered = visible.minByOrNull { item ->
        abs((item.offset + item.size / 2) - viewportCenter)
    }
    return ((centered?.index ?: listState.firstVisibleItemIndex) + 1).coerceIn(1, pageCount)
}

private suspend fun PointerInputScope.pdfPinchGestures(
    getScale: () -> Float,
    setScale: (Float) -> Unit,
) = awaitEachGesture {
    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
    var pinched = false
    do {
        val event = awaitPointerEvent(PointerEventPass.Initial)
        if (event.changes.count { it.pressed } >= 2) {
            val zoomChange = event.calculateZoom()
            if (zoomChange != 1f) {
                pinched = true
                setScale(getScale() * zoomChange)
            }
        }
        if (pinched) {
            event.changes.forEach { it.consume() }
        }
    } while (event.changes.any { it.pressed })
}

private fun openPdfSession(
    context: Context,
    hub: HubBridge?,
    target: PdfPreviewTarget,
): PdfLoadState {
    val files = hub?.files ?: return PdfLoadState.Failed(null, Strings.sshNoResponse())
    val file =
        PreviewFileCache.getOrDownload(
                context = context,
                files = files,
                backend = target.backend,
                path = target.path,
                mtime = target.mtime,
                size = target.size,
                limitBytes = MAX_PREVIEW_FILE_BYTES,
            )
            .getOrElse { err ->
                val reason = err.message?.takeIf { it.isNotBlank() } ?: err.javaClass.simpleName
                return PdfLoadState.Failed(null, Strings.filePreviewLoadFailed(reason))
            }

    return runCatching {
        val pfd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
        val renderer =
            try {
                PdfRenderer(pfd)
            } catch (err: Throwable) {
                try {
                    pfd.close()
                } catch (_: Throwable) {}
                throw err
            }
        val ratios =
            try {
                List(renderer.pageCount) { idx ->
                    renderer.openPage(idx).use { page ->
                        page.width.toFloat().coerceAtLeast(1f) /
                            page.height.toFloat().coerceAtLeast(1f)
                    }
                }
            } catch (err: Throwable) {
                try {
                    renderer.close()
                } catch (_: Throwable) {}
                try {
                    pfd.close()
                } catch (_: Throwable) {}
                throw err
            }
        PdfLoadState.Ready(PdfRenderSession(file, pfd, renderer, ratios))
    }
        .getOrElse { PdfLoadState.Failed(file, Strings.filePreviewPdfLoadFailed()) }
}
