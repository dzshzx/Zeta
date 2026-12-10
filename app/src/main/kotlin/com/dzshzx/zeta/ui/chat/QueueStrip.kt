package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ChatStripDivider
import com.dzshzx.zeta.ui.components.miuix.ChatStripItem
import com.dzshzx.zeta.ui.components.miuix.ChatStripList
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val Whitespace = Regex("\\s+")

/**
 * 输入卡片正上方的排队条（交互照 Eta 的 AgentChatQueueStrip）： 可撤回的条目点正文撤回到输入框接着改、× 删掉，不可撤回的已注入条目仅留 ⚡
 * 立即打断并发送。多条时默认只露第一条，点计数展开。
 */
@Composable
fun QueueStrip(
    queued: List<ConvMessage>,
    steering: Boolean,
    onSteer: () -> Unit,
    onRecall: (ConvMessage) -> Unit,
    onRemove: (ConvMessage) -> Unit,
    modifier: Modifier = Modifier,
    waitNote: () -> String? = { null },
) {
    if (queued.isEmpty()) return
    var expanded by rememberSaveable { mutableStateOf(false) }
    val multiple = queued.size > 1
    LaunchedEffect(multiple) { if (!multiple) expanded = false }

    ChatStrip(
        modifier = modifier,
        below = {
            QueueWaitNote(steering, waitNote)
            ChatStripList(expanded && multiple, maxHeight = 148.dp) {
                queued.forEachIndexed { index, message ->
                    ChatStripDivider()
                    QueuedRow(index, message, onRecall, onRemove)
                }
            }
        },
    ) {
        QueueStripHeader(
            count = queued.size,
            head = queued.first(),
            steering = steering,
            expanded = expanded,
            onToggle = { expanded = !expanded },
            onSteer = onSteer,
            onRecall = onRecall,
            onRemove = onRemove,
        )
    }
}

@Composable
private fun QueueWaitNote(steering: Boolean, waitNote: () -> String?) {
    val note by
        remember(steering, waitNote) {
            derivedStateOf { if (steering) null else waitNote()?.takeIf { it.isNotBlank() } }
        }
    val text = note ?: return
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.padding(start = 14.dp, end = 12.dp, bottom = 6.dp),
    )
}

@Composable
private fun RowScope.QueueStripHeader(
    count: Int,
    head: ConvMessage,
    steering: Boolean,
    expanded: Boolean,
    onToggle: () -> Unit,
    onSteer: () -> Unit,
    onRecall: (ConvMessage) -> Unit,
    onRemove: (ConvMessage) -> Unit,
) {
    QueueTitle(count, steering, expanded, onToggle)
    if (!expanded) {
        Spacer(Modifier.width(6.dp))
        Preview(
            head,
            onClick = if (head.canCancel) ({ onRecall(head) }) else null,
            modifier = Modifier.weight(1f),
        )
        Actions(
            steering = steering,
            canCancel = head.canCancel,
            onSteer = onSteer,
            onRemove = { onRemove(head) },
        )
    } else {
        Spacer(Modifier.weight(1f))
        // 插话会让排队的消息依次开始，所以只放在标题行上，不分条
        if (!steering) ChatStripAction(ZetaIcons.Bolt, Strings.chatSteerNow(), onClick = onSteer)
    }
}

/** 排队条的标题：一个点和“排队中”（插话时是“插话中”）；多条时带条数和展开箭头，点这一块展开、收起。 只有这一块能点：右边的预览点了是撤回到输入框， 所以箭头跟在标题后面，不放到行末。 */
@Composable
private fun QueueTitle(count: Int, steering: Boolean, expanded: Boolean, onToggle: () -> Unit) {
    val multiple = count > 1
    Row(
        modifier =
            Modifier.clip(SquircleShape(ZetaCorner.Control))
                .then(
                    if (multiple)
                        Modifier.clickable(
                            onClickLabel =
                                if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                            onClick = onToggle,
                        )
                    else Modifier,
                )
                .padding(end = 2.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusDotLabel(
            StatusTone.Running,
            when {
                steering -> Strings.chatSteering()
                multiple -> Strings.chatQueuedCount(count)
                else -> Strings.chatQueued()
            },
        )
        if (multiple) Chevron(expanded, Modifier.padding(start = 4.dp))
    }
}

/** 展开后的一条排队消息：序号、正文（可撤回时点整行撤回到输入框）和可撤回时的删除键。 */
@Composable
private fun QueuedRow(
    index: Int,
    message: ConvMessage,
    onRecall: (ConvMessage) -> Unit,
    onRemove: (ConvMessage) -> Unit,
) {
    ChatStripItem(
        leading = {
            Text(
                text = "${index + 1}",
                style = MiuixTheme.textStyles.footnote2,
                fontWeight = FontWeight.Medium,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        },
        onClick = if (message.canCancel) ({ onRecall(message) }) else null,
        onClickLabel = if (message.canCancel) Strings.chatRecallToInput() else null,
        trailing =
            if (message.canCancel) {
                {
                    ChatStripAction(MiuixSymbolIcons.Close1, Strings.chatRemoveQueued()) {
                        onRemove(message)
                    }
                }
            } else {
                null
            },
    ) { style ->
        PreviewText(message, style)
    }
}

/** 标题行上第一条排队消息的预览，可撤回时点了撤回到输入框。 */
@Composable
private fun Preview(
    message: ConvMessage,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier =
            modifier
                .clip(SquircleShape(ZetaCorner.Control))
                .then(
                    if (onClick != null)
                        Modifier.clickable(
                            onClickLabel = Strings.chatRecallToInput(),
                            onClick = onClick,
                        )
                    else Modifier,
                )
                .padding(horizontal = 4.dp, vertical = 5.dp),
    ) {
        PreviewText(message, MiuixTheme.textStyles.body2)
    }
}

/** 一条排队消息的正文（压成一行），另带的图片、文件只报个数。 */
@Composable
private fun PreviewText(message: ConvMessage, style: TextStyle) {
    val (line, files) =
        remember(message) {
            message.text.replace(Whitespace, " ").trim() to
                message.files.withoutImageFiles(message.images.map { it.original }).size
        }
    val extra = message.images.size + files
    val text =
        when {
            line.isNotEmpty() -> line
            message.images.isNotEmpty() -> Strings.chatQueuedImages(message.images.size)
            else -> Strings.chatQueuedFiles(files)
        }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text = text,
            style = style,
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false).alignByBaseline(),
        )
        if (line.isNotEmpty() && extra > 0) {
            Spacer(Modifier.width(4.dp))
            Text(
                "+$extra",
                style = MiuixTheme.textStyles.footnote2,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                modifier = Modifier.alignByBaseline(),
            )
        }
    }
}

@Composable
private fun Actions(
    steering: Boolean,
    canCancel: Boolean,
    onSteer: () -> Unit,
    onRemove: () -> Unit,
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        if (!steering) ChatStripAction(ZetaIcons.Bolt, Strings.chatSteerNow(), onClick = onSteer)
        if (canCancel) {
            ChatStripAction(
                MiuixSymbolIcons.Close1,
                Strings.chatRemoveQueued(),
                onClick = onRemove,
            )
        }
    }
}
