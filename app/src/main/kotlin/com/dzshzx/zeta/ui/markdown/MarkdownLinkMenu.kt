package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.isSecondaryPressed
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import com.dzshzx.zeta.core.copyableFileName
import com.dzshzx.zeta.core.fileUrlPath
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalClearTextSelection
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.LocalLongPressMenuEnabled
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.awaitLongPress
import com.dzshzx.zeta.ui.components.miuix.consumeUntilUp
import kotlin.math.ceil
import kotlin.math.floor

private const val LINK_CLIP_LABEL = "link"
private const val PATH_CLIP_LABEL = "path"
private const val FILE_NAME_CLIP_LABEL = "filename"

/** 命中超链接后的地址和该链接所在行的锚点矩形（控件局部像素坐标）。 */
internal data class LinkHit(val url: String, val anchor: IntRect)

private data class ActiveLinkMenu(val seq: Int, val hit: LinkHit)

private class LayoutHolder {
    var value: TextLayoutResult? = null
}

internal fun AnnotatedString.hasUrlLinks(): Boolean =
    getLinkAnnotations(0, length).any { it.item is LinkAnnotation.Url }

@Composable
internal fun MarkdownLinkMenuHost(
    text: AnnotatedString,
    modifier: Modifier = Modifier,
    content: @Composable (Modifier, ((TextLayoutResult) -> Unit)?) -> Unit,
) {
    val active = LocalLongPressMenuEnabled.current && remember(text) { text.hasUrlLinks() }
    if (!active) {
        content(modifier, null)
        return
    }
    val layoutHolder = remember { LayoutHolder() }
    val hapticState = rememberUpdatedState(LocalHapticFeedback.current)
    val clearSelectionState = rememberUpdatedState(LocalClearTextSelection.current)
    var nextSeq by remember { mutableIntStateOf(0) }
    var activeMenu by remember { mutableStateOf<ActiveLinkMenu?>(null) }
    var showMenu by remember { mutableStateOf(false) }
    val onOpen =
        remember(hapticState, clearSelectionState) {
            { hit: LinkHit, longPress: Boolean ->
                clearSelectionState.value?.invoke()
                if (longPress) {
                    hapticState.value.performHapticFeedback(HapticFeedbackType.LongPress)
                }
                showMenu = false
                nextSeq += 1
                activeMenu = ActiveLinkMenu(nextSeq, hit)
            }
        }
    val onDismiss = remember { { showMenu = false } }
    val currentMenu = activeMenu
    if (currentMenu != null) {
        LaunchedEffect(currentMenu.seq) {
            withFrameNanos {}
            showMenu = true
        }
    }
    Box(
        modifier = modifier.linkContextMenuGesture(layoutHolder, onOpen),
        propagateMinConstraints = true,
    ) {
        content(Modifier) { layoutHolder.value = it }
        currentMenu?.let { current ->
            Box(Modifier.matchParentSize()) {
                key(current.seq) { LinkAnchoredMenu(current.hit, showMenu, onDismiss) }
            }
        }
    }
}

@Composable
private fun LinkAnchoredMenu(hit: LinkHit, show: Boolean, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val density = LocalDensity.current
    val filePath = remember(hit.url) { fileUrlPath(hit.url) }
    val fileName = remember(filePath) { filePath?.let(::copyableFileName) }
    val pathLabel = Strings.chatCopyFilePath()
    val fileNameLabel = Strings.chatCopyFileName()
    val linkLabel = Strings.chatCopyLink()
    val entries =
        remember(context, hit.url, filePath, fileName, pathLabel, fileNameLabel, linkLabel) {
            val items =
                if (filePath != null) {
                    buildList {
                        add(
                            MenuItem(
                                pathLabel,
                                MiuixSymbolIcons.Copy,
                                onClick = { copyText(context, PATH_CLIP_LABEL, filePath) },
                            ),
                        )
                        if (fileName != null) {
                            add(
                                MenuItem(
                                    fileNameLabel,
                                    MiuixSymbolIcons.Copy,
                                    onClick = { copyText(context, FILE_NAME_CLIP_LABEL, fileName) },
                                ),
                            )
                        }
                    }
                } else {
                    listOf(
                        MenuItem(
                            linkLabel,
                            MiuixSymbolIcons.Copy,
                            onClick = { copyText(context, LINK_CLIP_LABEL, hit.url) },
                        ),
                    )
                }
            listOf(MenuEntry(items = items))
        }
    val widthDp = with(density) { hit.anchor.width.coerceAtLeast(1).toDp() }
    val heightDp = with(density) { hit.anchor.height.coerceAtLeast(1).toDp() }
    Box(Modifier.offset { IntOffset(hit.anchor.left, hit.anchor.top) }.size(widthDp, heightDp)) {
        AnchoredMenu(show = show, entries = entries, onDismiss = onDismiss)
    }
}

