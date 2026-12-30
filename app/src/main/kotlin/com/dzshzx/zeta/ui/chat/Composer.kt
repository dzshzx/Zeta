package com.dzshzx.zeta.ui.chat

import android.net.Uri
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.SoftwareKeyboardController
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.HarnessOption
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.PickedFile
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ComposerPermission
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.emptyStableList
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ComposerActionCircle
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PickerList
import com.dzshzx.zeta.ui.components.miuix.PickerRow
import com.dzshzx.zeta.ui.components.miuix.Thumbnail
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.disabledButton
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.settings.choiceEntries
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 工具 [harness]
 * 能用的权限模式和名字，按工具描述里的先后。聊天页用中枢给的模式清单（[com.dzshzx.zeta.core.Conversation.permissionModes]），
 * 配置页、定时任务、通知触发和中枢还没推来时用它。
 */
fun permissionModesOf(desc: HarnessDesc): List<Pair<String, String>> =
    desc.permissionModeOptions.map { it.value to it.label }

fun permissionModesOf(harness: String): List<Pair<String, String>> =
    permissionModesOf(Harnesses.desc(harness))

fun toolPermissionsOf(desc: HarnessDesc): List<Pair<String, String>> =
    desc.toolPermissionOptions.map { it.value to it.label }

fun toolPermissionsOf(harness: String): List<Pair<String, String>> =
    toolPermissionsOf(Harnesses.desc(harness))

fun permissionModeLabel(mode: String, harness: String? = null): String =
    Harnesses.permissionModeLabel(mode, harness)

/**
 * 输入卡片：圆角面板里是输入框，下面是底栏：左边固定为附件键 `+` 与 [tools]（权限、模型、思考、用量，共 5 键），右边是圆形发送/停止键，
 * 空出来的地方在中间。底栏只放定宽的图标按钮（[BarButton]、[BarMenuButton]，保持 36dp/20dp 紧凑尺寸），间距在这里统一给。
 */
