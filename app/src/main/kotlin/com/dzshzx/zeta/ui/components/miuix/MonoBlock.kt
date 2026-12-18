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
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val MonoBlockMaxHeight = 260.dp

private const val MONO_BLOCK_MAX_CHARS = 4000

/**
 * 等宽块：卡片或对话框里一段原样显示的等宽文字（工具调用的参数、权限确认里的命令、选项的预览、SSH 公钥）。外框是内嵌块（[nestedBlock]），字号和留白跟思考里的 Markdown
 * 代码块一样；折行行为跟随全局设置 [LocalWrapLines]（开启时按宽度折行，关闭时块内横向滚），高过 [MonoBlockMaxHeight]
 * 时上下滚，还有内容的那一头渐隐。能选中。给了 [title] 时顶上多一行：小标题和复制键。[onPage] 时直接画在页面底色上（[pageBlock]）：带标题的描边，不带的是卡片色实底。
 */
@Composable
fun MonoBlock(
    text: String,
    modifier: Modifier = Modifier,
    containerColor: Color = Color.Unspecified,
    tail: Boolean = false,
    title: String? = null,
    onPage: Boolean = false,
) {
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
    val textModifier =
        Modifier.overflowFade(vertical, fadeColor)
            .verticalScroll(vertical)
            .let { if (wrap) it.fillMaxWidth() else it.horizontalScrollOnOverflow(horizontal) }
            .padding(
                start = 14.dp,
                end = 14.dp,
                top = if (title == null) 11.dp else 9.dp,
                bottom = if (title == null) 11.dp else 10.dp,
            )
    val surface =
        if (onPage) Modifier.pageBlock(outlined = title != null) else Modifier.nestedBlock()
    Column(modifier.fillMaxWidth().then(surface)) {
        if (title != null) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(start = 14.dp, end = 4.dp, top = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SmallNote(title, modifier = Modifier.weight(1f))
                CopyIconButton(
                    text = text,
                    size = IconButtonSize.Small,
                    tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                )
            }
            Box(
                Modifier.fillMaxWidth()
                    .padding(horizontal = 14.dp)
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
                    style = MiuixTheme.textStyles.footnote1.mono(fontSize = 12.sp),
                    color = MiuixTheme.colorScheme.onBackground,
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
