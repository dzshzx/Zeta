package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.safeCut
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text

private const val CODE_COLLAPSE_MIN_LINES = 24
private const val CODE_COLLAPSE_MIN_CHARS = 2_000
private const val CODE_PREVIEW_LINES = 16
private const val CODE_PREVIEW_CHARS = 1_400

@Composable
internal fun NestedCodeCardHeader(
    title: String,
    style: MarkdownStyle,
    icon: ImageVector? = null,
    minHeight: Dp = 34.dp,
    actions: @Composable RowScope.() -> Unit,
) {
    DisableSelection {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = minHeight)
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
    extraHeaderAction: (@Composable () -> Unit)? = null,
) {
    val style = scope.style
    val wrap = LocalWrapLines.current
    val setWrap = LocalSetWrapLines.current
    val overLimit = remember(block.code) { shouldCollapseCode(block.code) }
    val collapsible = block.closed && scope.reveal == null && overLimit
    val saveKey = if (collapsible) block.code.hashCode() else 0
    val saveLen = if (collapsible) block.code.length else 0
    var expanded by rememberSaveable(block.start, saveLen, saveKey) { mutableStateOf(false) }
    val previewEnd =
        remember(block, collapsible) {
            if (collapsible) codePreviewEnd(block.code).coerceAtMost(block.text.length)
            else block.text.length
        }
    val finder = LocalTextFinder.current
    val findActive = finder != null && LocalFindItem.current != null && finder.query.isNotEmpty()
    // 仅当查找命中落入或跨越折叠尾部时自动展开，避免可见预览区命中导致隐藏收起入口
    val foundInHidden =
        if (collapsible && findActive) {
            val loc = currentFindLocation(remember(block) { listOf(listOf(block)) })
            loc != null && loc.start + finder.query.length > previewEnd
        } else {
            false
        }
    val open = !collapsible || expanded || foundInHidden
    // 折叠态直接截取已高亮文本前缀并复用 SpanStyle，避免重解析语法高亮
    val displayed =
        remember(block, open, previewEnd) {
            if (open) {
                block
            } else {
                MarkdownCodeBlock(
                    start = block.start,
                    language = block.language,
                    code = block.code.substring(0, previewEnd),
                    closed = block.closed,
                    text = block.text.subSequence(0, previewEnd),
                )
            }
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
            MarkdownTextView(displayed, style.code, scope, Modifier.fillMaxWidth().then(body))
        } else {
            Box(
                modifier =
                    Modifier.fillMaxWidth().horizontalScrollOnOverflow(rememberScrollState()),
                propagateMinConstraints = true,
            ) {
                MarkdownTextView(displayed, style.code, scope, body, softWrap = false)
            }
        }
        if (collapsible && !foundInHidden) {
            DisableSelection {
                FoldToggleRow(
                    text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = expanded,
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    expanded = !expanded
                }
            }
        }
    }
}

private fun shouldCollapseCode(code: String): Boolean {
    if (code.length > CODE_COLLAPSE_MIN_CHARS) return true
    var lines = 1
    for (i in code.indices) {
        if (code[i] == '\n' && ++lines > CODE_COLLAPSE_MIN_LINES) return true
    }
    return false
}

private fun codePreviewEnd(code: String): Int {
    var lines = 0
    val limit = minOf(code.length, CODE_PREVIEW_CHARS)
    for (i in 0 until limit) {
        if (code[i] == '\n' && ++lines >= CODE_PREVIEW_LINES) {
            return safeCut(code, i)
        }
    }
    return safeCut(code, limit)
}