@Composable
fun Composer(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    attachments: StableList<Attachment> = emptyStableList(),
    files: StableList<FileUpload> = emptyStableList(),
    onPickMedia: () -> Unit,
    onTakePhoto: () -> Unit,
    onPickFiles: () -> Unit,
    onEnterPath: () -> Unit,
    onOpenPrompts: () -> Unit,
    onRemoveAttachment: (Attachment) -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
    modifier: Modifier = Modifier,
    slash: ComposerSlashState = ComposerSlashState(),
    onPickSlash: (String) -> Unit = {},
    mention: ComposerMentionState = ComposerMentionState(),
    onPickMention: (MentionFileEntry) -> Unit = {},
    fullScreenOpen: Boolean? = null,
    onFullScreenOpenChange: ((Boolean) -> Unit)? = null,
    enableFullScreenEditor: Boolean = true,
    tools: @Composable () -> Unit = {},
    focus: FocusRequester = remember { FocusRequester() },
    onInputFocused: (() -> Unit)? = null,
    onTypingWithImeChange: ((Boolean) -> Unit)? = null,
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
    clearOnSend: Boolean = true,
    sendEnabled: Boolean = enabled,
    offlineHint: String? = null,
    nextSuggestion: String? = null,
    hasPendingPrompt: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val keyboard = LocalSoftwareKeyboardController.current
    val latestOnInputFocused by rememberUpdatedState(onInputFocused)
    val onFillSuggestion: (String) -> Unit =
        remember(state, focus, keyboard) {
            { suggestion ->
                fillNextSuggestion(
                    state = state,
                    suggestion = suggestion,
                    focus = focus,
                    keyboard = keyboard,
                    onInputFocused = latestOnInputFocused,
                )
            }
        }
    val landscapeCompact = rememberWindowLayout().isLandscapeCompact
    var tightBoundedHeight by remember { mutableStateOf(false) }
    val compactHeight = landscapeCompact || tightBoundedHeight
    var localFullScreen by remember { mutableStateOf(false) }
    val isFullScreen = fullScreenOpen ?: localFullScreen
    val setFullScreen: (Boolean) -> Unit = { open ->
        if (onFullScreenOpenChange != null) onFullScreenOpenChange(open) else localFullScreen = open
    }
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val markdown = remember(answer) { ComposerMarkdownStyle(answer) }
    val textStyle = ZetaType.Body.copy(color = colors.onBackground)
    Box(
        modifier =
            modifier.fillMaxWidth().layout { measurable, constraints ->
                val nextTight =
                    constraints.hasBoundedHeight &&
                        constraints.maxHeight < CompactComposerHeightThreshold.roundToPx()
                val placeable = measurable.measure(constraints)
                layout(placeable.width, placeable.height) {
                    if (tightBoundedHeight != nextTight) {
                        tightBoundedHeight = nextTight
                    }
                    placeable.placeRelative(0, 0)
                }
            },
    ) {
        Box(modifier = Modifier.matchParentSize().chatPanelSurface())
        InPanelSurface {
            val hasSuggestions =
                !isFullScreen &&
                    (slash.suggestions.isNotEmpty() || mention.suggestions.isNotEmpty())
            val lang = UiLanguage.current
            val attachEntries =
                remember(
                    onTakePhoto,
                    onPickMedia,
                    onPickFiles,
                    onEnterPath,
                    onOpenPrompts,
                    lang,
                ) {
                    attachmentMenuEntries(
                            onTakePhoto = onTakePhoto,
                            onPickMedia = onPickMedia,
                            onPickFiles = onPickFiles,
                            onEnterPath = onEnterPath,
                            onOpenPrompts = onOpenPrompts,
                        )
                        .toStableList()
                }
            val hasAttachments = !isFullScreen && (attachments.isNotEmpty() || files.isNotEmpty())
            val hasTopStrip = hasSuggestions || hasAttachments
            val eligibleSuggestion =
                if (isFullScreen) null
                else
                    eligibleNextSuggestion(
                        suggestion = nextSuggestion,
                        busy = busy,
                        enabled = enabled,
                        sendEnabled = sendEnabled,
                        offlineHint = offlineHint,
                        attachments = attachments,
                        files = files,
                        hasPendingPrompt = hasPendingPrompt,
                    )
            BottomAnchoredColumn(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(
                            start = ZetaSpacing.Md,
                            end = ZetaSpacing.Md,
                            top = if (hasTopStrip) ZetaSpacing.Md else ZetaSpacing.Xs,
                            bottom = ZetaSpacing.Md,
                        ),
                top = {
                    BottomAnchoredColumn(
                        modifier = Modifier.fillMaxWidth(),
                        top = {
                            if (hasSuggestions) {
                                when {
                                    slash.suggestions.isNotEmpty() -> {
                                        SlashSuggestions(
                                            suggestions = slash.suggestions.toStableList(),
                                            trigger = slash.trigger,
                                            onPick = onPickSlash,
                                        )
                                    }
                                    mention.suggestions.isNotEmpty() -> {
                                        FileMentionSuggestions(
                                            suggestions = mention.suggestions,
                                            onPick = onPickMention,
                                        )
                                    }
                                }
                            }
                        },
                        bottom = {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                if (
                                    !isFullScreen &&
                                        (attachments.isNotEmpty() || files.isNotEmpty())
                                ) {
                                    ComposerAttachments(
                                        attachments = attachments,
                                        files = files,
                                        onRemoveAttachment = onRemoveAttachment,
                                        onRemoveFile = onRemoveFile,
                                        compact = compactHeight,
                                    )
                                }
                                ComposerField(
                                    state = state,
                                    busy = busy,
                                    enabled = enabled,
                                    eligibleSuggestion = eligibleSuggestion,
                                    textStyle = textStyle,
                                    markdown = markdown,
                                    focus = focus,
                                    onInputFocused = onInputFocused,
                                    onTypingWithImeChange = onTypingWithImeChange,
                                    harness = harness,
                                    offlineHint = offlineHint,
                                    compactHeight = compactHeight,
                                    compactSuggestions = hasSuggestions,
                                    onExpandFullScreen =
                                        if (enableFullScreenEditor) {
                                            { setFullScreen(true) }
                                        } else {
                                            null
                                        },
                                )
                            }
                        },
                    )
                },
                bottom = {
                    ComposerActionRow(
                        state = state,
                        busy = busy,
                        enabled = enabled,
                        sendEnabled = sendEnabled,
                        attachments = attachments,
                        files = files,
                        eligibleSuggestion = eligibleSuggestion,
                        onFillSuggestion = onFillSuggestion,
                        attachEntries = attachEntries,
                        tools = tools,
                        clearOnSend = clearOnSend,
                        onSend = onSend,
                        onStop = onStop,
                    )
                },
            )
        }
    }
    if (enableFullScreenEditor) {
        ComposerFullScreenEditor(
            show = isFullScreen,
            onDismiss = { setFullScreen(false) },
            state = state,
            busy = busy,
            enabled = enabled,
            sendEnabled = sendEnabled,
            textStyle = textStyle,
            attachments = attachments,
            files = files,
            onRemoveAttachment = onRemoveAttachment,
            onRemoveFile = onRemoveFile,
            onSend = onSend,
            onStop = onStop,
            slash = slash,
            onPickSlash = onPickSlash,
            mention = mention,
            onPickMention = onPickMention,
            harness = harness,
            clearOnSend = clearOnSend,
            offlineHint = offlineHint,
            markdown = markdown,
        )
    }
}

