package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingBarPlacement
import com.dzshzx.zeta.ui.components.FloatingBarVisibility
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.foldEnter
import com.dzshzx.zeta.ui.components.foldExit
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ChatStripDivider
import com.dzshzx.zeta.ui.components.miuix.ChatStripItem
import com.dzshzx.zeta.ui.components.miuix.ChatStripList
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val Whitespace = Regex("\\s+")

@Composable
fun QueueStrip(
    queued: List<ConvMessage>,
    steering: Boolean,
    onSteer: () -> Unit,
    onRecall: (ConvMessage) -> Unit,
    onRemove: (ConvMessage) -> Unit,
    modifier: Modifier = Modifier,
    waitNote: () -> String? = { null },
    collapseTick: Int = 0,
    onBeforeExpand: (() -> Unit)? = null,
) {
    val shownQueued = rememberRetained(queued.takeIf { it.isNotEmpty() })
    FloatingBarVisibility(
        visible = queued.isNotEmpty(),
        placement = FloatingBarPlacement.AboveBottom,
        label = "queue-strip",
    ) {
        val items = shownQueued ?: return@FloatingBarVisibility
        var expanded by rememberSaveable { mutableStateOf(false) }
        val multiple = items.size > 1
        LaunchedEffect(multiple) { if (!multiple) expanded = false }
        CollapseOnTick(collapseTick) { expanded = false }

        ChatStrip(
            modifier = modifier,
            below = {
                QueueWaitNote(steering, waitNote)
                ChatStripList(expanded && multiple, maxHeight = 148.dp) {
                    items.forEachIndexed { index, message ->
                        ChatStripDivider()
                        QueuedRow(index, message, onRecall, onRemove)
                    }
                }
            },
        ) {
            QueueStripHeader(
                count = items.size,
                head = items.first(),
                steering = steering,
                expanded = expanded,
                onToggle = {
                    if (!expanded) onBeforeExpand?.invoke()
                    expanded = !expanded
                },
                onSteer = onSteer,
                onRecall = onRecall,
                onRemove = onRemove,
            )
        }
    }
}

@Composable
private fun QueueWaitNote(steering: Boolean, waitNote: () -> String?) {
    val noteState =
        remember(steering, waitNote) {
            derivedStateOf { if (steering) null else waitNote()?.takeIf { it.isNotBlank() } }
        }
    val text = whileStarted { noteState.value }
    val shownText = rememberRetained(text)
    AnimatedVisibility(
        visible = text != null,
        enter = foldEnter(Alignment.Top),
        exit = foldExit(Alignment.Top),
        label = "queue-wait-note",
    ) {
        shownText?.let {
            SmallNote(
                it,
                maxLines = 1,
                modifier = Modifier.padding(start = 14.dp, end = ZetaSpacing.Md, bottom = 6.dp),
            )
        }
    }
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
    AnimatedContent(
        targetState = expanded,
        transitionSpec = {
            (fadeIn(ZetaMotion.EffectsFast) togetherWith fadeOut(ZetaMotion.EffectsFast)).using(
                SizeTransform(clip = false),
            )
        },
        label = "queue-strip-header",
        modifier = Modifier.weight(1f),
    ) { isExpanded ->
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (!isExpanded) {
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
                if (!steering) {
                    ChatStripAction(ZetaIcons.Bolt, Strings.chatSteerNow(), onClick = onSteer)
                }
            }
        }
    }
}

@Composable
private fun QueueTitle(count: Int, steering: Boolean, expanded: Boolean, onToggle: () -> Unit) {
    val multiple = count > 1
    Row(
        modifier =
            Modifier.then(
                    if (multiple)
                        Modifier.clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = rememberSquircleIndication(ZetaCorner.Control),
                            role = Role.Button,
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
                fontWeight = ZetaFontWeight.Label,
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

@Composable
private fun Preview(
    message: ConvMessage,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier =
            modifier
                .then(
                    if (onClick != null)
                        Modifier.clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = rememberSquircleIndication(ZetaCorner.Control),
                            role = Role.Button,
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
