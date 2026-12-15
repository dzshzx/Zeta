package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.rememberSelectableTextBlock
import com.dzshzx.zeta.ui.components.selectableTextBlock
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val ChunkChars = 4000

private const val CollapsedLines = 5

/**
 * 设置风格页面里一张卡片放一段能选中的文字（命令、输出、报告、指令、版权行、日志、文件预览、许可证全文），[title] 是卡片上方的分类标题。 [mono]
 * 时用等宽小字（命令、输出、日志），否则用正文字。 [chunked] 时按换行切成几段、连成一张卡片放进列表，滚动时只组合看得见的那几段，用于可能很长的文字；不切段时整段在一行列表项里。
 * [collapsible] 时（不切段）默认只露几行，放不下时卡片末尾有一行「展开」，展开后同一行变「收起」：用于很长、又不是页面重点的文字（交给子代理的指令），免得把下面的内容顶走。
 * [key] 是列表项的 key 前缀。
 */
fun LazyListScope.textBlock(
    key: String,
    text: String,
    title: String? = null,
    mono: Boolean = false,
    chunked: Boolean = false,
    collapsible: Boolean = false,
    horizontalScroll: ScrollState? = null,
) {
    if (!chunked) {
        item(key = key) {
            PreferenceGroup(title = title) {
                item {
                    if (collapsible) CollapsibleText(text, mono, horizontalScroll)
                    else
                        BlockText(
                            text,
                            mono,
                            first = true,
                            last = true,
                            horizontalScroll = horizontalScroll,
                        )
                }
            }
        }
        return
    }
    val parts = textChunks(text)
    cardListGroup(key = key, title = title) {
        items(parts, key = { index, _ -> index }) { index, part ->
            BlockText(
                part,
                mono,
                first = index == 0,
                last = index == parts.lastIndex,
                horizontalScroll = horizontalScroll,
            )
        }
    }
}

@Composable
private fun CollapsibleText(text: String, mono: Boolean, horizontalScroll: ScrollState?) {
    var expanded by rememberSaveable(text) { mutableStateOf(false) }
    var overflows by remember(text) { mutableStateOf(false) }
    val toggle = overflows || expanded
    Column {
        BlockText(
            text,
            mono,
            first = true,
            last = !toggle,
            maxLines = if (expanded) Int.MAX_VALUE else CollapsedLines,
            onTextLayout = { if (!expanded) overflows = it.hasVisualOverflow },
            horizontalScroll = horizontalScroll,
        )
        if (toggle) {
            FoldToggleRow(
                text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                expanded = expanded,
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
            ) {
                expanded = !expanded
            }
        }
    }
}

@Composable
private fun BlockText(
    text: String,
    mono: Boolean,
    first: Boolean,
    last: Boolean,
    maxLines: Int = Int.MAX_VALUE,
    onTextLayout: (TextLayoutResult) -> Unit = {},
    horizontalScroll: ScrollState? = null,
) {
    val wrap = !mono || LocalWrapLines.current
    val style =
        if (mono) {
            MiuixTheme.textStyles.footnote1.mono(fontSize = 12.sp, lineHeight = 17.sp)
        } else {
            MiuixTheme.textStyles.body2.copy(lineHeight = 21.sp)
        }
    val paddingModifier =
        Modifier.padding(horizontal = 16.dp)
            .padding(top = if (first) 12.dp else 0.dp, bottom = if (last) 12.dp else 0.dp)
    if (wrap) {
        TextSelectionContainer(Modifier.fillMaxWidth()) {
            val selectable = rememberSelectableTextBlock()
            Text(
                text = text,
                style = style,
                color = MiuixTheme.colorScheme.onBackground,
                maxLines = maxLines,
                overflow = TextOverflow.Ellipsis,
                onTextLayout = {
                    selectable?.onTextLayout(it)
                    onTextLayout(it)
                },
                modifier =
                    Modifier.fillMaxWidth().then(paddingModifier).selectableTextBlock(selectable),
            )
        }
        return
    }
    val scroll = horizontalScroll ?: rememberScrollState()
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        Box(
            modifier = Modifier.fillMaxWidth().horizontalScrollOnOverflow(scroll),
            propagateMinConstraints = true,
        ) {
            val selectable = rememberSelectableTextBlock()
            Text(
                text = text,
                style = style,
                color = MiuixTheme.colorScheme.onBackground,
                softWrap = false,
                maxLines = maxLines,
                onTextLayout = {
                    selectable?.onTextLayout(it)
                    onTextLayout(it)
                },
                modifier = paddingModifier.selectableTextBlock(selectable),
            )
        }
    }
}

internal fun textChunks(text: String): List<String> {
    val out = ArrayList<String>()
    var start = 0
    while (start < text.length) {
        var end = minOf(text.length, start + ChunkChars)
        if (end < text.length) {
            val newline = text.lastIndexOf('\n', end - 1)
            if (newline >= start) end = newline + 1
        }
        out += text.substring(start, end).removeSuffix("\n")
        start = end
    }
    return out
}