@Composable
private fun ComposerActionRow(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    sendEnabled: Boolean,
    attachments: StableList<Attachment>,
    files: StableList<FileUpload>,
    eligibleSuggestion: String?,
    onFillSuggestion: (String) -> Unit,
    attachEntries: StableList<MenuEntry>,
    tools: @Composable () -> Unit,
    clearOnSend: Boolean,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    Layout(
        modifier = Modifier.fillMaxWidth().padding(top = ZetaSpacing.Xxs),
        contents =
            listOf(
                {
                    BarMenuButton(
                        description = Strings.composerAttach(),
                        entries = attachEntries,
                        enabled = enabled,
                    ) {
                        Icon(imageVector = ZetaIcons.Plus, contentDescription = null)
                    }
                },
                tools,
                {
                    SendButton(
                        state = state,
                        busy = busy,
                        enabled = enabled,
                        sendEnabled = sendEnabled,
                        attachments = attachments,
                        files = files,
                        eligibleSuggestion = eligibleSuggestion,
                        onFillSuggestion = onFillSuggestion,
                        clearOnSend = clearOnSend,
                        onSend = onSend,
                        onStop = onStop,
                    )
                },
            ),
    ) { (attachMeasurables, toolMeasurables, trailingMeasurables), constraints ->
        val bounded = constraints.hasBoundedWidth
        val totalCount = attachMeasurables.size + toolMeasurables.size + trailingMeasurables.size
        val gapDp =
            if (bounded) {
                composerToolGap(constraints.maxWidth.toDp(), totalCount) ?: ComposerToolGapLeast
            } else {
                ComposerToolGap
            }
        val gapPx = gapDp.roundToPx()
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val attachPlaceables = attachMeasurables.map { it.measure(loose) }
        val toolPlaceables = toolMeasurables.map { it.measure(loose) }
        val trailingPlaceables = trailingMeasurables.map { it.measure(loose) }
        val rowHeight =
            maxOf(
                attachPlaceables.maxOfOrNull { it.height } ?: 0,
                toolPlaceables.maxOfOrNull { it.height } ?: 0,
                trailingPlaceables.maxOfOrNull { it.height } ?: 0,
            )
        val totalWidth =
            attachPlaceables.sumOf { it.width } +
                toolPlaceables.sumOf { it.width } +
                trailingPlaceables.sumOf { it.width } +
                gapPx * (totalCount - 1).coerceAtLeast(0)
        val layoutWidth =
            if (bounded) constraints.maxWidth else totalWidth.coerceAtLeast(constraints.minWidth)
        val layoutHeight = rowHeight.coerceAtLeast(constraints.minHeight)
        val extra = if (bounded) (layoutWidth - totalWidth).coerceAtLeast(0) else 0
        layout(layoutWidth, layoutHeight) {
            var x = 0
            attachPlaceables.forEach { placeable ->
                placeable.placeRelative(x, (layoutHeight - placeable.height) / 2)
                x += placeable.width + gapPx
            }
            toolPlaceables.forEach { placeable ->
                placeable.placeRelative(x, (layoutHeight - placeable.height) / 2)
                x += placeable.width + gapPx
            }
            x += extra
            trailingPlaceables.forEach { placeable ->
                placeable.placeRelative(x, (layoutHeight - placeable.height) / 2)
                x += placeable.width + gapPx
            }
        }
    }
}

private val ComposerToolGap = 6.dp

private val ComposerToolGapLeast = ZetaSpacing.Xxs

/** 一行放 [buttons] 个键时的间距：放不下先收紧，收到头还放不下返回 null。 */
internal fun composerToolGap(width: Dp, buttons: Int): Dp? {
    if (buttons <= 1) return ComposerToolGap
    val room = (width - IconButtonSize.Medium.box * buttons) / (buttons - 1)
    return room.coerceAtMost(ComposerToolGap).takeIf { it >= ComposerToolGapLeast }
}

internal fun hasSomethingToSend(
    enabled: Boolean,
    text: CharSequence,
    attachments: List<Attachment>,
    files: List<FileUpload>,
): Boolean =
    enabled &&
        files.none { it.uploading } &&
        (text.isNotBlank() || attachments.isNotEmpty() || files.any { it.path != null })

internal const val MAX_SUGGESTION_LINES = 3

internal fun suggestionPlaceholderMaxLines(maxHeightInLines: Int): Int =
    minOf(MAX_SUGGESTION_LINES, maxHeightInLines.coerceAtLeast(1))

internal fun eligibleNextSuggestion(
    suggestion: String?,
    busy: Boolean,
    enabled: Boolean,
    sendEnabled: Boolean,
    offlineHint: String?,
    attachments: List<Attachment>,
    files: List<FileUpload>,
    hasPendingPrompt: Boolean = false,
): String? {
    if (
        busy ||
            !enabled ||
            !sendEnabled ||
            offlineHint != null ||
            attachments.isNotEmpty() ||
            files.isNotEmpty() ||
            hasPendingPrompt
    ) {
        return null
    }
    return suggestion?.trim()?.takeIf { it.isNotEmpty() }
}

internal fun activeNextSuggestion(
    suggestion: String?,
    text: CharSequence,
    busy: Boolean,
    enabled: Boolean,
    sendEnabled: Boolean,
    offlineHint: String?,
    attachments: List<Attachment>,
    files: List<FileUpload>,
    hasPendingPrompt: Boolean = false,
): String? =
    if (text.isNotEmpty()) null
    else
        eligibleNextSuggestion(
            suggestion = suggestion,
            busy = busy,
            enabled = enabled,
            sendEnabled = sendEnabled,
            offlineHint = offlineHint,
            attachments = attachments,
            files = files,
            hasPendingPrompt = hasPendingPrompt,
        )

internal enum class SendButtonMode {
    Stop,
    Send,
    FillSuggestion,
    Disabled,
}

internal fun resolveSendButtonMode(
    busy: Boolean,
    canSend: Boolean,
    activeSuggestion: String?,
): SendButtonMode =
    when {
        busy && !canSend -> SendButtonMode.Stop
        canSend -> SendButtonMode.Send
        activeSuggestion != null -> SendButtonMode.FillSuggestion
        else -> SendButtonMode.Disabled
    }

internal fun fillNextSuggestion(
    state: TextFieldState,
    suggestion: String,
    focus: FocusRequester,
    keyboard: SoftwareKeyboardController? = null,
    onInputFocused: (() -> Unit)? = null,
) {
    state.edit {
        replace(0, length, suggestion)
        selection = TextRange(length)
    }
    if (runCatching { focus.requestFocus() }.isSuccess) {
        onInputFocused?.invoke()
        keyboard?.show()
    }
}

private val CompactComposerHeightThreshold = 200.dp
private val MinSuggestionsHeight = ZetaControlSize.Sm
private val SuggestionsMaxHeight = 232.dp
private val SuggestionsHorizontalPadding = 6.dp

