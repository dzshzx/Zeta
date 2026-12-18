package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun CarouselBlockView(
    block: MarkdownCarousel,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    val slides = block.slides
    if (slides.isEmpty()) return
    val style = scope.style
    val colors = MiuixTheme.colorScheme
    val pager = rememberPagerState { slides.size }
    val coroutineScope = rememberCoroutineScope()
    val current = pager.currentPage.coerceIn(0, slides.lastIndex)
    val counter = Strings.markdownCarouselCounter(current + 1, slides.size)

    Column(modifier.fillMaxWidth().nestedBlock()) {
        DisableSelection {
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .heightIn(min = 36.dp)
                        .background(style.container)
                        .padding(start = 14.dp, end = 14.dp - IconButtonSize.Small.inset),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(
                    imageVector = MiuixSymbolIcons.Layers,
                    contentDescription = null,
                    modifier = Modifier.size(14.dp),
                    tint = style.secondaryColor,
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = Strings.markdownCarouselTitle(),
                    style = style.codeLabel,
                    modifier = Modifier.weight(1f),
                    maxLines = 1,
                )
                Text(
                    text = counter,
                    style = style.codeLabel,
                    modifier =
                        Modifier.padding(end = 4.dp).semantics { stateDescription = counter },
                    maxLines = 1,
                )
                if (slides.size > 1) {
                    FlatIconButton(
                        icon = MiuixSymbolIcons.ChevronBackward,
                        contentDescription = Strings.markdownCarouselPrev(),
                        size = IconButtonSize.Small,
                        enabled = current > 0,
                        tint = style.secondaryColor,
                    ) {
                        coroutineScope.launch {
                            pager.animateScrollToPage((current - 1).coerceAtLeast(0))
                        }
                    }
                    FlatIconButton(
                        icon = MiuixSymbolIcons.ChevronForward,
                        contentDescription = Strings.markdownCarouselNext(),
                        size = IconButtonSize.Small,
                        enabled = current < slides.lastIndex,
                        tint = style.secondaryColor,
                    ) {
                        coroutineScope.launch {
                            pager.animateScrollToPage((current + 1).coerceAtMost(slides.lastIndex))
                        }
                    }
                }
            }
        }
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(style.hairline))
        HorizontalPager(
            state = pager,
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
        ) { page ->
            val slideBlocks = slides.getOrNull(page) ?: return@HorizontalPager
            MarkdownBlocks(
                blocks = slideBlocks,
                scope = scope,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
            )
        }
        if (slides.size > 1) {
            DisableSelection {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
                    horizontalArrangement =
                        Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    repeat(slides.size) { index ->
                        Box(
                            Modifier.size(if (index == current) 7.dp else 5.dp)
                                .clip(CircleShape)
                                .background(
                                    if (index == current) colors.primary
                                    else style.secondaryColor.copy(alpha = 0.35f),
                                ),
                        )
                    }
                }
            }
        }
    }
}
