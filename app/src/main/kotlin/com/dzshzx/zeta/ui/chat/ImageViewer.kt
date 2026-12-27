package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsBottomHeight
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.PagerState
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.dzshzx.zeta.core.ImageExport
import com.dzshzx.zeta.core.ImageOriginal
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.RemoteImage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.miuix.ActionPillGroup
import com.dzshzx.zeta.ui.components.miuix.BottomBarBandHeight
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.FloatingBarHost
import com.dzshzx.zeta.ui.components.miuix.FloatingPillHeight
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.bottomBarSurface
import com.dzshzx.zeta.ui.components.miuix.topBarScrim
import java.time.LocalDateTime
import kotlin.math.abs
import kotlinx.coroutines.flow.first
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.darkColorScheme

private const val BarScrimAlpha = 0.7f

/**
 * 全屏看图，照 ColorOS 相册的看图页：黑底铺满整屏，状态栏和导航栏透明、图标浅色。上面盖两条栏：顶上是玻璃
 * 顶栏（返回钮，多张时标题是第几张），底部是装着保存到相册、分享两项的玻璃胶囊，多张时上方是圆点页码；两条栏后面都是往图片中间渐渐淡掉的暗色渐变，
 * 没有分明的边。点一下图两条栏一起淡出或淡入，打开时露着；双指缩放（能缩到比铺满屏幕小）、双击放大或还原、放大后拖动；左右滑换一张，放大时不翻页。不管外面是浅色还是深色， 里面都用 Miuix
 * 的深色配色。进出都淡入淡出，关掉时把停在第几张交给 [onDismiss]。
 */