private val SuggestionsMinHeightMeasurePolicy = MeasurePolicy { measurables, constraints ->
    if (constraints.hasBoundedHeight && constraints.maxHeight < MinSuggestionsHeight.roundToPx()) {
        return@MeasurePolicy layout(0, 0) {}
    }
    val placeable = measurables.firstOrNull()?.measure(constraints)
    if (placeable == null) {
        layout(0, 0) {}
    } else {
        layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
    }
}

private class SeenSuggestionsKey {
    var value: Any? = null
}

@Composable
internal fun ComposerSuggestionsShell(
    resetKey: Any,
    modifier: Modifier = Modifier,
    content: LazyListScope.() -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val listState = rememberLazyListState()
    val seen = remember(listState) { SeenSuggestionsKey() }
    SideEffect {
        val before = seen.value
        seen.value = resetKey
        if (before != null && before != resetKey) {
            listState.requestScrollToItem(0)
        }
    }
    Layout(
        modifier = modifier.fillMaxWidth(),
        measurePolicy = SuggestionsMinHeightMeasurePolicy,
        content = {
            BottomAnchoredColumn(
                modifier = Modifier.fillMaxWidth(),
                top = {
                    PickerList(
                        state = listState,
                        modifier =
                            Modifier.fillMaxWidth()
                                .heightIn(max = SuggestionsMaxHeight)
                                .padding(
                                    start = SuggestionsHorizontalPadding,
                                    end = SuggestionsHorizontalPadding,
                                    bottom = ZetaSpacing.Xs,
                                ),
                        content = content,
                    )
                },
                bottom = {
                    Column(Modifier.fillMaxWidth()) {
                        HorizontalDivider(
                            modifier = Modifier.padding(horizontal = SuggestionsHorizontalPadding),
                            color = colors.dividerLine,
                        )
                        Spacer(Modifier.height(ZetaSpacing.Xs))
                    }
                },
            )
        },
    )
}

@Composable
internal fun SlashSuggestions(
    suggestions: StableList<SlashCommand>,
    trigger: Char,
    onPick: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    ComposerSuggestionsShell(resetKey = suggestions, modifier = modifier) {
        items(
            suggestions,
            key = { it.name },
            contentType = { "slash_command" },
        ) { command ->
            SlashSuggestionRow(command, trigger) { onPick(command.name) }
        }
    }
}

@Composable
private fun SlashSuggestionRow(
    command: SlashCommand,
    trigger: Char = '/',
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val hintStyle =
        MiuixTheme.textStyles.body2.toSpanStyle().copy(color = colors.onSurfaceVariantSummary)
    PickerRow(
        title =
            buildAnnotatedString {
                append("$trigger${command.name}")
                if (command.argumentHint.isNotBlank()) {
                    withStyle(hintStyle) { append("  ${command.argumentHint}") }
                }
            },
        onClick = onClick,
        subtitle = command.description.ifBlank { null },
        titleColor = colors.primary,
    )
}

private val AttachmentsBottomPadding = 6.dp
private val CompactAttachmentThumbnailSize = ZetaControlSize.Sm

@Composable
internal fun ComposerAttachments(
    attachments: StableList<Attachment>,
    files: StableList<FileUpload>,
    onRemoveAttachment: (Attachment) -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    compact: Boolean = false,
    onBeforeOpenPreview: (() -> Unit)? = null,
) {
    val scroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    var viewingDraftGallery by remember { mutableStateOf<Pair<List<ImageRef>, Int>?>(null) }
    val thumbnailSize = if (compact) CompactAttachmentThumbnailSize else AttachmentThumbnailSize
    val bottomPadding = if (compact) ZetaSpacing.Xs else AttachmentsBottomPadding

    fun openDraftImage(clickedFile: FileUpload?, clickedAttachment: Attachment?) {
        scope.launch {
            val entries = ArrayList<ImageRef>()
            var start = 0
            for (f in files) {
                if (
                    !f.failed &&
                        (f.imagePreview != null || f.path?.let(AttachedPaths::isImage) == true)
                ) {
                    val ref = draftFileImageRef(f) ?: continue
                    if (f === clickedFile) start = entries.size
                    entries += ref
                }
            }
            for (att in attachments) {
                if (att === clickedAttachment) start = entries.size
                entries += draftImageRef(att, null)
            }
            if (entries.isNotEmpty()) {
                viewingDraftGallery = entries to start.coerceIn(0, entries.lastIndex)
            }
        }
    }

    Row(
        modifier =
            Modifier.fillMaxWidth()
                .horizontalScrollOnOverflow(scroll)
                .padding(
                    start = ZetaSpacing.Xs,
                    end = ZetaSpacing.Xs,
                    top = ZetaSpacing.Xxs,
                    bottom = bottomPadding,
                ),
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        files.forEach { file ->
            if (
                !file.failed &&
                    (file.imagePreview != null || file.path?.let(AttachedPaths::isImage) == true)
            ) {
                UploadThumbnail(
                    file = file,
                    size = thumbnailSize,
                    onOpen = { openDraftImage(file, null) },
                ) {
                    onRemoveFile(file)
                }
                return@forEach
            }
            if (!file.failed && file.isVideo) {
                UploadVideoThumbnail(
                    file = file,
                    size = thumbnailSize,
                    compact = compact,
                    onBeforeOpenPreview = onBeforeOpenPreview,
                ) {
                    onRemoveFile(file)
                }
                return@forEach
            }
            FileChip(
                name = uploadLabel(file),
                folder = AttachedPaths.isFolder(file.path.orEmpty()),
                iconName = file.path?.let(AttachedPaths::label) ?: file.rawName,
            ) {
                FlatIconButton(
                    icon = MiuixSymbolIcons.Close1,
                    contentDescription = Strings.composerRemove(),
                    size = IconButtonSize.Mini,
                    tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                ) {
                    onRemoveFile(file)
                }
            }
        }
        attachments.forEach { attachment ->
            AttachmentThumbnail(
                attachment = attachment,
                description = Strings.composerImageAttachment(),
                size = thumbnailSize,
                onOpen = { openDraftImage(null, attachment) },
                onRemove = { onRemoveAttachment(attachment) },
            )
        }
    }
    viewingDraftGallery?.let { (refs, start) ->
        ImageViewer(refs, start) { viewingDraftGallery = null }
    }
}

