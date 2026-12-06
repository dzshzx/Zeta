package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.PagerState
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.RemoteImage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 图片组里一页最高多高：更高的图等比缩进去。 */
private val GalleryMaxHeight = 360.dp

/** 还不知道比例的一页（在取、取不到、等点了才加载的网络图）多高。 */
private val GalleryPlaceholderHeight = 120.dp

/**
 * 回答里连着的几张图（核心 `answer_images` 分的组）：和思考与工具调用的一组是同一张卡片（[WorkCard]），标题行写「N 张图片」，点了收起或展开，
 * 默认展开。展开是横向翻页，一次一张，角上标第几张；点图全屏看，在那里也能左右翻到组里别的图。
 */
@Composable
fun ImageGallery(refs: List<ImageRef>, modifier: Modifier = Modifier) {
    var expanded by rememberSaveable { mutableStateOf(true) }
    WorkCard(
        icon = MiuixSymbolIcons.Image,
        title = Strings.chatImageCount(refs.size),
        active = false,
        expanded = expanded,
        onToggle = { expanded = !expanded },
        modifier = modifier,
    ) {
        GalleryPager(refs, Modifier)
    }
}

/** 图片组展开后的横向翻页：高度跟着当前这张的比例（最高 [GalleryMaxHeight]），翻页途中在两张之间过渡。 */
@Composable
private fun GalleryPager(refs: List<ImageRef>, modifier: Modifier) {
    val latest by rememberUpdatedState(refs)
    val pager = rememberPagerState { latest.size }
    // 各张图的宽高比，取到了才有
    val ratios = remember { mutableStateMapOf<String, Float>() }
    var viewing by remember { mutableStateOf<Int?>(null) }
    val scope = rememberCoroutineScope()
    Box(
        modifier.fillMaxWidth().galleryHeight(pager) { page ->
            latest.getOrNull(page)?.key?.let(ratios::get)
        },
    ) {
        HorizontalPager(
            state = pager,
            modifier = Modifier.fillMaxSize(),
            pageSpacing = 10.dp,
            key = { page -> latest[page].key },
        ) { page ->
            val ref = latest[page]
            GalleryPage(
                ref,
                counter = "${page + 1} / ${latest.size}",
                onRatio = { ratios[ref.key] = it },
                onOpen = { viewing = page },
            )
        }
    }
    viewing?.let { start ->
        ImageViewer(refs, start) { last ->
            viewing = null
            // 在全屏里翻到哪张，回来就停在哪张
            scope.launch { pager.scrollToPage(last) }
        }
    }
}

/** 按当前页和翻页的进度定高度：宽度铺满，高度是这一页按比例的高（最高 [GalleryMaxHeight]），翻到一半时取两页之间。 */
private fun Modifier.galleryHeight(pager: PagerState, ratioOf: (Int) -> Float?): Modifier =
    layout { measurable, constraints ->
        val width = constraints.maxWidth
        val heightOf = { page: Int ->
            ratioOf(page)?.let { (width / it).coerceAtMost(GalleryMaxHeight.toPx()) }
                ?: GalleryPlaceholderHeight.toPx()
        }
        val fraction = pager.currentPageOffsetFraction
        val current = pager.currentPage
        val neighbor =
            (if (fraction >= 0) current + 1 else current - 1).coerceIn(
                0,
                (pager.pageCount - 1).coerceAtLeast(0),
            )
        val from = heightOf(current)
        val height = (from + (heightOf(neighbor) - from) * abs(fraction)).roundToInt()
        val placeable = measurable.measure(Constraints.fixed(width, height))
        layout(width, height) { placeable.place(0, 0) }
    }

/**
 * 图片组的一页：图按比例放进这一页、居中，点了全屏看；网络图没开自动加载时是「加载图片」，取不到时是一行说明。 页码 [counter] 压在图的右下角，跟着图走
 * （竖图比翻页区窄，标在翻页区角上会落到图外）；还没有图时标在这一页的右下角。
 */
@Composable
private fun GalleryPage(
    ref: ImageRef,
    counter: String,
    onRatio: (Float) -> Unit,
    onOpen: () -> Unit,
) {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        if (ref is RemoteImage && waitsForTap(ref)) {
            RemoteImagePrompt(ref)
            PageCounter(counter, Modifier.align(Alignment.BottomEnd).padding(8.dp))
        } else {
            LoadedPage(ref, counter, onRatio, onOpen)
        }
    }
}

@Composable
private fun BoxScope.LoadedPage(
    ref: ImageRef,
    counter: String,
    onRatio: (Float) -> Unit,
    onOpen: () -> Unit,
) {
    val loaded = rememberChatImage(ref)
    val bitmap = loaded?.bitmap
    when {
        bitmap != null -> {
            val ratio = bitmap.width.toFloat() / bitmap.height.coerceAtLeast(1)
            LaunchedEffect(ratio) { onRatio(ratio) }
            Box(Modifier.aspectRatio(ratio, matchHeightConstraintsFirst = true)) {
                Image(
                    bitmap = bitmap,
                    contentDescription = Strings.chatImage(),
                    contentScale = ContentScale.Fit,
                    modifier =
                        Modifier.fillMaxSize().clip(ChatImageShape).clickable(onClick = onOpen),
                )
                PageCounter(counter, Modifier.align(Alignment.BottomEnd).padding(8.dp))
            }
        }
        else -> {
            if (loaded == null) ImageLoading(Modifier.fillMaxSize()) else ImageUnavailable(ref)
            PageCounter(counter, Modifier.align(Alignment.BottomEnd).padding(8.dp))
        }
    }
}

/** 「2 / 6」这样的页码：压在图上的半透明黑底小胶囊。 */
@Composable
private fun PageCounter(text: String, modifier: Modifier) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1.copy(fontSize = 11.5.sp),
        color = Color.White,
        modifier =
            modifier
                .clip(CircleShape)
                .background(Color.Black.copy(alpha = 0.45f))
                .padding(horizontal = 8.dp, vertical = 2.dp),
    )
}
