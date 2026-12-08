package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputChange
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
import com.dzshzx.zeta.core.fileUrlPath
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import kotlin.math.ceil
import kotlin.math.floor
import kotlinx.coroutines.withTimeoutOrNull

private const val LINK_CLIP_LABEL = "link"
private const val PATH_CLIP_LABEL = "path"

/** 命中超链接后的地址和该链接所在行的锚点矩形（控件局部像素坐标）。 */
internal data class LinkHit(val url: String, val anchor: IntRect)

/** 持有最新文字排版结果而不触发 Compose 重组。 */
private class LayoutHolder {
    var value: TextLayoutResult? = null
}

/** 文本中是否包含可交互的网址链接注解。 */
internal fun AnnotatedString.hasUrlLinks(): Boolean =
    getLinkAnnotations(0, length).any { it.item is LinkAnnotation.Url }

/**
 * 为含超链接的 Markdown 文字块提供长按与鼠标右键菜单：仅当按下点精确落在超链接字形上时接管长按， 避免与外层 `SelectionContainer`
 * 的长按选字冲突；短按打开链接、垂直滚动列表和长按普通文字均照常工作。
 */
@Composable
internal fun MarkdownLinkMenuHost(
    text: AnnotatedString,
    modifier: Modifier = Modifier,
    content: @Composable (onTextLayout: (TextLayoutResult) -> Unit) -> Unit,
) {
    val layoutHolder = remember { LayoutHolder() }
    val textState = rememberUpdatedState(text)
    val hapticState = rememberUpdatedState(LocalHapticFeedback.current)
    var activeHit by remember { mutableStateOf<LinkHit?>(null) }
    var showMenu by remember { mutableStateOf(false) }
    val onOpen =
        remember(hapticState) {
            { hit: LinkHit, longPress: Boolean ->
                if (longPress) performLongPressHaptic(hapticState.value)
                activeHit = hit
                showMenu = true
            }
        }
    val onDismiss = remember { { showMenu = false } }
    Box(
        modifier = modifier.linkContextMenuGesture(textState, layoutHolder, onOpen),
        propagateMinConstraints = true,
    ) {
        content { layoutHolder.value = it }
        activeHit?.let { hit -> LinkAnchoredMenu(hit, showMenu, onDismiss) }
    }
}

private fun performLongPressHaptic(haptic: HapticFeedback) {
    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
}

@Composable
private fun LinkAnchoredMenu(hit: LinkHit, show: Boolean, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val density = LocalDensity.current
    val filePath = remember(hit.url) { fileUrlPath(hit.url) }
    val label = if (filePath != null) Strings.chatCopyFilePath() else Strings.chatCopyLink()
    val entries =
        remember(context, hit.url, filePath, label) {
            val copyAction = {
                if (filePath != null) copyText(context, PATH_CLIP_LABEL, filePath)
                else copyText(context, LINK_CLIP_LABEL, hit.url)
            }
            listOf(MenuEntry(items = listOf(MenuItem(label, MiuixSymbolIcons.Copy, copyAction))))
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
    textState: State<AnnotatedString>,
    layoutHolder: LayoutHolder,
    onOpen: (LinkHit, Boolean) -> Unit,
): Modifier =
    pointerInput(Unit) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Main)
            val layout = layoutHolder.value ?: return@awaitEachGesture
            val hit = findLinkHit(textState.value, layout, down.position) ?: return@awaitEachGesture
            down.consume()
            if (currentEvent.buttons.isSecondaryPressed) {
                onOpen(hit, false)
                consumeUntilUp()
                return@awaitEachGesture
            }
            if (!awaitLinkLongPress(down)) return@awaitEachGesture
            onOpen(hit, true)
            consumeUntilUp()
        }
    }

/** 等待长按超时：期间手指抬起、移动超出触摸容差或事件被消费时取消并返回 false。 */
private suspend fun AwaitPointerEventScope.awaitLinkLongPress(down: PointerInputChange): Boolean =
    withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
        val slop = viewConfiguration.touchSlop
        var ended = false
        while (!ended) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            val change = event.changes.firstOrNull { it.id == down.id }
            ended =
                change == null ||
                    !change.pressed ||
                    change.isConsumed ||
                    (change.position - down.position).getDistance() > slop
        }
        true
    } == null

private suspend fun AwaitPointerEventScope.consumeUntilUp() {
    while (true) {
        val event = awaitPointerEvent(PointerEventPass.Initial)
        event.changes.forEach { it.consume() }
        if (event.changes.none { it.pressed }) break
    }
}

/** 根据局部坐标查找命中的超链接；落在行外或行首尾空白处返回 null。 */
internal fun findLinkHit(text: AnnotatedString, layout: TextLayoutResult, pos: Offset): LinkHit? {
    if (text.isEmpty() || pos.x < 0f || pos.y < 0f) return null
    val line = layout.getLineForVerticalPosition(pos.y)
    if (pos.y < layout.getLineTop(line) || pos.y > layout.getLineBottom(line)) return null
    if (pos.x < layout.getLineLeft(line) || pos.x > layout.getLineRight(line)) return null
    val index = hitCharIndex(layout, text.length, pos) ?: return null
    val range =
        text.getLinkAnnotations(index, index + 1).firstOrNull { it.item is LinkAnnotation.Url }
            ?: return null
    val url = (range.item as LinkAnnotation.Url).url
    val anchor = linkAnchorRect(layout, line, range.start, range.end)
    return LinkHit(url, anchor)
}

/** 从最近光标位置精确定位实际包含 [pos] 的字符下标。 */
private fun hitCharIndex(layout: TextLayoutResult, length: Int, pos: Offset): Int? {
    val offset = layout.getOffsetForPosition(pos)
    if (offset in 0 until length && layout.getBoundingBox(offset).contains(pos)) return offset
    val prev = offset - 1
    if (prev in 0 until length && layout.getBoundingBox(prev).contains(pos)) return prev
    return null
}

/** 计算超链接在命中的 [line] 这一行上的水平包络框作为菜单锚点。 */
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