private fun uploadLabel(file: FileUpload): String =
    when {
        file.failed -> Strings.composerUploadFailed(file.name)
        file.uploading -> Strings.composerUploading(file.name)
        else -> file.name
    }

@Composable
private fun UploadThumbnail(
    file: FileUpload,
    size: Dp = AttachmentThumbnailSize,
    onOpen: () -> Unit,
    onRemove: () -> Unit,
) {
    val preview = file.imagePreview
    val path = file.path
    val modifier = Modifier.alpha(if (file.uploading) 0.5f else 1f)
    when {
        preview != null ->
            Thumbnail(
                image = preview,
                contentDescription = file.name,
                size = size,
                modifier = modifier,
                onClick = onOpen,
                onRemove = onRemove,
            )
        path != null ->
            ChatThumbnail(
                ref = FileImage(AttachedPaths.path(path)),
                size = size,
                modifier = modifier,
                onOpen = onOpen,
                onRemove = onRemove,
            )
    }
}

@Composable
private fun UploadVideoThumbnail(
    file: FileUpload,
    size: Dp = AttachmentThumbnailSize,
    compact: Boolean = false,
    onBeforeOpenPreview: (() -> Unit)? = null,
    onRemove: () -> Unit,
) {
    val filePreview = LocalFilePreviewHost.current
    val focusManager = LocalFocusManager.current
    val localUri = remember(file.local) { file.local?.localUri()?.let(Uri::parse) }
    val remotePath = file.path?.let(AttachedPaths::path)
    val canPreview = filePreview != null && (localUri != null || !remotePath.isNullOrBlank())
    val modifier = Modifier.alpha(if (file.uploading) 0.5f else 1f)
    val openPreview: (() -> Unit)? =
        if (canPreview) {
            {
                focusManager.clearFocus()
                onBeforeOpenPreview?.invoke()
                if (localUri != null) {
                    filePreview.openMedia =
                        MediaPreviewTarget(
                            title = file.rawName,
                            backend = filePreview.backend,
                            path = remotePath.orEmpty(),
                            isVideo = true,
                            size = file.sizeBytes ?: 0L,
                            mime = file.mimeType.orEmpty(),
                            localUri = localUri,
                        )
                } else if (!remotePath.isNullOrBlank()) {
                    filePreview.openFileLink(FileLinkTarget(remotePath))
                }
            }
        } else {
            null
        }
    Thumbnail(
        image = file.videoPreview,
        contentDescription = file.name,
        size = size,
        modifier = modifier,
        onClick = openPreview,
        onClickLabel = if (canPreview) Strings.filePreviewPlay() else null,
        onRemove = onRemove,
        overlay = { VideoPlayBadge(compact = compact) },
    )
}

@Composable
private fun VideoPlayBadge(compact: Boolean) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            Modifier.size(if (compact) ZetaIconSize.Lg else ZetaControlSize.Compact)
                .clip(CircleShape)
                .background(colors.windowDimming),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = MiuixSymbolIcons.Play,
            contentDescription = null,
            modifier = Modifier.size(if (compact) ZetaIconSize.Xs else ZetaIconSize.Sm),
            tint = colors.onPrimary,
        )
    }
}

private val AttachmentThumbnailSize = 64.dp

@Composable
private fun AttachmentThumbnail(
    attachment: Attachment,
    description: String,
    onOpen: () -> Unit,
    onRemove: () -> Unit,
    modifier: Modifier = Modifier,
    size: Dp = AttachmentThumbnailSize,
) {
    Thumbnail(
        image = attachment.preview,
        contentDescription = description,
        size = size,
        modifier = modifier,
        onClick = onOpen,
        onRemove = onRemove,
    )
}

private const val MAX_ORIGINAL_VIEW_BYTES = 32L * 1024 * 1024

private suspend fun draftFileImageRef(file: FileUpload): ImageRef? {
    val local = file.local
    if (local != null) {
        val localUri = local.localUri()
        if (localUri != null && localUri.startsWith("file://")) {
            val f = Uri.parse(localUri).path?.let { java.io.File(it) }
            if (f != null && f.isFile && f.canRead()) {
                return com.dzshzx.zeta.core.LocalImage(f, file.rawName)
            }
        }
        val bytes =
            withContext(Dispatchers.IO) {
                runCatching {
                    val size = local.size()
                    if (size != null && size > MAX_ORIGINAL_VIEW_BYTES) null
                    else local.open()?.use { it.readBytes() }
                }
                    .getOrNull()
            }
        if (bytes != null) {
            return InlineImage(
                "draft-original:" + file.id,
                Base64.getEncoder().encodeToString(bytes),
            )
        }
    }
    return file.path?.let { FileImage(AttachedPaths.path(it)) }
}

