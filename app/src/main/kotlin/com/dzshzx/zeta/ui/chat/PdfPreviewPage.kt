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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.floatingShadow
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import java.io.File
import java.util.BitSet
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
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
    val localFile: File? = null,
)

/** 一份打开的 PDF。[PdfRenderer] 同一时刻只能打开一页，只由 [PdfRenderSession] 持锁调用。 */
internal interface PdfPageSource {
    val pageCount: Int

    /** 第 [page] 页的宽高比。 */
    fun ratio(page: Int): Float

    fun render(page: Int, widthPx: Int): Bitmap

    fun close()
}

private fun closeQuietly(target: AutoCloseable) {
    try {
        target.close()
    } catch (_: Throwable) {}
}

private class PdfRendererSource(
    private val pfd: ParcelFileDescriptor,
    private val renderer: PdfRenderer,
) : PdfPageSource {
    override val pageCount: Int = renderer.pageCount

    override fun ratio(page: Int): Float =
        renderer.openPage(page).use {
            it.width.toFloat().coerceAtLeast(1f) / it.height.toFloat().coerceAtLeast(1f)
        }

    override fun render(page: Int, widthPx: Int): Bitmap =
        renderer.openPage(page).use {
            val pw = it.width.coerceAtLeast(1)
            val ph = it.height.coerceAtLeast(1)
            var outW = widthPx
            var outH = (outW.toLong() * ph / pw).toInt().coerceAtLeast(1)
            if (outH > MAX_BITMAP_HEIGHT_PX) {
                outH = MAX_BITMAP_HEIGHT_PX
                outW = (outH.toLong() * pw / ph).toInt().coerceAtLeast(1)
            }
            val bitmap = Bitmap.createBitmap(outW, outH, Bitmap.Config.ARGB_8888)
            bitmap.eraseColor(AndroidColor.WHITE)
            it.render(bitmap, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
            bitmap
        }

    override fun close() {
        closeQuietly(renderer)
        closeQuietly(pfd)
    }

    private companion object {
        const val MAX_BITMAP_HEIGHT_PX = 3400
    }
}

private data class PdfPageCacheKey(val pageIndex: Int, val widthPx: Int)

/**
 * 打开着的 PDF：按页渲染、缓存位图，并在后台逐页量尺寸。
 *
 * 打开时只量第一页，其余各页先按它的宽高比占位，[measure] 量到后由界面经 [setRatio] 换上真实的。构造会读第一页，阻塞；第一页都打不开时抛出。
 */
internal class PdfRenderSession(val file: File, private val source: PdfPageSource) {
    val pageCount: Int = source.pageCount

    private val ratios =
        if (pageCount == 0) emptyArray()
        else source.ratio(0).let { first -> Array(pageCount) { mutableFloatStateOf(first) } }

    private val mutex = Mutex()
    private var closed = false
    private val cache =
        object : LruCache<PdfPageCacheKey, Bitmap>(CACHE_MAX_BYTES) {
            override fun sizeOf(key: PdfPageCacheKey, value: Bitmap): Int =
                value.allocationByteCount
        }

    /** 第 [page] 页当前用来排版的宽高比，量到之前是估计值。 */
    fun ratio(page: Int): Float = ratios[page].floatValue

    fun setRatio(page: Int, ratio: Float) {
        ratios[page].floatValue = ratio
    }

    /** 量 [pages] 这几页的宽高比，量不出的那页为 null；会话已关闭时返回 null。 */
    suspend fun measure(pages: List<Int>): List<Float?>? =
        withContext(Dispatchers.IO) {
            mutex.withLock {
                if (closed) null else pages.map { runCatching { source.ratio(it) }.getOrNull() }
            }
        }

    suspend fun renderPage(pageIndex: Int, targetWidthPx: Int): Bitmap? {
        val key = PdfPageCacheKey(pageIndex, targetWidthPx.coerceIn(120, MAX_BITMAP_WIDTH_PX))
        cache.get(key)?.let {
            return it
        }
        return withContext(Dispatchers.IO) {
            mutex.withLock {
                if (closed || pageIndex !in 0 until pageCount) return@withLock null
                cache.get(key) ?: source.render(pageIndex, key.widthPx).also { cache.put(key, it) }
            }
        }
    }

    /** 等正在进行的渲染或测量结束后关闭，之后的请求都落空。 */
    suspend fun close() {
        mutex.withLock {
            if (closed) return
            closed = true
            cache.evictAll()
            source.close()
        }
    }

    private companion object {
        const val CACHE_MAX_BYTES = 36 * 1024 * 1024
        const val MAX_BITMAP_WIDTH_PX = 2400
    }
}

/** 还没量过的页里离 [around] 最近的至多 [limit] 页，一样近时先要后面的。 */
internal fun nearestUnmeasuredPages(
    measured: BitSet,
    pageCount: Int,
    around: Int,
    limit: Int,
): List<Int> {
    val pages = ArrayList<Int>(limit)
    var down = measured.nextClearBit(around)
    var up = if (around > 0) measured.previousClearBit(around - 1) else -1
    while (pages.size < limit && (down < pageCount || up >= 0)) {
        if (down < pageCount && (up < 0 || down - around <= around - up)) {
            pages += down
            down = measured.nextClearBit(down + 1)
        } else {
            pages += up
            up = if (up > 0) measured.previousClearBit(up - 1) else -1
        }
    }
    return pages
}

/** 一次持锁量几页：少了来回切线程，多了会让正等着的渲染久等。 */
private const val MEASURE_BATCH = 4

/** 从当前看的位置往两头量完所有页。每量到一页调 [apply]，在调用方的线程上。 */
internal suspend fun PdfRenderSession.measureAllPages(
    around: () -> Int,
    apply: (page: Int, ratio: Float) -> Unit,
) {
    val measured = BitSet(pageCount)
    if (pageCount > 0) measured.set(0)
    while (true) {
        val pages = nearestUnmeasuredPages(measured, pageCount, around(), MEASURE_BATCH)
        if (pages.isEmpty()) return
        val ratios = measure(pages) ?: return
        pages.forEachIndexed { index, page ->
            measured.set(page)
            ratios[index]?.let { apply(page, it) }
        }
    }
}

private fun pdfPageHeight(widthPx: Int, ratio: Float): Int =
    (widthPx / ratio.coerceIn(0.25f, 4f)).roundToInt().coerceAtLeast(1)

/**
 * 换上量到的宽高比，正在看的内容不动：视口上沿切着的那一页变高或变矮时，列表跟着滚同样的距离，让它的下沿和后面的页留在原处。 别的页不用管，列表以上沿这一页定位， 它前面的页变了也不影响它。
 */
internal fun LazyListState.applyPageRatio(
    session: PdfRenderSession,
    page: Int,
    ratio: Float,
    pageWidthPx: Int,
) {
    val before = pdfPageHeight(pageWidthPx, session.ratio(page))
    session.setRatio(page, ratio)
    val grown = pdfPageHeight(pageWidthPx, session.ratio(page)) - before
    if (grown == 0 || page != firstVisibleItemIndex || firstVisibleItemScrollOffset == 0) return
    // 先让列表知道这一页的尺寸变了，滚动时才按新高度排；这个滚动不打断正在进行的惯性滑动
    Snapshot.sendApplyNotifications()
    dispatchRawDelta(grown.toFloat())
}

@Composable
internal fun PdfPreviewPage(target: PdfPreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()

    val load =
        rememberPreviewLoad(target, release = PdfRenderSession::close) {
            openPdfSession(context, hub, target)
        }
    val ready = load.ready
    val listState = rememberLazyListState()
    val hScroll = rememberScrollState()
    val pageCount = ready?.pageCount ?: 0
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
    val activeFile = ready?.file ?: (load.state as? PreviewState.Failed)?.file

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            FilePreviewMenu {
                copyPath(target.path)
                if (activeFile != null && activeFile.isFile) {
                    export(
                        openIcon = MiuixSymbolIcons.GeneratePdf,
                        onSaveLocal = {
                            val name =
                                FileExport.safeDownloadName(
                                        target.path.ifBlank { pageTitle },
                                        fallback = "document.pdf",
                                    )
                                    .let { if (it.contains('.')) it else "$it.pdf" }
                            exporter?.saveLocalFile(activeFile, name, "application/pdf")
                        },
                        onOpenOther = {
                            exporter?.openLocalWithOtherApp(activeFile, "application/pdf")
                        },
                        onShare = {
                            exporter?.shareLocalFile(activeFile, "application/pdf", pageTitle)
                        },
                    )
                }
            }
        },
    ) { scope ->
        PreviewLoadBody(
            load,
            scope.contentPadding,
            onOpenOther = { exporter?.openLocalWithOtherApp(it, "application/pdf") },
        ) { session ->
            if (session.pageCount <= 0) {
                PageMessage(
                    message = Strings.filePreviewPdfEmpty(),
                    modifier = Modifier.padding(scope.contentPadding),
                )
            } else {
                PdfPagesViewport(
                    session = session,
                    listState = listState,
                    hScroll = hScroll,
                    contentPadding = scope.contentPadding,
                )
            }
        }
    }
}