/**
 * 在 Main 阶段检查按下点是否落在超链接上：
 * - 子节点（BasicText 的 TextLinkScope）先收到未消费的 down，所以短按打开链接和按下态照常工作；
 * - 命中链接时立刻消费 down，使父节点 SelectionContainer 在 Main 阶段看到已消费而跳过长按选字；
 * - 确认长按后在 Initial 阶段消费后续事件直到抬起，防止松手时误触发短按打开链接。
 */
private fun Modifier.linkContextMenuGesture(
    layoutHolder: LayoutHolder,
    onOpen: (LinkHit, Boolean) -> Unit,
): Modifier =
    pointerInput(Unit) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Main)
            val layout = layoutHolder.value ?: return@awaitEachGesture
            val hit = findLinkHit(layout, down.position) ?: return@awaitEachGesture
            down.consume()
            if (currentEvent.buttons.isSecondaryPressed) {
                onOpen(hit, false)
                consumeUntilUp()
                return@awaitEachGesture
            }
            if (!awaitLongPress(down)) return@awaitEachGesture
            onOpen(hit, true)
            consumeUntilUp()
        }
    }

/** 根据局部坐标查找命中的超链接；直接读取 [layout] 对应的输入文本以保证与排版严格同步。 */
internal fun findLinkHit(layout: TextLayoutResult, pos: Offset): LinkHit? {
    val text = layout.layoutInput.text
    if (text.isEmpty() || pos.x < 0f || pos.y < 0f) return null
    val line = layout.getLineForVerticalPosition(pos.y)
    if (pos.y < layout.getLineTop(line) || pos.y > layout.getLineBottom(line)) return null
    if (pos.x < layout.getLineLeft(line) || pos.x > layout.getLineRight(line)) return null
    val range = findLinkRangeAt(text, layout, line, pos) ?: return null
    val url = (range.item as LinkAnnotation.Url).url
    return LinkHit(url, linkAnchorRect(layout, line, range.start, range.end))
}

private fun findLinkRangeAt(
    text: AnnotatedString,
    layout: TextLayoutResult,
    line: Int,
    pos: Offset,
): AnnotatedString.Range<LinkAnnotation>? {
    val index = hitCharIndex(layout, text.length, pos)
    if (index != null) {
        return text.getLinkAnnotations(index, index + 1).firstOrNull {
            it.item is LinkAnnotation.Url
        }
    }
    val lineStart = layout.getLineStart(line)
    val lineEnd = layout.getLineEnd(line, visibleEnd = true)
    if (lineStart >= lineEnd) return null
    return text.getLinkAnnotations(lineStart, lineEnd).firstOrNull { range ->
        range.item is LinkAnnotation.Url &&
            rangeContainsPos(layout, maxOf(range.start, lineStart), minOf(range.end, lineEnd), pos)
    }
}

private fun hitCharIndex(layout: TextLayoutResult, length: Int, pos: Offset): Int? {
    val offset = layout.getOffsetForPosition(pos)
    if (offset in 0 until length && layout.getBoundingBox(offset).contains(pos)) return offset
    val prev = offset - 1
    if (prev in 0 until length && layout.getBoundingBox(prev).contains(pos)) return prev
    return null
}

private fun rangeContainsPos(
    layout: TextLayoutResult,
    start: Int,
    end: Int,
    pos: Offset,
): Boolean {
    for (i in start until end) {
        val box = layout.getBoundingBox(i)
        if (!box.isEmpty && box.contains(pos)) return true
    }
    return false
}

private fun linkAnchorRect(
    layout: TextLayoutResult,
    line: Int,
    linkStart: Int,
    linkEnd: Int,
): IntRect {
    val lineStart = layout.getLineStart(line)
    val lineEnd = layout.getLineEnd(line, visibleEnd = true)
    val start = maxOf(linkStart, lineStart)
    val end = minOf(linkEnd, lineEnd)
    val maxW = layout.size.width.coerceAtLeast(1)
    val maxH = layout.size.height.coerceAtLeast(1)
    var left = Float.POSITIVE_INFINITY
    var right = Float.NEGATIVE_INFINITY
    for (i in start until end) {
        val box = layout.getBoundingBox(i)
        if (box.isEmpty) continue
        if (box.left < left) left = box.left
        if (box.right > right) right = box.right
    }
    if (!left.isFinite() || !right.isFinite()) {
        left = layout.getLineLeft(line)
        right = layout.getLineRight(line)
    }
    return IntRect(
        left = floor(left).toInt().coerceIn(0, maxW - 1),
        top = floor(layout.getLineTop(line)).toInt().coerceIn(0, maxH - 1),
        right = ceil(right).toInt().coerceIn(1, maxW),
        bottom = ceil(layout.getLineBottom(line)).toInt().coerceIn(1, maxH),
    )
}
