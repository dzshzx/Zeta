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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import top.yukonga.miuix.kmp.basic.Text

/** 代码块：内嵌块外框里一条标题栏（语言、折行开关、复制）和正文。折行状态统一跟随全局设置 [LocalWrapLines]，点击开关即更新全局设置并同步全部代码与文本框。 */
@Composable
internal fun CodeBlockView(block: MarkdownCodeBlock, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val wrap = LocalWrapLines.current
    val setWrap = LocalSetWrapLines.current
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
                setWrap(!wrap)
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