private suspend fun draftImageRef(attachment: Attachment, local: PickedFile?): ImageRef {
    val original = local?.let { file ->
        withContext(Dispatchers.IO) {
            runCatching {
                val size = file.size()
                if (size != null && size > MAX_ORIGINAL_VIEW_BYTES) null
                else file.open()?.use { it.readBytes() }
            }
                .getOrNull()
        }
    }
    return if (original != null)
        InlineImage(
            "draft-original:" + attachment.id,
            Base64.getEncoder().encodeToString(original),
        )
    else InlineImage("draft:" + attachment.id, attachment.base64)
}

private val FieldHorizontalPadding = ZetaSpacing.Sm
private val FieldExpandEndPadding = ZetaControlSize.Lg
private val FieldVerticalPadding = ZetaSpacing.Sm

@Composable
private fun ComposerField(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    eligibleSuggestion: String?,
    textStyle: TextStyle,
    markdown: ComposerMarkdownStyle,
    focus: FocusRequester,
    onInputFocused: (() -> Unit)? = null,
    onTypingWithImeChange: ((Boolean) -> Unit)? = null,
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
    offlineHint: String? = null,
    compactHeight: Boolean = false,
    compactSuggestions: Boolean = false,
    onExpandFullScreen: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val density = LocalDensity.current
    val tool = com.dzshzx.zeta.core.Harnesses.shortTitle(harness)
    val defaultHint =
        offlineHint ?: if (busy) Strings.composerHintBusy(tool) else Strings.composerHintIdle(tool)
    val activeSuggestion = eligibleSuggestion?.takeIf { state.text.isEmpty() }
    val shownHint = activeSuggestion ?: defaultHint
    val fieldDescription =
        if (activeSuggestion != null) Strings.composerNextSuggestionHint(activeSuggestion)
        else defaultHint
    // 行内代码的圆角底块与 outputTransformation 共用同一份 styled；草稿超限降级时同步清空样式与底块注解
    val styled = markdown.styled(state.text.toString())
    val backdrop = rememberInlineCodeBackdrop(styled)
    val scroll = rememberScrollState()
    val fieldFocused = remember { mutableStateOf(false) }
    val imeVisibleRef = remember { BooleanArray(1) }
    val latestOnInputFocused by rememberUpdatedState(onInputFocused)
    var lineCount by remember { mutableIntStateOf(1) }
    var placeholderHeightPx by remember { mutableIntStateOf(0) }
    val showExpand = onExpandFullScreen != null && state.text.isNotEmpty() && lineCount > 3
    val maxHeightInLines =
        when {
            compactHeight && compactSuggestions -> 1
            compactHeight -> 2
            compactSuggestions -> 3
            else -> 6
        }
    val placeholderMaxLines =
        if (activeSuggestion != null) suggestionPlaceholderMaxLines(maxHeightInLines)
        else Int.MAX_VALUE
    ClearFocusOnImeHide(
        isFieldFocused = { fieldFocused.value },
        onImeVisibleChange = { imeVisibleRef[0] = it },
        onTypingWithImeChange = onTypingWithImeChange,
    )
    val fieldEndPadding by
        animateDpAsState(
            targetValue = if (showExpand) FieldExpandEndPadding else FieldHorizontalPadding,
            animationSpec = ZetaMotion.spatialSnappy(Dp.VisibilityThreshold),
            label = "composer-expand-padding",
        )
    val fieldMinHeight = if (compactHeight) ZetaControlSize.Compact else ZetaControlSize.Touch
    val effectiveMinHeight =
        if (state.text.isEmpty() && placeholderHeightPx > 0) {
            maxOf(fieldMinHeight, with(density) { placeholderHeightPx.toDp() })
        } else {
            fieldMinHeight
        }
    val fieldTopPadding = if (compactHeight) ZetaSpacing.Xs else FieldVerticalPadding
    val fieldBottomPadding = if (compactHeight) ZetaSpacing.Xs else FieldVerticalPadding
    Box(
        modifier = modifier.fillMaxWidth(),
        contentAlignment = Alignment.TopStart,
    ) {
        if (state.text.isEmpty()) {
            Text(
                text = shownHint,
                style = textStyle,
                color = colors.fieldPlaceholder,
                maxLines = placeholderMaxLines,
                overflow = TextOverflow.Ellipsis,
                modifier =
                    Modifier.fillMaxWidth()
                        .onSizeChanged { placeholderHeightPx = it.height }
                        .padding(
                            start = FieldHorizontalPadding,
                            end = fieldEndPadding,
                            top = fieldTopPadding,
                            bottom = fieldBottomPadding,
                        )
                        .semantics { hideFromAccessibility() },
            )
        }
        BasicTextField(
            state = state,
            modifier =
                Modifier.fillMaxWidth()
                    .focusRequester(focus)
                    .pointerInput(Unit) {
                        awaitEachGesture {
                            awaitFirstDown(
                                requireUnconsumed = false,
                                pass = PointerEventPass.Initial,
                            )
                            if (fieldFocused.value && !imeVisibleRef[0]) {
                                latestOnInputFocused?.invoke()
                            }
                        }
                    }
                    .onFocusChanged { focusState ->
                        val wasFocused = fieldFocused.value
                        fieldFocused.value = focusState.isFocused
                        if (focusState.isFocused && !wasFocused) {
                            latestOnInputFocused?.invoke()
                        }
                    }
                    .semantics { contentDescription = fieldDescription },
            enabled = enabled,
            textStyle = textStyle,
            outputTransformation = markdown,
            onTextLayout = { result ->
                result()?.let { layout ->
                    backdrop?.onTextLayout(layout)
                    lineCount = layout.lineCount
                }
            },
            scrollState = scroll,
            cursorBrush = SolidColor(colors.primary),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Default),
            lineLimits =
                TextFieldLineLimits.MultiLine(
                    minHeightInLines = 1,
                    maxHeightInLines = maxHeightInLines,
                ),
            decorator = { innerTextField ->
                Box(
                    modifier =
                        Modifier.fillMaxWidth()
                            .defaultMinSize(minHeight = effectiveMinHeight)
                            .padding(
                                start = FieldHorizontalPadding,
                                end = fieldEndPadding,
                                top = fieldTopPadding,
                                bottom = fieldBottomPadding,
                            ),
                    contentAlignment = Alignment.TopStart,
                ) {
                    Box(Modifier.fillMaxWidth().inlineCodeBackdrop(backdrop, scroll)) {
                        innerTextField()
                    }
                }
            },
        )
        AnimatedVisibility(
            visible = showExpand,
            enter =
                fadeIn(ZetaMotion.EffectsFast) +
                    scaleIn(ZetaMotion.SpatialSnappy, initialScale = 0.8f),
            exit =
                fadeOut(ZetaMotion.EffectsFast) +
                    scaleOut(ZetaMotion.EffectsFast, targetScale = 0.8f),
            modifier =
                Modifier.align(Alignment.TopEnd)
                    .padding(top = ZetaSpacing.Xs, end = ZetaSpacing.Xxs),
        ) {
            ExpandEditorButton(onClick = { onExpandFullScreen?.invoke() })
        }
    }
}

