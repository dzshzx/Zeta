package com.dzshzx.zeta.ui.chat

import android.os.SystemClock
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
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
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imeAnimationTarget
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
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
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FileImage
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
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.emptyStableList
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ChatPanelContentPadding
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
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.settings.choiceEntries
import com.dzshzx.zeta.ui.voice.MicButton
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.insertSpoken
import com.dzshzx.zeta.ui.voice.isDictating
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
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
 * 输入卡片：圆角面板里是输入框，下面是底栏：左边固定为附件键 `+` 与 [tools]（权限、模型、思考、用量，共 5 键）， 右边是麦克风键（有 [talk] 时）和圆形发送/停止键（共 2
 * 键），空出来的地方在中间。底栏只放定宽的图标按钮（[BarButton]、[BarMenuButton]，保持 36dp/20dp 紧凑尺寸），间距在这里统一给。
 */
@Composable
fun Composer(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    attachments: StableList<Attachment> = emptyStableList(),
    files: StableList<FileUpload> = emptyStableList(),
    onPickImages: () -> Unit,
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
    talk: Talk? = null,
    focus: FocusRequester = remember { FocusRequester() },
    onInputFocused: (() -> Unit)? = null,
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
    clearOnSend: Boolean = true,
    sendEnabled: Boolean = enabled,
    offlineHint: String? = null,
) {
    val colors = MiuixTheme.colorScheme
    var localFullScreen by remember { mutableStateOf(false) }
    val isFullScreen = fullScreenOpen ?: localFullScreen
    val setFullScreen: (Boolean) -> Unit = { open ->
        if (onFullScreenOpenChange != null) onFullScreenOpenChange(open) else localFullScreen = open
    }
    val latestEnabled by rememberUpdatedState(enabled)
    val latestSendEnabled by rememberUpdatedState(sendEnabled)
    val latestFiles by rememberUpdatedState(files)
    val latestOnSend by rememberUpdatedState(onSend)
    val latestClearOnSend by rememberUpdatedState(clearOnSend)
    val latestIsFullScreen by rememberUpdatedState(isFullScreen)
    val latestSetFullScreen by rememberUpdatedState(setFullScreen)
    if (talk != null) {
        SideEffect {
            talk.onText = { text, send ->
                state.insertSpoken(text)
                // 还在上传附件时发不了，留在草稿里
                if (
                    send && latestEnabled && latestSendEnabled && latestFiles.none { it.uploading }
                ) {
                    latestOnSend(if (latestClearOnSend) state.takeText() else state.text.toString())
                    if (latestIsFullScreen) latestSetFullScreen(false)
                }
            }
        }
    }
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val markdown = remember(answer) { ComposerMarkdownStyle(answer) }
    val textStyle =
        MiuixTheme.textStyles.body1.copy(
            color = colors.onBackground,
            lineHeight = 22.sp,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    Box(modifier = modifier.fillMaxWidth()) {
        Box(modifier = Modifier.matchParentSize().chatPanelSurface())
        Column(modifier = Modifier.fillMaxWidth().padding(ChatPanelContentPadding)) {
            InPanelSurface {
                if (!isFullScreen) {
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
                    if (attachments.isNotEmpty() || files.isNotEmpty()) {
                        ComposerAttachments(
                            attachments,
                            files,
                            onRemoveAttachment,
                            onRemoveFile,
                        )
                    }
                }
                ComposerField(
                    state = state,
                    busy = busy,
                    enabled = enabled,
                    textStyle = textStyle,
                    markdown = markdown,
                    focus = focus,
                    onInputFocused = onInputFocused,
                    harness = harness,
                    offlineHint = offlineHint,
                    onExpandFullScreen =
                        if (enableFullScreenEditor) {
                            { setFullScreen(true) }
                        } else {
                            null
                        },
                )
                val lang = UiLanguage.current
                val attachEntries =
                    remember(
                        onTakePhoto,
                        onPickImages,
                        onPickFiles,
                        onEnterPath,
                        onOpenPrompts,
                        lang,
                    ) {
                        attachmentMenuEntries(
                                onTakePhoto = onTakePhoto,
                                onPickImages = onPickImages,
                                onPickFiles = onPickFiles,
                                onEnterPath = onEnterPath,
                                onOpenPrompts = onOpenPrompts,
                            )
                            .toStableList()
                    }
                ComposerActionRow(
                    state = state,
                    busy = busy,
                    enabled = enabled,
                    sendEnabled = sendEnabled,
                    attachments = attachments,
                    files = files,
                    attachEntries = attachEntries,
                    tools = tools,
                    talk = talk,
                    clearOnSend = clearOnSend,
                    onSend = onSend,
                    onStop = onStop,
                )
            }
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
            talk = talk,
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
    attachEntries: StableList<MenuEntry>,
    tools: @Composable () -> Unit,
    talk: Talk?,
    clearOnSend: Boolean,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    Layout(
        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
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

private val ComposerToolGapLeast = 2.dp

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

private val MinSuggestionsHeight = 32.dp

@Composable
internal fun ColumnScope.ComposerSuggestionsShell(
    modifier: Modifier = Modifier,
    content: LazyListScope.() -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    BoxWithConstraints(modifier = modifier.fillMaxWidth().weight(1f, fill = false)) {
        if (maxHeight < MinSuggestionsHeight) return@BoxWithConstraints
        Column(Modifier.fillMaxWidth()) {
            PickerList(
                modifier =
                    Modifier.fillMaxWidth()
                        .weight(1f, fill = false)
                        .heightIn(max = 232.dp)
                        .padding(start = 6.dp, end = 6.dp, bottom = 4.dp),
                content = content,
            )
            HorizontalDivider(
                modifier = Modifier.padding(horizontal = 6.dp),
                color = colors.dividerLine,
            )
            Spacer(Modifier.height(4.dp))
        }
    }
}

@Composable
internal fun ColumnScope.SlashSuggestions(
    suggestions: StableList<SlashCommand>,
    trigger: Char,
    onPick: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    ComposerSuggestionsShell(modifier = modifier) {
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

@Composable
internal fun ComposerAttachments(
    attachments: StableList<Attachment>,
    files: StableList<FileUpload>,
    onRemoveAttachment: (Attachment) -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
) {
    val scroll = rememberScrollState()
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .horizontalScrollOnOverflow(scroll)
                .padding(start = 4.dp, end = 4.dp, top = 2.dp, bottom = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        files.forEach { file ->
            if (
                !file.failed &&
                    (file.inline != null || file.path?.let(AttachedPaths::isImage) == true)
            ) {
                UploadThumbnail(file) { onRemoveFile(file) }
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
                attachment,
                Strings.composerImageAttachment(),
                onRemove = { onRemoveAttachment(attachment) },
            )
        }
    }
}

private fun uploadLabel(file: FileUpload): String =
    when {
        file.failed -> Strings.composerUploadFailed(file.name)
        file.uploading -> Strings.composerUploading(file.name)
        else -> file.name
    }

@Composable
private fun UploadThumbnail(file: FileUpload, onRemove: () -> Unit) {
    val inline = file.inline
    val path = file.path
    val modifier = Modifier.alpha(if (file.uploading) 0.5f else 1f)
    when {
        inline != null -> AttachmentThumbnail(inline, file.name, onRemove, modifier, file.local)
        path != null ->
            ChatThumbnail(
                FileImage(AttachedPaths.path(path)),
                size = AttachmentThumbnailSize,
                modifier = modifier,
                onRemove = onRemove,
            )
    }
}

private val AttachmentThumbnailSize = 64.dp

@Composable
private fun AttachmentThumbnail(
    attachment: Attachment,
    description: String,
    onRemove: () -> Unit,
    modifier: Modifier = Modifier,
    local: PickedFile? = null,
) {
    var viewing by remember { mutableStateOf<ImageRef?>(null) }
    val scope = rememberCoroutineScope()
    Thumbnail(
        image = attachment.preview,
        contentDescription = description,
        size = AttachmentThumbnailSize,
        modifier = modifier,
        onClick = { scope.launch { viewing = draftImageRef(attachment, local) } },
        onRemove = onRemove,
    )
    viewing?.let { ref -> ImageViewer(listOf(ref), 0) { viewing = null } }
}

private const val MAX_ORIGINAL_VIEW_BYTES = 32L * 1024 * 1024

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

@Composable
private fun ComposerField(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    textStyle: TextStyle,
    markdown: ComposerMarkdownStyle,
    focus: FocusRequester,
    onInputFocused: (() -> Unit)? = null,
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
    offlineHint: String? = null,
    onExpandFullScreen: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val landscapeCompact = rememberWindowLayout().isLandscapeCompact
    val tool = com.dzshzx.zeta.core.Harnesses.shortTitle(harness)
    val hint =
        offlineHint ?: if (busy) Strings.composerHintBusy(tool) else Strings.composerHintIdle(tool)
    // 行内代码的圆角底块与 outputTransformation 共用同一份 styled；草稿超限降级时同步清空样式与底块注解
    val styled = markdown.styled(state.text.toString())
    val backdrop = rememberInlineCodeBackdrop(styled)
    val scroll = rememberScrollState()
    val fieldFocused = remember { mutableStateOf(false) }
    val imeVisibleRef = remember { BooleanArray(1) }
    val latestOnInputFocused by rememberUpdatedState(onInputFocused)
    var lineCount by remember { mutableIntStateOf(1) }
    val showExpand = onExpandFullScreen != null && state.text.isNotEmpty() && lineCount > 3
    ClearFocusOnImeHide(
        isFieldFocused = { fieldFocused.value },
        onImeVisibleChange = { imeVisibleRef[0] = it },
    )
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = if (landscapeCompact) 26.dp else 32.dp),
        contentAlignment = Alignment.TopStart,
    ) {
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(
                        start = 6.dp,
                        end = if (showExpand) 40.dp else 6.dp,
                        top = if (landscapeCompact) 2.dp else 5.dp,
                        bottom = if (landscapeCompact) 0.dp else 5.dp,
                    ),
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
                        .semantics { contentDescription = hint }
                        .inlineCodeBackdrop(backdrop, scroll),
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
                        maxHeightInLines = if (landscapeCompact) 2 else 6,
                    ),
            )
        }
        AnimatedVisibility(
            visible = showExpand,
            enter =
                fadeIn(ZetaMotion.effectsFast()) +
                    scaleIn(ZetaMotion.spatialSnappy(), initialScale = 0.8f),
            exit =
                fadeOut(ZetaMotion.effectsFast()) +
                    scaleOut(ZetaMotion.effectsFast(), targetScale = 0.8f),
            modifier = Modifier.align(Alignment.TopEnd).padding(end = 2.dp),
        ) {
            ExpandEditorButton(onClick = { onExpandFullScreen?.invoke() })
        }
    }
}

internal data class ImeFocusLayoutKey(
    val orientation: Int,
    val screenWidthDp: Int,
    val screenHeightDp: Int,
)

internal const val RotationImeHideGraceMs = 800L

/**
 * 输入法收起自动清焦点守卫： 仅在窗口获焦、生命周期处于 RESUMED、页面未被遮挡且非转屏/分屏瞬时重排期间， 用户主动把可见键盘收起时才清空输入框焦点；转屏、权限弹窗或瞬时浮窗失焦引起的
 * IME 隐藏均保留光标态（P2-05）。
 */
internal class ImeHideFocusGuard(
    initialImeVisible: Boolean,
    initialLayoutKey: ImeFocusLayoutKey,
    private val clockMs: () -> Long = SystemClock::uptimeMillis,
    private val graceMs: Long = RotationImeHideGraceMs,
) {
    var wasImeVisible: Boolean = initialImeVisible
        private set

    private var lastLayoutKey: ImeFocusLayoutKey = initialLayoutKey
    private var suppressHideUntilMs: Long = 0L

    fun onLayoutKeyChanged(layoutKey: ImeFocusLayoutKey) {
        if (layoutKey == lastLayoutKey) return
        lastLayoutKey = layoutKey
        if (wasImeVisible) {
            suppressHideUntilMs = clockMs() + graceMs
        }
    }

    fun onImeVisibilityChanged(
        imeVisible: Boolean,
        fieldFocused: Boolean,
        windowFocused: Boolean,
        lifecycleResumed: Boolean,
        pageOccluded: Boolean,
    ): Boolean {
        val hiding = wasImeVisible && !imeVisible
        wasImeVisible = imeVisible
        if (imeVisible) {
            suppressHideUntilMs = 0L
            return false
        }
        if (!hiding) return false
        val now = clockMs()
        if (suppressHideUntilMs > 0L) {
            val suppressed = now <= suppressHideUntilMs
            suppressHideUntilMs = 0L
            if (suppressed) return false
        }
        return fieldFocused && windowFocused && lifecycleResumed && !pageOccluded
    }
}

private const val ImeHideFocusDebounceMs = 64L

internal fun isImeEffectivelyVisible(
    imeVisible: Boolean,
    imeBottomPx: Int,
    imeTargetBottomPx: Int,
): Boolean = imeVisible || imeBottomPx > 0 || imeTargetBottomPx > 0

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ClearFocusOnImeHide(
    isFieldFocused: () -> Boolean,
    onImeVisibleChange: ((Boolean) -> Unit)? = null,
) {
    val imeVisible = WindowInsets.isImeVisible
    val imeInsets = WindowInsets.ime
    val imeTargetInsets = WindowInsets.imeAnimationTarget
    val density = LocalDensity.current
    val focusManager = LocalFocusManager.current
    val windowInfo = LocalWindowInfo.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val pageOccluded = LocalPageOccluded.current
    val config = LocalConfiguration.current
    val layoutKey =
        ImeFocusLayoutKey(
            orientation = config.orientation,
            screenWidthDp = config.screenWidthDp,
            screenHeightDp = config.screenHeightDp,
        )
    val currentImeVisible = rememberUpdatedState(imeVisible)
    val currentFocused by rememberUpdatedState(isFieldFocused)
    val currentWindowFocused by rememberUpdatedState(windowInfo.isWindowFocused)
    val currentPageOccluded by rememberUpdatedState(pageOccluded)
    val currentFocusManager by rememberUpdatedState(focusManager)
    val currentLifecycleOwner by rememberUpdatedState(lifecycleOwner)
    val currentOnImeVisibleChange by rememberUpdatedState(onImeVisibleChange)
    val guard = remember { ImeHideFocusGuard(imeVisible, layoutKey) }
    SideEffect { guard.onLayoutKeyChanged(layoutKey) }
    LaunchedEffect(guard, imeInsets, imeTargetInsets, density) {
        snapshotFlow {
            isImeEffectivelyVisible(
                imeVisible = currentImeVisible.value,
                imeBottomPx = imeInsets.getBottom(density),
                imeTargetBottomPx = imeTargetInsets.getBottom(density),
            )
        }
            .distinctUntilChanged()
            .collectLatest { effectivelyVisible ->
                currentOnImeVisibleChange?.invoke(effectivelyVisible)
                if (!effectivelyVisible) {
                    // 吸收交互控盘 onEnd 偶发的 1~2 帧 isImeVisible=false 瞬态脉冲，防止推回展开后误清焦点反手 hide(ime())。
                    delay(ImeHideFocusDebounceMs)
                }
                val shouldClear =
                    guard.onImeVisibilityChanged(
                        imeVisible = effectivelyVisible,
                        fieldFocused = currentFocused(),
                        windowFocused = currentWindowFocused,
                        lifecycleResumed =
                            currentLifecycleOwner.lifecycle.currentState.isAtLeast(
                                Lifecycle.State.RESUMED,
                            ),
                        pageOccluded = currentPageOccluded,
                    )
                if (shouldClear) {
                    currentFocusManager.clearFocus()
                }
            }
    }
}

private fun attachmentMenuEntries(
    onTakePhoto: () -> Unit,
    onPickImages: () -> Unit,
    onPickFiles: () -> Unit,
    onEnterPath: () -> Unit,
    onOpenPrompts: () -> Unit,
): List<MenuEntry> =
    listOf(
        MenuEntry(
            listOf(
                MenuItem(
                    Strings.composerMenuCamera(),
                    MiuixSymbolIcons.Camera1,
                    onClick = onTakePhoto,
                ),
                MenuItem(
                    Strings.composerMenuImages(),
                    MiuixSymbolIcons.Image,
                    onClick = onPickImages,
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

@Composable
internal fun SendButton(
    state: TextFieldState,
    talk: Talk?,
    busy: Boolean,
    enabled: Boolean,
    sendEnabled: Boolean,
    attachments: StableList<Attachment>,
    files: StableList<FileUpload>,
    clearOnSend: Boolean,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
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
    val dictating = talk != null && rememberDictating(talk)
    val sendable = canSend || dictating
    val showStop = busy && !sendable
    val colors = MiuixTheme.colorScheme
    val fill =
        animateColorAsState(
            when {
                showStop -> colors.onBackground
                sendable -> colors.primary
                else -> colors.onBackground.copy(alpha = if (colors.isDark) 0.08f else 0.06f)
            },
            ZetaMotion.effectsFast(),
            label = "send-fill",
        )
    val interaction = remember { MutableInteractionSource() }
    val clickable = showStop || sendable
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
                                when {
                                    showStop -> onStop()
                                    // 听写没说完就点发送：等最后的字进了草稿再一起发
                                    dictating -> talk.finish(send = true)
                                    else ->
                                        onSend(
                                            if (clearOnSend) state.takeText()
                                            else state.text.toString(),
                                        )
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
            targetState = showStop,
            transitionSpec = {
                (fadeIn(ZetaMotion.EffectsFast) +
                        scaleIn(ZetaMotion.SpatialSnappy, initialScale = 0.72f))
                    .togetherWith(
                        fadeOut(ZetaMotion.EffectsFast) +
                            scaleOut(ZetaMotion.SpatialSnappy, targetScale = 0.72f),
                    )
            },
            label = "send-stop",
        ) { stop ->
            Icon(
                imageVector = if (stop) ZetaIcons.Stop else ZetaIcons.ArrowUp,
                contentDescription = if (stop) Strings.composerStop() else Strings.composerSend(),
                modifier = Modifier.size(IconButtonSize.Medium.icon),
                tint =
                    when {
                        stop -> colors.background
                        sendable -> colors.onPrimary
                        else -> colors.disabledOnSurface
                    },
            )
        }
    }
}

/** 正在听写，不含按住说话和等最后的字。音量一直在变，这里只在开始和结束时重组。 */
@Composable
private fun rememberDictating(talk: Talk): Boolean {
    val speech = talk.state.collectAsStateWithLifecycle()
    val dictating by
        remember(talk) {
            derivedStateOf {
                // 读取 speech.value 维持生命周期感知订阅，具体判定复用 Talk.isDictating()
                speech.value.active && talk.isDictating()
            }
        }
    return dictating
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
