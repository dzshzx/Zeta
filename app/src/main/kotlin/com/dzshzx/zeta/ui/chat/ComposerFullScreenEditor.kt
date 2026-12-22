package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.SyncDialogSystemBarsAppearance
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.voice.MicButton
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.TalkBar
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 超过 3 行时浮在输入框右上角的紧凑展开钮：视觉 32dp，无障碍透明热区 48dp。 */
@Composable
internal fun ExpandEditorButton(onClick: () -> Unit, modifier: Modifier = Modifier) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            modifier
                .size(48.dp)
                .clip(CircleShape)
                .clickable(role = Role.Button, onClick = onClick)
                .semantics {
                    role = Role.Button
                    contentDescription = Strings.composerExpandEditor()
                },
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier =
                Modifier.size(32.dp)
                    .clip(CircleShape)
                    .background(
                        colors.onBackground.copy(alpha = if (colors.isDark) 0.12f else 0.07f),
                    ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = ZetaIcons.Expand,
                contentDescription = null,
                tint = colors.onSurfaceVariantSummary,
                modifier = Modifier.size(16.dp),
            )
        }
    }
}

/**
 * 全屏消息编辑器：直接共用底栏 [state]（同一份 [TextFieldState] 实例）、[ComposerMarkdownStyle]、`/` 与 `@` 补全、附件条和发送键，
 * 打开与收起均零草稿拷贝、不丢光标与选区。
 */
@Composable
internal fun ComposerFullScreenEditor(
    show: Boolean,
    onDismiss: () -> Unit,
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    sendEnabled: Boolean,
    textStyle: TextStyle,
    attachments: StableList<Attachment>,
    files: StableList<FileUpload>,
    onRemoveAttachment: (Attachment) -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
    slash: ComposerSlashState,
    onPickSlash: (String) -> Unit,
    mention: ComposerMentionState,
    onPickMention: (MentionFileEntry) -> Unit,
    talk: Talk?,
    harness: String,
    clearOnSend: Boolean,
) {
    if (!show) return
    val colors = MiuixTheme.colorScheme
    val latestEnabled by rememberUpdatedState(enabled)
    val latestSendEnabled by rememberUpdatedState(sendEnabled)
    val latestAttachments by rememberUpdatedState(attachments)
    val latestFiles by rememberUpdatedState(files)
    val canSend by
        remember(state) {
            derivedStateOf {
                hasSomethingToSend(
                    latestEnabled && latestSendEnabled,
                    state.text,
                    latestAttachments,
                    latestFiles,
                )
            }
        }
    val tool = Harnesses.shortTitle(harness)
    val hint = if (busy) Strings.composerHintBusy(tool) else Strings.composerHintIdle(tool)
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val markdown = remember(answer) { ComposerMarkdownStyle(answer) }
    val styled = markdown.styled(state.text.toString())
    val backdrop = rememberInlineCodeBackdrop(styled)
    val scroll = rememberScrollState()
    val editorFocus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { editorFocus.requestFocus() } }

    val sendAndClose: (String) -> Unit = { text ->
        onSend(text)
        onDismiss()
    }

    Dialog(
        onDismissRequest = onDismiss,
        properties =
            DialogProperties(
                usePlatformDefaultWidth = false,
                decorFitsSystemWindows = false,
            ),
    ) {
        SyncDialogSystemBarsAppearance()
        Column(
            modifier =
                Modifier.fillMaxSize()
                    .background(baseSurfaceColor())
                    .windowInsetsPadding(WindowInsets.systemBars)
                    .imePadding()
                    .chatKeyboardShortcuts(
                        ChatShortcutHandlers(
                            onSend = {
                                val dictating =
                                    talk != null &&
                                        talk.state.value.active &&
                                        talk.state.value.phase != SpeechPhase.Finishing &&
                                        !talk.holding
                                if (dictating) {
                                    talk.finish(send = true)
                                    return@ChatShortcutHandlers true
                                }
                                if (!canSend) return@ChatShortcutHandlers false
                                val text =
                                    if (clearOnSend) state.takeText() else state.text.toString()
                                sendAndClose(text)
                                true
                            },
                            onEscape = {
                                onDismiss()
                                true
                            },
                        ),
                    ),
        ) {
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .heightIn(min = 52.dp)
                        .padding(start = 18.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = Strings.composerExpandEditor(),
                    style = MiuixTheme.textStyles.headline2,
                    fontWeight = ZetaFontWeight.PageTitle,
                    color = colors.onBackground,
                    modifier = Modifier.weight(1f).semantics { heading() },
                )
                FlatIconButton(
                    icon = ZetaIcons.Collapse,
                    contentDescription = Strings.composerCollapseEditor(),
                    size = IconButtonSize.Large,
                    tint = colors.onBackground,
                    onClick = onDismiss,
                )
            }
            HorizontalDivider(color = colors.dividerLine)
            Column(
                modifier =
                    Modifier.weight(1f)
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 10.dp),
            ) {
                when {
                    slash.suggestions.isNotEmpty() ->
                        SlashSuggestions(
                            suggestions = slash.suggestions.toStableList(),
                            trigger = slash.trigger,
                            onPick = onPickSlash,
                        )
                    mention.suggestions.isNotEmpty() ->
                        FileMentionSuggestions(
                            suggestions = mention.suggestions,
                            onPick = onPickMention,
                        )
                }
                if (attachments.isNotEmpty() || files.isNotEmpty()) {
                    ComposerAttachments(attachments, files, onRemoveAttachment, onRemoveFile)
                }
                Box(
                    modifier = Modifier.weight(1f).fillMaxWidth().padding(top = 4.dp),
                    contentAlignment = Alignment.TopStart,
                ) {
                    if (state.text.isEmpty()) {
                        Text(
                            text = hint,
                            style = textStyle,
                            color = colors.fieldPlaceholder,
                            modifier = Modifier.semantics { hideFromAccessibility() },
                        )
                    }
                    BasicTextField(
                        state = state,
                        modifier =
                            Modifier.fillMaxSize()
                                .focusRequester(editorFocus)
                                .semantics { contentDescription = hint }
                                .inlineCodeBackdrop(backdrop, scroll),
                        enabled = enabled,
                        textStyle = textStyle,
                        outputTransformation = markdown,
                        onTextLayout = { result -> result()?.let { backdrop?.onTextLayout(it) } },
                        scrollState = scroll,
                        cursorBrush = SolidColor(colors.primary),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Default),
                        lineLimits = TextFieldLineLimits.MultiLine(minHeightInLines = 6),
                    )
                }
            }
            if (talk != null) {
                TalkBar(
                    talk = talk,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 6.dp),
                )
            }
            HorizontalDivider(color = colors.dividerLine)
            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Spacer(Modifier.weight(1f))
                if (talk != null) MicButton(talk, enabled)
                SendButton(
                    state = state,
                    talk = talk,
                    busy = busy,
                    enabled = enabled,
                    sendEnabled = sendEnabled,
                    attachments = attachments,
                    files = files,
                    clearOnSend = clearOnSend,
                    onSend = sendAndClose,
                    onStop = onStop,
                )
            }
        }
    }
}
