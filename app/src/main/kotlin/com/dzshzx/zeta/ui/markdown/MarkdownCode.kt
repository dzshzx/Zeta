package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text

@Composable
internal fun NestedCodeCardHeader(
    title: String,
    style: MarkdownStyle,
    icon: ImageVector? = null,
    actions: @Composable RowScope.() -> Unit,
) {
    DisableSelection {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = 34.dp)
                    .background(style.container)
                    .padding(start = 14.dp, end = 14.dp - IconButtonSize.Small.inset),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(14.dp),
                    tint = style.secondaryColor,
                )
                Spacer(Modifier.width(6.dp))
            }
            Text(
                text = title,
                modifier = Modifier.weight(1f),
                style = style.codeLabel,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            actions()
        }
    }
    Box(Modifier.fillMaxWidth().height(0.5.dp).background(style.hairline))
}

@Composable
internal fun CodeBlockView(
    block: MarkdownCodeBlock,
    scope: MarkdownScope,
    modifier: Modifier,
    allowMermaid: Boolean = true,
    extraHeaderAction: (@Composable () -> Unit)? = null,
) {
    if (allowMermaid && block.closed && block.language.equals("mermaid", ignoreCase = true)) {
        MermaidBlockView(block, scope, modifier)
        return
    }
    val style = scope.style
    val wrap = LocalWrapLines.current
    val setWrap = LocalSetWrapLines.current
    val palette = rememberSyntaxPalette()
    val highlighted =
        remember(block.code, block.language, block.closed, palette) {
            if (block.closed) highlightCode(block.code, block.language, palette) else null
        }
    Column(modifier.fillMaxWidth().nestedBlock()) {
        NestedCodeCardHeader(title = block.language ?: Strings.markdownCode(), style = style) {
            extraHeaderAction?.invoke()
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
        val body = Modifier.padding(horizontal = 14.dp, vertical = 11.dp)
        if (wrap) {
            MarkdownTextView(
                block,
                style.code,
                scope,
                Modifier.fillMaxWidth().then(body),
                overrideText = highlighted,
            )
        } else {
            Box(
                modifier =
                    Modifier.fillMaxWidth().horizontalScrollOnOverflow(rememberScrollState()),
                propagateMinConstraints = true,
            ) {
                MarkdownTextView(
                    block,
                    style.code,
                    scope,
                    body,
                    softWrap = false,
                    overrideText = highlighted,
                )
            }
        }
    }
}
