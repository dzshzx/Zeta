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
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.RemoteImage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.mediaScrim
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.onMediaScrim
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val GalleryMaxHeight = 360.dp

private val GalleryPlaceholderHeight = 120.dp

@Composable
fun ImageGallery(refs: List<ImageRef>, modifier: Modifier = Modifier) {
    var expanded by rememberSaveable { mutableStateOf(true) }
    WorkCard(
        icon = MiuixSymbolIcons.Image,
        title = Strings.chatImageCount(refs.size),
        expanded = expanded,
        onToggle = { expanded = !expanded },
        modifier = modifier,
    ) {
        GalleryPager(refs, Modifier)
    }
}

@Composable
private fun GalleryPager(refs: List<ImageRef>, modifier: Modifier) {
    val latest by rememberUpdatedState(refs)
    val pager = rememberPagerState { latest.size }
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
            scope.launch { pager.scrollToPage(last) }
        }
    }
}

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
            PageCounter(counter, Modifier.align(Alignment.BottomEnd).padding(ZetaSpacing.Sm))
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
                        Modifier.fillMaxSize()
                            .clip(ChatImageShape)
                            .clickable(role = Role.Button, onClick = onOpen),
                )
                PageCounter(counter, Modifier.align(Alignment.BottomEnd).padding(ZetaSpacing.Sm))
            }
        }
        else -> {
            if (loaded == null) ImageLoading(Modifier.fillMaxSize()) else ImageUnavailable(ref)
            PageCounter(counter, Modifier.align(Alignment.BottomEnd).padding(ZetaSpacing.Sm))
        }
    }
}

@Composable
private fun PageCounter(text: String, modifier: Modifier) {
    val colors = MiuixTheme.colorScheme
    Text(
        text = text,
        style = ZetaType.Caption,
        color = colors.onMediaScrim,
        modifier =
            modifier
                .clip(CircleShape)
                .background(colors.mediaScrim.copy(alpha = ZetaAlpha.Backing))
                .padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.Xxs),
    )
}
