package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.MonoFont
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 切段时每段最多的字数：一整段几百 KB 的文字一次排版很卡。 */
private const val ChunkChars = 4000

/**
 * 设置风格页面里一张卡片放一段能选中的文字（命令、输出、报告、指令、版权行、日志、文件预览、许可证全文），[title] 是卡片上方的分类标题。 [mono]
 * 时用等宽小字（命令、输出、日志），否则用正文字。 [chunked] 时按换行切成几段、连成一张卡片放进列表，滚动时只组合看得见的那几段，用于可能很长的文字；不切段时整段在一行列表项里。
 * [key] 是列表项的 key 前缀。
 */
fun LazyListScope.textBlock(
    key: String,
    text: String,
    title: String? = null,
    mono: Boolean = false,
    chunked: Boolean = false,
) {
    if (!chunked) {
        item(key = key) {
            PreferenceGroup(title = title) {
                item { BlockText(text, mono, first = true, last = true) }
            }
        }
        return
    }
    if (title != null) item(key = "$key:title") { SmallTitle(text = title) }
    val parts = textChunks(text)
    itemsIndexed(parts, key = { index, _ -> "$key:$index" }) { index, part ->
        // 几段连成一张卡片，中间不留缝
        CardListSegment(index, parts.size) {
            BlockText(part, mono, first = index == 0, last = index == parts.lastIndex)
        }
    }
}

/** 卡片里的一段文字：左右 16，只在整张卡片的头尾留 12。 */
@Composable
private fun BlockText(text: String, mono: Boolean, first: Boolean, last: Boolean) {
    SelectionContainer {
        Text(
            text = text,
            style =
                if (mono) {
                    MiuixTheme.textStyles.footnote1.copy(
                        fontFamily = MonoFont,
                        fontSize = 12.sp,
                        lineHeight = 17.sp,
                    )
                } else {
                    MiuixTheme.textStyles.body2.copy(lineHeight = 21.sp)
                },
            color = MiuixTheme.colorScheme.onBackground,
            modifier =
                Modifier.fillMaxWidth()
                    .padding(horizontal = 16.dp)
                    .padding(top = if (first) 12.dp else 0.dp, bottom = if (last) 12.dp else 0.dp),
        )
    }
}

/** 按 [ChunkChars] 切段，尽量切在换行处；段尾的换行去掉（段与段之间本来就换行）。 */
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
