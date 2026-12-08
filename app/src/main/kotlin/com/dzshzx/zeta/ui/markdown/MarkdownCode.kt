package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import top.yukonga.miuix.kmp.basic.Text

/** 代码块：内嵌块外框里一条标题栏（语言、折行开关、复制）和正文。默认不折行、超宽时块内横向滚动；折行状态每块各自记， 初始值是入口的 wrapCode，它变了所有代码块回到新的默认值。 */
@Composable
internal fun CodeBlockView(block: MarkdownCodeBlock, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    // 懒加载列表里条目滚出视野会离开组合，可保存的状态由列表按条目键留着，滚回来还是原来的折行状态
    var wrap by rememberSaveable(scope.wrapCode) { mutableStateOf(scope.wrapCode) }
    Column(modifier.fillMaxWidth().nestedBlock()) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = 34.dp)
                    .background(style.container)
                    .padding(start = 14.dp, end = 14.dp - IconButtonSize.Small.inset),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val language = block.language
            Text(
                text = language ?: Strings.markdownCode(),
                modifier = Modifier.weight(1f),
                style =
                    if (language != null) style.codeLabel.copy(fontFamily = MonoFont)
                    else style.codeLabel,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            FlatIconButton(
                icon = ZetaIcons.WrapText,
                contentDescription =
                    if (wrap) Strings.markdownUnwrapLines() else Strings.markdownWrapLines(),
                size = IconButtonSize.Small,
                selected = wrap,
                tint = style.secondaryColor,
            ) {
                wrap = !wrap
            }
            CopyIconButton(
                text = block.code,
                size = IconButtonSize.Small,
                tint = style.secondaryColor,
                contentDescription = Strings.markdownCopyCode(),
            )
        }
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(style.hairline))
        val body = Modifier.padding(horizontal = 14.dp, vertical = 11.dp)
        if (wrap) {
            MarkdownTextView(block, style.code, scope, body)
        } else {
            Box(Modifier.fillMaxWidth().horizontalScrollOnOverflow(rememberScrollState())) {
                MarkdownTextView(block, style.code, scope, body, softWrap = false)
            }
        }
    }
}
