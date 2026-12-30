package com.dzshzx.zeta.ui.chat

import android.view.WindowInsetsController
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
import androidx.compose.runtime.SideEffect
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
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 超过 3 行时浮在输入框右上角的紧凑展开钮：视觉 32dp 与底栏发送键中轴对齐。 */
@Composable
internal fun ExpandEditorButton(onClick: () -> Unit, modifier: Modifier = Modifier) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            modifier
                .size(32.dp)
                .clip(CircleShape)
                .background(
                    colors.onBackground.copy(alpha = if (colors.isDark) 0.12f else 0.07f),
                )
                .semantics { contentDescription = Strings.composerExpandEditor() }
                .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = ZetaIcons.Expand,
            contentDescription = null,
            tint = colors.onSurfaceVariantSummary,
            modifier = Modifier.size(ZetaIconSize.Md),
        )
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
    harness: String,
    clearOnSend: Boolean,
    offlineHint: String? = null,
    markdown: ComposerMarkdownStyle? = null,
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
    val hint =
        offlineHint ?: if (busy) Strings.composerHintBusy(tool) else Strings.composerHintIdle(tool)
    val resolvedMarkdown =
        markdown
            ?: run {
                val answer = rememberMarkdownStyle(MarkdownTone.Answer)
                remember(answer) { ComposerMarkdownStyle(answer) }
            }
    val styled = resolvedMarkdown.styled(state.text.toString())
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
        SyncFullScreenDialogSystemBarsAppearance()
        Column(
            modifier =
                Modifier.fillMaxSize()
                    .background(baseSurfaceColor())
                    .windowInsetsPadding(WindowInsets.systemBars)
                    .imePadding()
                    .chatKeyboardShortcuts(
                        ChatShortcutHandlers(
                            onSend = {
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
                        .padding(
                            start = 18.dp,
                            end = ZetaSpacing.XsPlus,
                            top = ZetaSpacing.XsPlus,
                            bottom = ZetaSpacing.XsPlus,
                        ),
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
                        .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.SmPlus),
            ) {
                when {
                    slash.suggestions.isNotEmpty() ->
                        SlashSuggestions(
                            suggestions = slash.suggestions.toStableList(),
                            trigger = slash.trigger,
                            onPick = onPickSlash,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                    mention.suggestions.isNotEmpty() ->
                        FileMentionSuggestions(
                            suggestions = mention.suggestions,
                            onPick = onPickMention,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                }
                if (attachments.isNotEmpty() || files.isNotEmpty()) {
                    ComposerAttachments(
                        attachments = attachments,
                        files = files,
                        onRemoveAttachment = onRemoveAttachment,
                        onRemoveFile = onRemoveFile,
                        onBeforeOpenPreview = onDismiss,
                    )
                }
                Box(
                    modifier = Modifier.weight(1f).fillMaxWidth().padding(top = ZetaSpacing.Xs),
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
                        outputTransformation = resolvedMarkdown,
                        onTextLayout = { result -> result()?.let { backdrop?.onTextLayout(it) } },
                        scrollState = scroll,
                        cursorBrush = SolidColor(colors.primary),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Default),
                        lineLimits = TextFieldLineLimits.MultiLine(minHeightInLines = 6),
                    )
                }
            }
            HorizontalDivider(color = colors.dividerLine)
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(horizontal = ZetaSpacing.MdPlus, vertical = ZetaSpacing.Sm),
                horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Md, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Spacer(Modifier.weight(1f))
                SendButton(
                    state = state,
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

@Composable
private fun SyncFullScreenDialogSystemBarsAppearance() {
    val isLight = MiuixTheme.colorScheme.background.luminance() >= 0.5f
    val view = LocalView.current
    SideEffect {
        val window = (view.parent as? DialogWindowProvider)?.window ?: return@SideEffect
        window.isNavigationBarContrastEnforced = false
        val mask =
            WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or
                WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
        window.insetsController?.setSystemBarsAppearance(if (isLight) mask else 0, mask)
    }
}
