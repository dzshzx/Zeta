package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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
 * 代码块一样；折行行为跟随全局设置 [LocalWrapLines]（开启时按宽度折行，关闭时块内横向滚），高过 [MonoBlockMaxHeight] 时上下滚，还有内容的那一头渐隐。能选中。
 */
@Composable
fun MonoBlock(
    text: String,
    modifier: Modifier = Modifier,
    containerColor: Color = Color.Unspecified,
    tail: Boolean = false,
) {
    val wrap = LocalWrapLines.current
    val vertical = rememberScrollState()
    val horizontal = rememberScrollState()
    val fadeColor =
        if (containerColor.isSpecified && !LocalOnGlassPanel.current) {
            nestedBlockCompositeColor(containerColor)
        } else {
            Color.Unspecified
        }
    val textModifier =
        Modifier.overflowFade(vertical, fadeColor)
            .verticalScroll(vertical)
            .let { if (wrap) it.fillMaxWidth() else it.horizontalScrollOnOverflow(horizontal) }
            .padding(horizontal = 14.dp, vertical = 11.dp)
    ProvideSelectionScrollViewport(
        scrollable = vertical,
        modifier = modifier.fillMaxWidth().heightIn(max = MonoBlockMaxHeight).nestedBlock(),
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

internal fun clipMonoBlockText(text: String, tail: Boolean): String {
    if (text.length <= MONO_BLOCK_MAX_CHARS) return text
    if (!tail) {
        var end = MONO_BLOCK_MAX_CHARS
        if (end > 0 && Character.isHighSurrogate(text[end - 1])) end--
        return text.substring(0, end) + "\n…"
    }
    var start = text.length - MONO_BLOCK_MAX_CHARS
    if (start < text.length && Character.isLowSurrogate(text[start])) start++
    return "…\n" + text.substring(start)
}