@Composable
fun ImageViewer(refs: List<ImageRef>, start: Int, onDismiss: (Int) -> Unit) {
    if (refs.isEmpty()) {
        LaunchedEffect(Unit) { onDismiss(0) }
        return
    }
    // 页数与每页的键必须来自同一份列表，产物可能在查看期间继续增加。
    val latest by rememberUpdatedState(refs)
    val pager = rememberPagerState(initialPage = start.coerceIn(refs.indices)) { latest.size }
    val zooms = remember { HashMap<Int, ZoomState>() }
    val zoomed by remember {
        derivedStateOf { zooms.getOrPut(pager.currentPage) { ZoomState() }.zoomed }
    }
    LaunchedEffect(pager.settledPage) {
        zooms.forEach { (page, state) -> if (page != pager.settledPage) state.reset() }
    }
    val imageContext = LocalImageContext.current
    val backend = LocalBackend.current
    // 只保留还在组合中的页面所需的原图。按来源而非页码找，增删产物时也能导出当前页。
    val originals = remember { mutableStateMapOf<ImageStore.CacheKey, ImageOriginal>() }
    var chrome by remember { mutableStateOf(true) }
    val shown = remember { MutableTransitionState(false).apply { targetState = true } }
    val dismiss by rememberUpdatedState(onDismiss)
    LaunchedEffect(shown) {
        snapshotFlow { !shown.targetState && shown.isIdle }.first { it }
        dismiss(pager.currentPage)
    }
    val close = { shown.targetState = false }
    val primary = MiuixTheme.colorScheme.primary
    val dark = remember(primary) { darkColorScheme(primary = primary) }
    Dialog(
        onDismissRequest = close,
        properties = fullScreenDialogProperties(),
    ) {
        ImmersiveWindow()
        MiuixTheme(colors = dark) {
            val leaving = !shown.targetState
            AnimatedVisibility(
                shown,
                enter = fadeIn(ZetaMotion.EffectsStandard),
                exit = fadeOut(ZetaMotion.EffectsStandard),
            ) {
                Box(
                    Modifier.fillMaxSize().pointerInput(leaving) {
                        if (leaving) swallowAll()
                    },
                ) {
                    Box(
                        Modifier.fillMaxSize()
                            .background(MiuixTheme.colorScheme.surface)
                            .pointerInput(pager, leaving) {
                                if (!leaving) {
                                    pinchGestures {
                                        zooms.getOrPut(pager.currentPage) { ZoomState() }
                                    }
                                }
                            },
                    ) {
                        HorizontalPager(
                            state = pager,
                            modifier = Modifier.fillMaxSize(),
                            pageSpacing = 16.dp,
                            userScrollEnabled = !zoomed && !leaving,
                            key = { page -> latest.getOrNull(page)?.key ?: page },
                        ) { page ->
                            val ref = latest.getOrNull(page) ?: return@HorizontalPager
                            ViewerPage(
                                ref,
                                zooms.getOrPut(page) { ZoomState() },
                                originals = originals,
                                onTap = { if (shown.targetState) chrome = !chrome },
                            )
                        }
                    }
                    val page = pager.currentPage
                    latest.getOrNull(page)?.let {
                        ViewerBars(
                            chrome,
                            pager,
                            it,
                            originals[imageContext.cacheKey(it, backend)],
                            close,
                            leaving = leaving,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ViewerBars(
    visible: Boolean,
    pager: PagerState,
    ref: ImageRef,
    original: ImageOriginal?,
    onBack: () -> Unit,
    leaving: Boolean,
) {
    val count = pager.pageCount
    Box(Modifier.fillMaxSize()) {
        AnimatedVisibility(
            visible,
            modifier = Modifier.align(Alignment.TopCenter),
            enter = fadeIn(ZetaMotion.EffectsStandard),
            exit = fadeOut(ZetaMotion.EffectsStandard),
        ) {
            ViewerTopBar(if (count > 1) "${pager.currentPage + 1} / $count" else "", onBack)
        }
        AnimatedVisibility(
            visible,
            modifier = Modifier.align(Alignment.BottomCenter),
            enter = fadeIn(ZetaMotion.EffectsStandard),
            exit = fadeOut(ZetaMotion.EffectsStandard),
        ) {
            ViewerBottomBar(pager, ref, original, leaving = leaving)
        }
    }
}

@Composable
private fun ViewerTopBar(title: String, onBack: () -> Unit) {
    PageTopBar(
        title = title,
        isContentScrolled = true,
        modifier =
            Modifier.fillMaxWidth()
                .topBarScrim(midAlpha = BarScrimAlpha / 2f, edgeAlpha = BarScrimAlpha),
        band = SolidColor(Color.Transparent),
        navigationIcon = {
            IconActionButton(
                MiuixSymbolIcons.ChevronBackward,
                Strings.chatBack(),
                onClick = onBack,
            )
        },
    )
}

@Composable
private fun ViewerBottomBar(
    pager: PagerState,
    ref: ImageRef,
    original: ImageOriginal?,
    leaving: Boolean,
) {
    val exporter = rememberPhoneImageExporter()
    val export = remember(ref, original) { ImageExport.of(ref, original, LocalDateTime.now()) }
    Box(Modifier.fillMaxWidth()) {
        Box(
            Modifier.align(Alignment.BottomCenter)
                .fillMaxWidth()
                .bottomBarSurface(
                    midAlpha = BarScrimAlpha / 2f,
                    edgeAlpha = BarScrimAlpha,
                ),
        ) {
            BarExtent(BottomBarBandHeight)
        }
        BarExtent(BottomBarHeight)
        FloatingBarHost {
            ActionPillGroup(modifier = Modifier.align(Alignment.Center)) {
                BarAction(MiuixSymbolIcons.Download, Strings.chatSaveToGallery(), export != null) {
                    if (!leaving) export?.let(exporter::save)
                }
                BarAction(MiuixSymbolIcons.Share, Strings.chatShare(), export != null) {
                    if (!leaving) export?.let(exporter::share)
                }
            }
        }
        if (pager.pageCount > 1) {
            PageDots(
                pager,
                Modifier.align(Alignment.Center)
                    .offset(y = -(FloatingPillHeight / 2 + DotsAboveBar)),
            )
        }
    }
}

@Composable
private fun BarExtent(height: Dp) {
    Column {
        Spacer(Modifier.height(height))
        Spacer(Modifier.windowInsetsBottomHeight(WindowInsets.navigationBars))
    }
}

private val BottomBarHeight = 120.dp

private val DotsAboveBar = 15.dp

@Composable
private fun BarAction(icon: ImageVector, label: String, enabled: Boolean, onClick: () -> Unit) {
    FlatIconButton(icon, label, IconButtonSize.Large, enabled = enabled, onClick = onClick)
}

@Composable
private fun ViewerPage(
    ref: ImageRef,
    zoom: ZoomState,
    originals: MutableMap<ImageStore.CacheKey, ImageOriginal>,
    onTap: () -> Unit,
) {
    val waiting = ref is RemoteImage && waitsForTap(ref)
    val loaded = if (waiting) null else rememberChatImage(ref, keepOriginal = true)
    val bitmap = loaded?.bitmap
    if (bitmap != null) {
        val context = LocalImageContext.current
        val key = context.cacheKey(ref, LocalBackend.current)
        DisposableEffect(loaded, key) {
            loaded.original?.let { originals[key] = it }
            onDispose { originals.remove(key) }
        }
        ZoomableImage(bitmap, zoom, onTap)
        return
    }
    val tap by rememberUpdatedState(onTap)
    Box(
        Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures(onTap = { tap() }) },
        contentAlignment = Alignment.Center,
    ) {
        when {
            waiting -> RemoteImagePrompt(ref)
            loaded == null ->
                LoadingPlaceholder(
                    Modifier.semantics {
                        progressBarRangeInfo = ProgressBarRangeInfo.Indeterminate
                    },
                )
            else -> ImageUnavailable(ref)
        }
    }
}

@Stable
class ZoomState {
    var scale by mutableFloatStateOf(1f)
    var offset by mutableStateOf(Offset.Zero)

    val zoomed: Boolean
        get() = scale > 1f

    fun reset() {
        scale = 1f
        offset = Offset.Zero
    }

    /** 缩放 [factor] 倍、平移 [pan]：倍数夹在 [MinScale]、[MaxScale] 之间，没放大时不平移。 */
    fun transform(factor: Float, pan: Offset) {
        scale = (scale * factor).coerceIn(MinScale, MaxScale)
        offset = if (zoomed) offset + pan else Offset.Zero
    }

    fun settle() {
        if (scale != 1f && abs(scale - 1f) < SnapToFit) reset()
    }
}

internal suspend fun PointerInputScope.pinchGestures(zoom: () -> ZoomState) = awaitEachGesture {
    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
    var pinched = false
    do {
        val event = awaitPointerEvent(PointerEventPass.Initial)
        if (event.changes.count { it.pressed } >= 2) {
            pinched = true
            zoom().transform(event.calculateZoom(), event.calculatePan())
        }
        if (pinched) {
            event.changes.forEach { it.consume() }
        }
    } while (event.changes.any { it.pressed })
    if (pinched) zoom().settle()
}

private const val MinScale = 0.5f
private const val MaxScale = 6f

private const val SnapToFit = 0.05f

@Composable
private fun ZoomableImage(bitmap: ImageBitmap, zoom: ZoomState, onTap: () -> Unit) {
    val tap by rememberUpdatedState(onTap)
    val transform = rememberTransformableState { factor, pan, _ -> zoom.transform(factor, pan) }
    Box(
        modifier =
            Modifier.fillMaxSize()
                .pointerInput(zoom) {
                    detectTapGestures(
                        onTap = { tap() },
                        onDoubleTap = {
                            zoom.scale = if (zoom.scale != 1f) 1f else 2.5f
                            zoom.offset = Offset.Zero
                        },
                    )
                }
                .transformable(transform, canPan = { zoom.zoomed }),
        contentAlignment = Alignment.Center,
    ) {
        Image(
            bitmap = bitmap,
            contentDescription = Strings.chatImage(),
            contentScale = ContentScale.Fit,
            modifier =
                Modifier.fillMaxSize()
                    .semantics { stateDescription = zoomText(zoom.scale) }
                    .graphicsLayer {
                        scaleX = zoom.scale
                        scaleY = zoom.scale
                        translationX = zoom.offset.x
                        translationY = zoom.offset.y
                    },
        )
    }
}

fun zoomText(scale: Float): String =
    when {
        scale == 1f -> Strings.chatZoomActual()
        scale > 1f -> Strings.chatZoomIn("%.1f".format(scale))
        else -> Strings.chatZoomOut("%.1f".format(scale))
    }

private fun fullScreenDialogProperties(): DialogProperties =
    DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)

@Composable
private fun PageDots(pager: PagerState, modifier: Modifier = Modifier) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        repeat(pager.pageCount) { page ->
            Box(
                Modifier.size(6.dp)
                    .clip(CircleShape)
                    .background(
                        Color.White.copy(alpha = if (page == pager.currentPage) 1f else 0.35f),
                    ),
            )
        }
    }
}

private suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}
