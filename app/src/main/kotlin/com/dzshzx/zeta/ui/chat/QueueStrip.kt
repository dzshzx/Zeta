package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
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
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ChatStripDivider
import com.dzshzx.zeta.ui.components.miuix.ChatStripItem
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val Whitespace = Regex("\\s+")

/** 输入卡片正上方的排队条（交互照 Eta 的 AgentChatQueueStrip）： 点正文撤回到输入框接着改，⚡ 立即插话，× 删掉。多条时默认只露第一条，点计数展开。 */
@Composable
fun QueueStrip(
    queued: List<ConvMessage>,
    steering: Boolean,
    onSteer: () -> Unit,
    onRecall: (ConvMessage) -> Unit,
    onRemove: (ConvMessage) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (queued.isEmpty()) return
    val colors = MiuixTheme.colorScheme
    var expanded by rememberSaveable { mutableStateOf(false) }
    val multiple = queued.size > 1
    LaunchedEffect(multiple) { if (!multiple) expanded = false }

    ChatStrip(
        modifier = modifier,
        below = {
            AnimatedVisibility(
                visible = expanded && multiple,
                enter = FoldEnter,
                exit = FoldExit,
            ) {
                val scroll = rememberScrollState()
                Column(
                    Modifier.fillMaxWidth()
                        .heightIn(max = 148.dp)
                        .overflowFade(scroll, Orientation.Vertical)
                        .verticalScroll(scroll)
                        .padding(bottom = 3.dp),
                ) {
                    queued.forEachIndexed { index, message ->
                        ChatStripDivider()
                        QueuedRow(index, message, onRecall, onRemove)
                    }
                }
            }
        },
    ) {
        QueueTitle(queued.size, steering, expanded) { expanded = !expanded }
        if (!expanded) {
            Spacer(Modifier.width(6.dp))
            Preview(
                queued.first(),
                onClick = { onRecall(queued.first()) },
                modifier = Modifier.weight(1f),
            )
            Actions(steering, onSteer = onSteer, onRemove = { onRemove(queued.first()) })
        } else {
            Spacer(Modifier.weight(1f))
            // 插话会让排队的消息依次开始，所以只放在标题行上，不分条
            if (!steering)
                ChatStripAction(ZetaIcons.Bolt, Strings.chatSteerNow(), colors.primary, onSteer)
        }
    }
}

/** 排队条的标题：一个点和“排队中”（插话时是“插话中”）；多条时带条数和展开箭头，点这一块展开、收起。 只有这一块能点：右边的预览点了是撤回到输入框， 所以箭头跟在标题后面，不放到行末。 */
@Composable
private fun QueueTitle(count: Int, steering: Boolean, expanded: Boolean, onToggle: () -> Unit) {
    val multiple = count > 1
    Row(
        modifier =
            Modifier.clip(SquircleShape(ZetaCorner.S))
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
        if (multiple) Chevron(expanded, Modifier.padding(start = 4.dp), size = 15.dp)
    }
}

/** 展开后的一条排队消息：序号、正文（点整行撤回到输入框）和删除键。 */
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
        onClick = { onRecall(message) },
        onClickLabel = Strings.chatRecallToInput(),
        trailing = {
            ChatStripAction(MiuixSymbolIcons.Close1, Strings.chatRemoveQueued()) {
                onRemove(message)
            }
        },
    ) { style ->
        PreviewText(message, style)
    }
}

/** 标题行上第一条排队消息的预览，点了撤回到输入框。 */
@Composable
private fun Preview(message: ConvMessage, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Box(
        modifier =
            modifier
                .clip(SquircleShape(ZetaCorner.S))
                .clickable(onClickLabel = Strings.chatRecallToInput(), onClick = onClick)
                .padding(horizontal = 4.dp, vertical = 5.dp),
    ) {
        PreviewText(message, MiuixTheme.textStyles.body2)
    }
}

/** 一条排队消息的正文（压成一行），另带的图片、文件只报个数。 */
@Composable
private fun PreviewText(message: ConvMessage, style: TextStyle) {
    val line = message.text.replace(Whitespace, " ").trim()
    // 图片文件和它的缩小图算一个
    val files = message.files.count { f -> message.images.none { it.original == f } }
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
            modifier = Modifier.weight(1f, fill = false),
        )
        if (line.isNotEmpty() && extra > 0) {
            Spacer(Modifier.width(4.dp))
            Text(
                "+$extra",
                style = MiuixTheme.textStyles.footnote2,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
}

@Composable
private fun Actions(steering: Boolean, onSteer: () -> Unit, onRemove: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        if (!steering)
            ChatStripAction(
                ZetaIcons.Bolt,
                Strings.chatSteerNow(),
                MiuixTheme.colorScheme.primary,
                onSteer,
            )
        ChatStripAction(MiuixSymbolIcons.Close1, Strings.chatRemoveQueued(), onClick = onRemove)
    }
}
