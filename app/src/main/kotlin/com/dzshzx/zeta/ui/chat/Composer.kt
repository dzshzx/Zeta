package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.MultiContentMeasurePolicy
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.HarnessOption
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.PickedFile
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ComposerPermission
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ChatPanelContentPadding
import com.dzshzx.zeta.ui.components.miuix.ComposerActionCircle
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.PickerList
import com.dzshzx.zeta.ui.components.miuix.PickerRow
import com.dzshzx.zeta.ui.components.miuix.Thumbnail
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.glassClickable
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.settings.choiceEntries
import com.dzshzx.zeta.ui.voice.MicButton
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.insertSpoken
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 工具 [harness]
 * 能用的权限模式和名字，按工具描述里的先后。聊天页用中枢给的模式清单（[com.dzshzx.zeta.core.Conversation.permissionModes]），
 * 配置页、定时任务、通知触发和中枢还没推来时用它。
 */
fun permissionModesOf(harness: String): List<Pair<String, String>> =
    Harnesses.desc(harness).permissionModeOptions.map { it.value to it.label }

fun toolPermissionsOf(harness: String): List<Pair<String, String>> =
    Harnesses.desc(harness).toolPermissionOptions.map { it.value to it.label }

fun permissionModeLabel(mode: String, harness: String? = null): String =
    Harnesses.permissionModeLabel(mode, harness)

/**
 * 输入卡片：圆角面板里是输入框，下面是底栏：左边附件键和 [tools]，右边是麦克风键（有 [talk] 时）和圆形发送/停止键，空出来的地方在中间。
 * 底栏只放定宽的图标按钮（[BarButton]、[BarMenuButton]），间距在这里统一给，窄屏也不会挤。
 */
@Composable
fun Composer(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    attachments: List<Attachment>,
    files: List<FileUpload>,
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
    tools: @Composable () -> Unit = {},
    talk: Talk? = null,
    focus: FocusRequester = remember { FocusRequester() },
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
) {
    val colors = MiuixTheme.colorScheme
    val canSend = hasSomethingToSend(enabled, state.text, attachments, files)
    val uploading = files.any { it.uploading }
    if (talk != null) {
        SideEffect {
            talk.onText = { text, send ->
                state.insertSpoken(text)
                // 还在上传附件时发不了，留在草稿里
                if (send && enabled && !uploading) onSend(state.takeText())
            }
        }
    }
    val textStyle =
        MiuixTheme.textStyles.body1.copy(
            color = colors.onBackground,
            lineHeight = 22.sp,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    Box(modifier = modifier.fillMaxWidth()) {
        Box(modifier = Modifier.matchParentSize().chatPanelSurface())
        Column(
            modifier = Modifier.fillMaxWidth().padding(ChatPanelContentPadding),
        ) {
            OnGlassPanel {
                if (slash.suggestions.isNotEmpty()) {
                    SlashSuggestions(
                        suggestions = slash.suggestions,
                        trigger = slash.trigger,
                        onPick = onPickSlash,
                    )
                }
                if (attachments.isNotEmpty() || files.isNotEmpty()) {
                    ComposerAttachments(attachments, files, onRemoveAttachment, onRemoveFile)
                }
                ComposerField(state, busy, enabled, textStyle, focus, harness)
                val lang = com.dzshzx.zeta.i18n.UiLanguage.current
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
                    }
                ComposerActionRow(
                    state = state,
                    busy = busy,
                    canSend = canSend,
                    enabled = enabled,
                    attachEntries = attachEntries,
                    tools = tools,
                    talk = talk,
                    onSend = onSend,
                    onStop = onStop,
                )
            }
        }
    }
}

internal data class ActionRowFit(
    val narrow: Boolean = false,
    val fullToolCount: Int = 0,
    val narrowToolCount: Int = -1,
)

private class FitHolder(var value: ActionRowFit = ActionRowFit())

internal fun resolveActionRowFit(
    current: ActionRowFit,
    bounded: Boolean,
    maxWidth: Dp,
    fixedCount: Int,
    toolCount: Int,
): Pair<ActionRowFit, Dp> {
    if (!bounded) return ActionRowFit() to ComposerToolGap
    val currentGap = composerToolGap(maxWidth, fixedCount + toolCount)
    val gap = currentGap ?: ComposerToolGapLeast
    if (!current.narrow) {
        val nextFit =
            if (currentGap != null) ActionRowFit()
            else ActionRowFit(narrow = true, fullToolCount = toolCount, narrowToolCount = -1)
        return nextFit to gap
    }
    val settled = current.narrowToolCount >= 0
    val nextFullToolCount =
        if (settled && toolCount > current.narrowToolCount) {
            current.fullToolCount + (toolCount - current.narrowToolCount)
        } else {
            current.fullToolCount
        }
    if (
        composerToolGap(maxWidth, fixedCount + nextFullToolCount) != null ||
            (settled && toolCount < current.narrowToolCount)
    ) {
        return ActionRowFit() to gap
    }
    return ActionRowFit(
        narrow = true,
        fullToolCount = nextFullToolCount,
        narrowToolCount = toolCount,
    ) to gap
}