private fun attachmentMenuEntries(
    onTakePhoto: () -> Unit,
    onPickMedia: () -> Unit,
    onPickFiles: () -> Unit,
    onEnterPath: () -> Unit,
    onOpenPrompts: () -> Unit,
): List<MenuEntry> =
    listOf(
        MenuEntry(
            listOf(
                MenuItem(
                    Strings.composerMenuCamera(),
                    MiuixSymbolIcons.TakePhoto,
                    onClick = onTakePhoto,
                ),
                MenuItem(
                    Strings.composerMenuMedia(),
                    MiuixSymbolIcons.Image,
                    onClick = onPickMedia,
                ),
                MenuItem(Strings.composerMenuFiles(), ZetaIcons.Paperclip, onClick = onPickFiles),
                MenuItem(
                    Strings.composerMenuEnterPath(),
                    MiuixSymbolIcons.Edit,
                    onClick = onEnterPath,
                ),
            ),
        ),
        MenuEntry(
            listOf(
                MenuItem(
                    Strings.composerMenuPrompts(),
                    MiuixSymbolIcons.Favorites,
                    onClick = onOpenPrompts,
                ),
            ),
        ),
    )

private enum class SendButtonGlyph {
    Stop,
    FillSuggestion,
    Send,
}

@Composable
internal fun SendButton(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    sendEnabled: Boolean,
    attachments: StableList<Attachment>,
    files: StableList<FileUpload>,
    clearOnSend: Boolean,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
    eligibleSuggestion: String? = null,
    onFillSuggestion: (String) -> Unit = {},
) {
    val latestEnabled by rememberUpdatedState(enabled)
    val latestSendEnabled by rememberUpdatedState(sendEnabled)
    val latestAttachments by rememberUpdatedState(attachments)
    val latestFiles by rememberUpdatedState(files)
    val latestEligibleSuggestion by rememberUpdatedState(eligibleSuggestion)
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
    val activeSuggestion by
        remember(state) {
            derivedStateOf {
                latestEligibleSuggestion?.takeIf { state.text.isEmpty() }
            }
        }
    val mode =
        resolveSendButtonMode(busy = busy, canSend = canSend, activeSuggestion = activeSuggestion)
    val glyph =
        when (mode) {
            SendButtonMode.Stop -> SendButtonGlyph.Stop
            SendButtonMode.FillSuggestion -> SendButtonGlyph.FillSuggestion
            SendButtonMode.Send,
            SendButtonMode.Disabled -> SendButtonGlyph.Send
        }
    val colors = MiuixTheme.colorScheme
    val fill =
        animateColorAsState(
            when (mode) {
                SendButtonMode.Stop -> colors.onBackground
                SendButtonMode.Send -> colors.primary
                SendButtonMode.FillSuggestion ->
                    colors.tintFill(colors.primary, if (colors.isDark) 0.24f else 0.14f)
                SendButtonMode.Disabled ->
                    colors.onBackground.copy(alpha = if (colors.isDark) 0.08f else 0.06f)
            },
            ZetaMotion.effectsFast(),
            label = "send-fill",
        )
    val interaction = remember { MutableInteractionSource() }
    val clickable = mode != SendButtonMode.Disabled
    Box(
        modifier =
            Modifier.size(IconButtonSize.Medium.box)
                .clip(CircleShape)
                .drawBehind { drawCircle(fill.value, ComposerActionCircle.toPx() / 2) }
                .then(
                    if (clickable) {
                        Modifier.clickable(
                            interactionSource = interaction,
                            indication = null,
                            role = Role.Button,
                            onClick = {
                                when (mode) {
                                    SendButtonMode.Stop -> onStop()
                                    SendButtonMode.Send ->
                                        onSend(
                                            if (clearOnSend) state.takeText()
                                            else state.text.toString(),
                                        )
                                    SendButtonMode.FillSuggestion ->
                                        activeSuggestion?.let(onFillSuggestion)
                                    SendButtonMode.Disabled -> Unit
                                }
                            },
                        )
                    } else {
                        Modifier.disabledButton(active = false)
                    },
                ),
        contentAlignment = Alignment.Center,
    ) {
        AnimatedContent(
            targetState = glyph,
            transitionSpec = {
                (fadeIn(ZetaMotion.EffectsFast) +
                        scaleIn(ZetaMotion.SpatialSnappy, initialScale = 0.72f))
                    .togetherWith(
                        fadeOut(ZetaMotion.EffectsFast) +
                            scaleOut(ZetaMotion.SpatialSnappy, targetScale = 0.72f),
                    )
                    .using(SizeTransform(clip = false))
            },
            label = "send-stop",
        ) { target ->
            Icon(
                imageVector =
                    when (target) {
                        SendButtonGlyph.Stop -> ZetaIcons.Stop
                        SendButtonGlyph.FillSuggestion -> ZetaIcons.FillSuggestion
                        SendButtonGlyph.Send -> ZetaIcons.ArrowUp
                    },
                contentDescription =
                    when (target) {
                        SendButtonGlyph.Stop -> Strings.composerStop()
                        SendButtonGlyph.FillSuggestion -> Strings.composerFillSuggestion()
                        SendButtonGlyph.Send -> Strings.composerSend()
                    },
                modifier = Modifier.size(IconButtonSize.Medium.icon),
                tint =
                    when (target) {
                        SendButtonGlyph.Stop -> colors.background
                        SendButtonGlyph.FillSuggestion -> colors.primary
                        SendButtonGlyph.Send ->
                            if (mode == SendButtonMode.Send) colors.onPrimary
                            else colors.disabledOnSurface
                    },
            )
        }
    }
}

