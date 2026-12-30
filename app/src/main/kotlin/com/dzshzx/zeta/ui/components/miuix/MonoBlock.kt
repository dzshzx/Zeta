package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.safeCut
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.lockHorizontalDrag
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberWrapLines
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val MonoBlockMaxHeight = 260.dp

private const val MONO_BLOCK_MAX_CHARS = 4000

/**
 * 等宽块：卡片或对话框里一段原样显示的等宽文字（工具调用的参数、权限确认里的命令、选项的预览、SSH 公钥）。外框是内嵌块（[nestedBlock]），字号和留白跟思考里的 Markdown
 * 代码块一样；折行行为跟随全局设置 [rememberWrapLines]（开启时按宽度折行，关闭时块内横向滚），高过 [MonoBlockMaxHeight]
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
    val wrap = rememberWrapLines()
    val vertical = rememberScrollState()
    val horizontal = rememberScrollState()
    val fadeColor =
        when {
            onPage -> if (title == null) cardSurfaceColor() else baseSurfaceColor()
            containerColor.isSpecified -> nestedBlockCompositeColor(containerColor)
            else -> Color.Unspecified
        }
    val horizontalPad = ZetaSpacing.Md
    val textModifier =
        Modifier.overflowFade(vertical, fadeColor)
            .verticalScroll(vertical)
            .let {
                if (wrap) it.fillMaxWidth().lockHorizontalDrag()
                else it.horizontalScrollOnOverflow(horizontal)
            }
            .padding(
                start = horizontalPad,
                end = horizontalPad,
                top = if (!onPage && title == null) ZetaSpacing.Md else ZetaSpacing.Sm,
                bottom = if (!onPage && title == null) ZetaSpacing.Md else ZetaSpacing.Sm,
            )
    val surface =
        if (onPage) Modifier.pageBlock(outlined = title != null) else Modifier.nestedBlock()
    val textStyle = monoBlockTextStyle(onPage = onPage, captionStyle = ZetaType.Caption)
    val textColor = if (muted) colors.onSurfaceVariantSummary else colors.onBackground
    Column(modifier.fillMaxWidth().then(surface)) {
        if (title != null) {
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(
                            start = horizontalPad,
                            end = ZetaSpacing.Xs,
                            top = if (onPage) ZetaSpacing.Xs else ZetaSpacing.Xxs,
                            bottom = if (onPage) ZetaSpacing.Xs else 0.dp,
                        ),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SmallNote(title, maxLines = 1, modifier = Modifier.weight(1f))
                CopyIconButton(
                    text = text,
                    size = if (onPage) IconButtonSize.Mini else IconButtonSize.Small,
                    tint = colors.onSurfaceVariantSummary,
                )
            }
            HorizontalDivider(
                modifier = Modifier.padding(horizontal = horizontalPad),
                color = rememberWorkInk().border,
            )
        }
        ProvideSelectionScrollViewport(
            scrollable = vertical,
            modifier = Modifier.fillMaxWidth().heightIn(max = MonoBlockMaxHeight),
        ) {
            TextSelectionContainer(Modifier.fillMaxWidth(), scrollsInternally = true) {
                SelectableText(
                    text = remember(text, tail) { clipMonoBlockText(text, tail) },
                    style = textStyle,
                    color = textColor,
                    softWrap = wrap,
                    modifier = textModifier,
                )
            }
        }
    }
}

internal fun monoBlockTextStyle(onPage: Boolean, captionStyle: TextStyle): TextStyle =
    if (onPage) {
        captionStyle.copy(fontFamily = MonoFont)
    } else {
        captionStyle.mono()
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