@Composable
internal fun PdfPagesViewport(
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
        val pageWidthPx by rememberUpdatedState(with(density) { pageWidthDp.roundToPx() })
        LaunchedEffect(session, listState) {
            session.measureAllPages(around = { listState.firstVisibleItemIndex }) { page, ratio ->
                listState.applyPageRatio(session, page, ratio, pageWidthPx)
            }
        }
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
                modifier = Modifier.width(viewportWidth * scale).fillMaxHeight().miuixPageScroll(),
                contentPadding = contentPadding,
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Md),
            ) {
                items(
                    count = session.pageCount,
                    key = { index -> index },
                    contentType = { "pdf_page" },
                ) { pageIndex ->
                    PdfPageCard(
                        session = session,
                        pageIndex = pageIndex,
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
            modifier
                // 在排版时读宽高比：量到真实尺寸后只重排，不重组整页
                .layout { measurable, constraints ->
                    val width = constraints.maxWidth
                    val height = pdfPageHeight(width, session.ratio(pageIndex))
                    val placeable = measurable.measure(Constraints.fixed(width, height))
                    layout(width, height) { placeable.place(0, 0) }
                }
                .floatingShadow(RectangleShape, ZetaElevation.Capsule)
                .background(Color.White),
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
): PreviewState<PdfRenderSession> =
    openPreviewFile(
        context = context,
        hub = hub,
        localFile = target.localFile,
        backend = target.backend,
        path = target.path,
        mtime = target.mtime,
        size = target.size,
        open = ::openPdfFile,
    )

private fun openPdfFile(file: File): PreviewState<PdfRenderSession> = runCatching {
    val pfd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
    val source = runCatching {
        PdfRendererSource(pfd, PdfRenderer(pfd))
    }
        .onFailure { closeQuietly(pfd) }
        .getOrThrow()
    val session = runCatching {
        PdfRenderSession(file, source)
    }
        .onFailure { source.close() }
        .getOrThrow()
    PreviewState.Ready(session)
}
    .getOrElse { PreviewState.Failed(Strings.filePreviewPdfLoadFailed(), file) }
