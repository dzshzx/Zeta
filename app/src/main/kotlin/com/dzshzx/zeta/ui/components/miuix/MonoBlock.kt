package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.safeCut
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val MonoBlockMaxHeight = 260.dp

private const val MONO_BLOCK_MAX_CHARS = 4000

/**
 * 等宽块：卡片或对话框里一段原样显示的等宽文字（工具调用的参数、权限确认里的命令、选项的预览、SSH 公钥）。外框是内嵌块（[nestedBlock]），字号和留白跟思考里的 Markdown
 * 代码块一样；折行行为跟随全局设置 [LocalWrapLines]（开启时按宽度折行，关闭时块内横向滚），高过 [MonoBlockMaxHeight]
 * 时上下滚，还有内容的那一头渐隐。能选中。给了 [title] 时顶上多一行：小标题和复制键。[onPage] 时直接画在页面底色上（[pageBlock]）：带标题的描边，不带的是卡片色实底。
 * [muted] 为真时用次要灰字（命令输出等结果块），让命令和主回答保持视觉重心。
 */
@Composable
fun MonoBlock(
    text: String,
    modifier: Modifier = Modifier,
    containerColor: Color = Color.Unspecified,
    tail: Boolean = false,
    title: String? = null,
    onPage: Boolean = false,
    muted: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val wrap = LocalWrapLines.current
    val vertical = rememberScrollState()
    val horizontal = rememberScrollState()
    val fadeColor =
        when {
            onPage -> if (title == null) cardSurfaceColor() else baseSurfaceColor()
            containerColor.isSpecified && !LocalOnGlassPanel.current ->
                nestedBlockCompositeColor(containerColor)
            else -> Color.Unspecified
        }
    val horizontalPad = if (onPage) 12.dp else 14.dp
    val textModifier =
        Modifier.overflowFade(vertical, fadeColor)
            .verticalScroll(vertical)
            .let { if (wrap) it.fillMaxWidth() else it.horizontalScrollOnOverflow(horizontal) }
            .padding(
                start = horizontalPad,
                end = horizontalPad,
                top = if (onPage) 9.dp else if (title == null) 11.dp else 9.dp,
                bottom = if (onPage) 10.dp else if (title == null) 11.dp else 10.dp,
            )
    val surface =
        if (onPage) Modifier.pageBlock(outlined = title != null) else Modifier.nestedBlock()
    val textStyle =
        if (onPage) {
            MiuixTheme.textStyles.footnote2.mono(fontSize = 11.5.sp, lineHeight = 16.sp)
        } else {
            MiuixTheme.textStyles.footnote1.mono(fontSize = 12.sp)
        }
    val textColor = if (muted) colors.onSurfaceVariantSummary else colors.onBackground
    Column(modifier.fillMaxWidth().then(surface)) {
        if (title != null) {
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(
                            start = horizontalPad,
                            end = if (onPage) 6.dp else 4.dp,
                            top = if (onPage) 4.dp else 2.dp,
                            bottom = if (onPage) 4.dp else 0.dp,
                        ),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (onPage) {
                    Text(
                        text = title,
                        style = MiuixTheme.textStyles.footnote2,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                } else {
                    SmallNote(title, modifier = Modifier.weight(1f))
                }
                CopyIconButton(
                    text = text,
                    size = if (onPage) IconButtonSize.Mini else IconButtonSize.Small,
                    tint = colors.onSurfaceVariantSummary,
                )
            }
            Box(
                Modifier.fillMaxWidth()
                    .padding(horizontal = horizontalPad)
                    .height(0.5.dp)
                    .background(rememberWorkInk().border),
            )
        }
        ProvideSelectionScrollViewport(
            scrollable = vertical,
            modifier = Modifier.fillMaxWidth().heightIn(max = MonoBlockMaxHeight),
        ) {
            TextSelectionContainer(Modifier.fillMaxWidth(), scrollsInternally = true) {
                SelectableText(
                    text = clipMonoBlockText(text, tail),
                    style = textStyle,
                    color = textColor,
                    softWrap = wrap,
                    modifier = textModifier,
                )
            }
        }
    }
}

internal fun clipMonoBlockText(text: String, tail: Boolean): String {
    if (text.length <= MONO_BLOCK_MAX_CHARS) return text
    if (!tail) {
        return text.substring(0, safeCut(text, MONO_BLOCK_MAX_CHARS)) + "\n…"
    }
    var start = text.length - MONO_BLOCK_MAX_CHARS
    if (start < text.length && Character.isLowSurrogate(text[start])) start++
    return "…\n" + text.substring(start)
}