internal fun TextFieldState.takeText(): String = text.toString().also { clearText() }

private fun permissionIcon(risk: String): ImageVector =
    when (risk) {
        HarnessOption.RISK_AUTO -> ZetaIcons.ShieldA
        HarnessOption.RISK_PLAN -> ZetaIcons.ShieldP
        HarnessOption.RISK_EDITS -> ZetaIcons.ShieldE
        HarnessOption.RISK_DANGER -> ZetaIcons.ShieldAlert
        else -> ZetaIcons.ShieldM
    }

/**
 * 对话的权限按钮：上面一组是 [modes]（中枢给的模式清单，没推来时按工具描述），工具有「本对话全部放行」时分隔线下多一项（只管这个对话，不改设置）。
 * 工具有逐项权限（[permissions]，中枢给的）时每项一个二级菜单，选了只管这个对话，再点一次取消，没选的照设置。 全部放行开没开、锁没锁都照核心给的
 * [allowAll]（没推来时当关着）：锁定（设置里的工具放行已是全部放行）时这一项打勾、不能点。开着时按钮用危险感叹号盾牌，否则按模式风险等级。
 */
@Composable
fun PermissionModeChip(
    harness: String,
    mode: String?,
    onChange: (String) -> Unit,
    modes: List<Pair<String, String>> = emptyList(),
    allowAll: AllowAll? = null,
    onAllowAll: (Boolean) -> Unit = {},
    modeLabel: String = "",
    permissions: List<ComposerPermission> = emptyList(),
    onPermission: (key: String, value: String) -> Unit = { _, _ -> },
) {
    val lang = UiLanguage.current
    val latestOnChange by rememberUpdatedState(onChange)
    val latestOnAllowAll by rememberUpdatedState(onAllowAll)
    val latestOnPermission by rememberUpdatedState(onPermission)
    val desc = Harnesses.desc(harness)
    val hasAllowAll = desc.caps.allowAll
    val on = hasAllowAll && allowAll?.on == true
    val locked = allowAll?.locked == true
    val risk = if (on) HarnessOption.RISK_DANGER else desc.permissionModeRisk(mode)
    val icon = permissionIcon(risk)
    val label = modeLabel.ifEmpty { mode?.let { permissionModeLabel(it, harness) }.orEmpty() }
    val entries =
        remember(harness, mode, modes, allowAll, permissions, lang) {
            val permissionItems = permissions.map { field ->
                MenuItem(
                    text = field.name,
                    summary = field.label,
                    children =
                        choiceEntries(
                            latest = field.choices,
                            selected = field.value,
                            onPick = { latestOnPermission(field.key, it) },
                        ),
                )
            }
            val allowAllItem =
                MenuItem(
                    text = Strings.composerAgyAllowAll(),
                    summary =
                        if (locked) Strings.composerAgyAllowAllFromSettings()
                        else Strings.composerAgyAllowAllSummary(),
                    selected = on,
                    enabled = !locked,
                    onClick = { latestOnAllowAll(!on) },
                )
            (choiceEntries(
                    latest = modes.ifEmpty { permissionModesOf(harness) },
                    selected = mode,
                    onPick = { latestOnChange(it) },
                ) +
                    listOfNotNull(
                        if (permissionItems.isNotEmpty()) MenuEntry(items = permissionItems)
                        else null,
                        if (hasAllowAll) MenuEntry(items = listOf(allowAllItem)) else null,
                    ))
                .toStableList()
        }
    BarMenuButton(
        description =
            if (label.isNotEmpty()) Strings.composerPermissionMode(label)
            else permissionModeTitle(harness),
        entries = entries,
    ) {
        Icon(imageVector = icon, contentDescription = null)
    }
}

fun permissionModeTitle(harness: String): String =
    if (Harnesses.desc(harness).caps.allowAll) Strings.settingsFollowAgyMode()
    else Strings.settingsFollowMode()
