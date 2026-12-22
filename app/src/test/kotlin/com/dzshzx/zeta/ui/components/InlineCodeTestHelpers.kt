package com.dzshzx.zeta.ui.components

import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult

internal fun TextLayoutResult.inlineCodeBlocks(
    annotated: AnnotatedString,
): List<Pair<Rect, Color>> {
    val prepared = prepareInlineCode(this, annotated) ?: return emptyList()
    val out = ArrayList<Pair<Rect, Color>>(prepared.ranges.size)
    for (i in prepared.ranges.indices) {
        val range = prepared.ranges[i]
        for (rect in prepared.blocksFor(this, i)) out += rect to range.fill
    }
    return out
}