@Composable
private fun ComposerActionRow(
    state: TextFieldState,
    busy: Boolean,
    canSend: Boolean,
    enabled: Boolean,
    attachEntries: List<MenuEntry>,
    tools: @Composable () -> Unit,
    talk: Talk?,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    val fitHolder = remember { FitHolder() }
    var narrow by remember { mutableStateOf(false) }
    val attachContent: @Composable () -> Unit = {
        BarMenuButton(
            description = Strings.composerAttach(),
            entries = attachEntries,
            enabled = enabled,
        ) {
            Icon(imageVector = ZetaIcons.Plus, contentDescription = null)
        }
    }
    // 固定放在单一槽位内，仅通过 Snapshot 状态切换 LocalComposerNarrow，
    // 避免跨宽度阈值时销毁重建工具按钮、关掉正在打开的菜单或丢失局部 remember 状态。
    val toolsContent: @Composable () -> Unit = {
        CompositionLocalProvider(LocalComposerNarrow provides narrow, content = tools)
    }
    val trailingContent: @Composable () -> Unit = {
        if (talk != null) MicButton(talk, enabled)
        SendButton(
            state = state,
            talk = talk,
            busy = busy,
            canSend = canSend,
            onSend = onSend,
            onStop = onStop,
        )
    }
    val measurePolicy = remember {
        MultiContentMeasurePolicy { measurables, constraints ->
            val attachMeasurables = measurables[0]
            val toolMeasurables = measurables[1]
            val trailingMeasurables = measurables[2]
            val bounded = constraints.hasBoundedWidth
            val maxWidthDp = if (bounded) constraints.maxWidth.toDp() else Dp.Infinity
            val fixedCount = attachMeasurables.size + trailingMeasurables.size
            val (nextFit, gapDp) =
                resolveActionRowFit(
                    current = fitHolder.value,
                    bounded = bounded,
                    maxWidth = maxWidthDp,
                    fixedCount = fixedCount,
                    toolCount = toolMeasurables.size,
                )
            val gapPx = gapDp.roundToPx()
            val loose = constraints.copy(minWidth = 0, minHeight = 0)
            val attachPlaceables = attachMeasurables.map { it.measure(loose) }
            val toolPlaceables = toolMeasurables.map { it.measure(loose) }
            val trailingPlaceables = trailingMeasurables.map { it.measure(loose) }
            val totalCount = attachPlaceables.size + toolPlaceables.size + trailingPlaceables.size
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
                if (bounded) constraints.maxWidth
                else totalWidth.coerceAtLeast(constraints.minWidth)
            val layoutHeight = rowHeight.coerceAtLeast(constraints.minHeight)
            val extra = if (bounded) (layoutWidth - totalWidth).coerceAtLeast(0) else 0
            layout(layoutWidth, layoutHeight) {
                fitHolder.value = nextFit
                if (narrow != nextFit.narrow) narrow = nextFit.narrow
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
    Layout(
        contents = listOf(attachContent, toolsContent, trailingContent),
        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
        measurePolicy = measurePolicy,
    )
}

private val ComposerToolGap = 6.dp

private val ComposerToolGapLeast = 2.dp

/** 一行放 [buttons] 个键时的间距：放不下先收紧，收到头还放不下返回 null，有的键就不显示。 */
internal fun composerToolGap(width: Dp, buttons: Int): Dp? {
    if (buttons <= 1) return ComposerToolGap
    val room = (width - IconButtonSize.Medium.box * buttons) / (buttons - 1)
    return room.coerceAtMost(ComposerToolGap).takeIf { it >= ComposerToolGapLeast }
}

internal val LocalComposerNarrow = compositionLocalOf { false }

private fun hasSomethingToSend(
    enabled: Boolean,
    text: CharSequence,
    attachments: List<Attachment>,
    files: List<FileUpload>,
): Boolean =
    enabled &&
        files.none { it.uploading } &&
        (text.isNotBlank() || attachments.isNotEmpty() || files.any { it.path != null })

private val MinSlashSuggestionsHeight = 32.dp

@Composable
private fun ColumnScope.SlashSuggestions(
    suggestions: List<SlashCommand>,
    trigger: Char,
    onPick: (String) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    BoxWithConstraints(modifier = Modifier.fillMaxWidth().weight(1f, fill = false)) {
        if (maxHeight < MinSlashSuggestionsHeight) return@BoxWithConstraints
        Column(Modifier.fillMaxWidth()) {
            PickerList(
                modifier =
                    Modifier.fillMaxWidth()
                        .weight(1f, fill = false)
                        .heightIn(max = 232.dp)
                        .padding(start = 6.dp, end = 6.dp, bottom = 4.dp),
            ) {
                items(suggestions, key = { it.name }) { command ->
                    SlashSuggestionRow(command, trigger) { onPick(command.name) }
                }
            }
            HorizontalDivider(
                modifier = Modifier.padding(horizontal = 6.dp),
                color = colors.dividerLine,
            )
            Spacer(Modifier.height(4.dp))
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
private fun ComposerAttachments(
    attachments: List<Attachment>,
    files: List<FileUpload>,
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
    focus: FocusRequester,
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
) {
    val colors = MiuixTheme.colorScheme
    val tool = com.dzshzx.zeta.core.Harnesses.shortTitle(harness)
    val hint = if (busy) Strings.composerHintBusy(tool) else Strings.composerHintIdle(tool)
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val markdown = remember(answer) { ComposerMarkdownStyle(answer) }
    // 行内代码的圆角底块：输入框的排版结果里没有注解，照着色的那份画（同回答、用户气泡里的行内代码）；跟着输入框自己的滚动走
    val backdrop = rememberInlineCodeBackdrop(markdown.styled(state.text.toString()))
    val scroll = rememberScrollState()
    val fieldFocused = remember { mutableStateOf(false) }
    ClearFocusOnImeHide(isFieldFocused = { fieldFocused.value })
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .defaultMinSize(minHeight = 36.dp)
                .padding(horizontal = 6.dp, vertical = 5.dp),
        contentAlignment = Alignment.TopStart,
    ) {
        if (state.text.isEmpty()) {
            Text(
                text = hint,
                style = textStyle,
                color = colors.fieldPlaceholder,
            )
        }
        BasicTextField(
            state = state,
            modifier =
                Modifier.fillMaxWidth()
                    .focusRequester(focus)
                    .onFocusChanged { fieldFocused.value = it.isFocused }
                    .inlineCodeBackdrop(backdrop, scroll),
            enabled = enabled,
            textStyle = textStyle,
            outputTransformation = markdown,
            onTextLayout = { result -> result()?.let { backdrop?.onTextLayout(it) } },
            scrollState = scroll,
            cursorBrush = SolidColor(colors.primary),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Default),
            lineLimits = TextFieldLineLimits.MultiLine(minHeightInLines = 1, maxHeightInLines = 6),
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ClearFocusOnImeHide(isFieldFocused: () -> Boolean) {
    val imeVisible = WindowInsets.isImeVisible
    val focusManager = LocalFocusManager.current
    val currentFocused by rememberUpdatedState(isFieldFocused)
    var wasImeVisible by remember { mutableStateOf(imeVisible) }
    LaunchedEffect(imeVisible) {
        if (wasImeVisible && !imeVisible && currentFocused()) {
            focusManager.clearFocus()
        }
        wasImeVisible = imeVisible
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
                MenuItem(Strings.composerMenuCamera(), ZetaIcons.Camera, onClick = onTakePhoto),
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
private fun SendButton(
    state: TextFieldState,
    talk: Talk?,
    busy: Boolean,
    canSend: Boolean,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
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
            tween(160),
            label = "send-fill",
        )
    Box(
        modifier =
            Modifier.size(IconButtonSize.Medium.box)
                .glassClickable(
                    enabled = showStop || sendable,
                    onClick = {
                        when {
                            showStop -> onStop()
                            // 听写没说完就点发送：等最后的字进了草稿再一起发
                            dictating -> talk.finish(send = true)
                            else -> onSend(state.takeText())
                        }
                    },
                )
                .drawBehind { drawCircle(fill.value, ComposerActionCircle.toPx() / 2) },
        contentAlignment = Alignment.Center,
    ) {
        AnimatedContent(
            targetState = showStop,
            transitionSpec = {
                (fadeIn(tween(130)) + scaleIn(tween(160), initialScale = 0.72f)).togetherWith(
                    fadeOut(tween(90)) + scaleOut(tween(110), targetScale = 0.72f),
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
                speech.value.active && speech.value.phase != SpeechPhase.Finishing && !talk.holding
            }
        }
    return dictating
}

private fun TextFieldState.takeText(): String = text.toString().also { clearText() }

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
    val desc = Harnesses.desc(harness)
    val hasAllowAll = desc.caps.allowAll
    val on = hasAllowAll && allowAll?.on == true
    val locked = allowAll?.locked == true
    val risk = if (on) HarnessOption.RISK_DANGER else desc.permissionModeRisk(mode)
    val icon = permissionIcon(risk)
    val label = modeLabel.ifEmpty { mode?.let { permissionModeLabel(it, harness) }.orEmpty() }
    val permissionItems = permissions.map { field ->
        MenuItem(
            text = field.name,
            summary = field.label,
            children =
                choiceEntries(
                    latest = field.choices,
                    selected = field.value,
                    onPick = { onPermission(field.key, it) },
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
            onClick = { onAllowAll(!on) },
        )
    val entries =
        choiceEntries(
            latest = modes.ifEmpty { permissionModesOf(harness) },
            selected = mode,
            onPick = onChange,
        ) +
            listOfNotNull(
                if (permissionItems.isNotEmpty()) MenuEntry(items = permissionItems) else null,
                if (hasAllowAll) MenuEntry(items = listOf(allowAllItem)) else null,
            )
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
