package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.ChatPanelContentPadding
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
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
import com.dzshzx.zeta.ui.components.miuix.clearGlassCapsule
import com.dzshzx.zeta.ui.components.miuix.glassClickable
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.settings.choiceEntries
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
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
 * 输入卡片：圆角面板里是输入框，下面是底栏：左边附件键和 [tools]，右边仅放圆形发送/停止/语音键，空出来的地方在中间。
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
    onPickFolder: (() -> Unit)?,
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
    voice: HoldToTalk? = null,
    focus: FocusRequester = remember { FocusRequester() },
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
) {
    val colors = MiuixTheme.colorScheme
    val canSend = hasSomethingToSend(enabled, state.text, attachments, files)
    val talk by (voice?.input?.state ?: IdleTalk).collectAsState()
    val talking = talk.active
    val cancelling = talking && voice?.cancelling == true
    val talkBorder by
        animateColorAsState(
            targetValue = talkBorderTarget(talking, cancelling),
            animationSpec = tween(160),
            label = "talk-border",
        )
    val textStyle =
        MiuixTheme.textStyles.body1.copy(
            color = colors.onBackground,
            lineHeight = 22.sp,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    Box(modifier = modifier.fillMaxWidth()) {
        Box(modifier = Modifier.matchParentSize().chatPanelSurface())
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .then(
                        if (talkBorder.alpha > 0f) Modifier.border(1.dp, talkBorder, ChatPanelShape)
                        else Modifier,
                    )
                    .padding(ChatPanelContentPadding),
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
                ComposerField(state, talk, busy, enabled, textStyle, focus, harness)
                val lang = com.dzshzx.zeta.i18n.UiLanguage.current
                val attachEntries =
                    remember(
                        onTakePhoto,
                        onPickImages,
                        onPickFiles,
                        onPickFolder,
                        onEnterPath,
                        onOpenPrompts,
                        lang,
                    ) {
                        attachmentMenuEntries(
                            onTakePhoto = onTakePhoto,
                            onPickImages = onPickImages,
                            onPickFiles = onPickFiles,
                            onPickFolder = onPickFolder,
                            onEnterPath = onEnterPath,
                            onOpenPrompts = onOpenPrompts,
                        )
                    }
                ComposerActionRow(
                    state = state,
                    talk = talk,
                    cancelling = cancelling,
                    busy = busy,
                    canSend = canSend,
                    enabled = enabled,
                    attachEntries = attachEntries,
                    tools = tools,
                    voice = voice,
                    onSend = onSend,
                    onStop = onStop,
                )
            }
        }
    }
}

@Composable
private fun ComposerActionRow(
    state: TextFieldState,
    talk: SpeechState,
    cancelling: Boolean,
    busy: Boolean,
    canSend: Boolean,
    enabled: Boolean,
    attachEntries: List<MenuEntry>,
    tools: @Composable () -> Unit,
    voice: HoldToTalk?,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        CompositionLocalProvider(LocalComposerNarrow provides (maxWidth < ComposerFullRowWidth)) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                horizontalArrangement = Arrangement.spacedBy(ComposerToolGap),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (talk.active) {
                    TalkHint(talk, cancelling, Modifier.weight(1f).padding(start = 6.dp))
                } else {
                    BarMenuButton(
                        description = Strings.composerAttach(),
                        entries = attachEntries,
                        enabled = enabled,
                    ) {
                        Icon(imageVector = ZetaIcons.Plus, contentDescription = null)
                    }
                    tools()
                    Spacer(Modifier.weight(1f))
                }
                SendButton(
                    state = state,
                    talk = talk,
                    busy = busy,
                    canSend = canSend,
                    enabled = enabled,
                    voice = voice,
                    onSend = onSend,
                    onStop = onStop,
                )
            }
        }
    }
}

private val ComposerToolGap = 6.dp

private val ComposerFullRowWidth = 36.dp * 7 + ComposerToolGap * 6

internal val LocalComposerNarrow = compositionLocalOf { false }

@Composable
private fun talkBorderTarget(talking: Boolean, cancelling: Boolean): Color {
    val colors = MiuixTheme.colorScheme
    return when {
        cancelling -> colors.error.copy(alpha = 0.6f)
        talking -> colors.primary.copy(alpha = 0.5f)
        else -> Color.Transparent
    }
}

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
    talk: SpeechState,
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
        when {
            talk.active ->
                Text(
                    text = talk.text.ifEmpty { listeningText(talk.phase) },
                    style = textStyle,
                    color = if (talk.text.isEmpty()) colors.primary else colors.onBackground,
                    maxLines = 6,
                    overflow = TextOverflow.Ellipsis,
                )
            state.text.isEmpty() ->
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

private fun listeningText(phase: SpeechPhase): String =
    if (phase == SpeechPhase.Finishing) Strings.composerRecognizing()
    else Strings.composerListening()

private fun attachmentMenuEntries(
    onTakePhoto: () -> Unit,
    onPickImages: () -> Unit,
    onPickFiles: () -> Unit,
    onPickFolder: (() -> Unit)?,
    onEnterPath: () -> Unit,
    onOpenPrompts: () -> Unit,
): List<MenuEntry> =
    listOf(
        MenuEntry(
            listOfNotNull(
                MenuItem(Strings.composerMenuCamera(), ZetaIcons.Camera, onClick = onTakePhoto),
                MenuItem(
                    Strings.composerMenuImages(),
                    MiuixSymbolIcons.Image,
                    onClick = onPickImages,
                ),
                MenuItem(Strings.composerMenuFiles(), ZetaIcons.Paperclip, onClick = onPickFiles),
                onPickFolder?.let {
                    MenuItem(Strings.composerMenuFolder(), MiuixSymbolIcons.Folder, onClick = it)
                },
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
private fun TalkHint(talk: SpeechState, cancelling: Boolean, modifier: Modifier) {
    val colors = MiuixTheme.colorScheme
    Text(
        text =
            when {
                talk.phase == SpeechPhase.Finishing -> Strings.composerTalkReleased()
                cancelling -> Strings.composerTalkReleaseCancel()
                else -> Strings.composerTalkReleaseSend()
            },
        style = MiuixTheme.textStyles.footnote1,
        color = if (cancelling) colors.error else colors.onSurfaceVariantSummary,
        modifier = modifier,
        maxLines = 1,
    )
}

@Composable
private fun SendButton(
    state: TextFieldState,
    talk: SpeechState,
    busy: Boolean,
    canSend: Boolean,
    enabled: Boolean,
    voice: HoldToTalk?,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    val talking = talk.active
    val showStop = busy && !canSend
    val mic = voice != null && enabled && (talking || (!showStop && !canSend))
    val grow = animateFloatAsState(if (talking) 1.12f else 1f, tween(160), label = "talk-grow")
    val actionModifier =
        sendButtonActionModifier(
            mic = mic,
            voice = voice,
            actionable = showStop || canSend,
            onVoiceSend = onSend,
            onClick = { sendOrStop(state, showStop, onSend, onStop) },
        )
    Box(
        modifier = Modifier.size(IconButtonSize.Medium.box).then(actionModifier),
        contentAlignment = Alignment.Center,
    ) {
        if (talking) TalkHalo(talk)
        Box(
            modifier =
                Modifier.size(IconButtonSize.Medium.box)
                    .drawWithContent {
                        val s = grow.value
                        if (s == 1f) drawContent()
                        else scale(s, s) { this@drawWithContent.drawContent() }
                    }
                    .clearGlassCapsule(),
            contentAlignment = Alignment.Center,
        ) {
            AnimatedContent(
                targetState = sendFace(mic, showStop),
                transitionSpec = {
                    (fadeIn(tween(130)) + scaleIn(tween(160), initialScale = 0.72f)).togetherWith(
                        fadeOut(tween(90)) + scaleOut(tween(110), targetScale = 0.72f),
                    )
                },
                label = "send-stop",
            ) { shown ->
                SendFaceIcon(shown, canSend)
            }
        }
    }
}

@Composable
private fun sendButtonActionModifier(
    mic: Boolean,
    voice: HoldToTalk?,
    actionable: Boolean,
    onVoiceSend: (String) -> Unit,
    onClick: () -> Unit,
): Modifier {
    val haptics = LocalHapticFeedback.current
    if (mic && voice != null) {
        return Modifier.semantics { contentDescription = Strings.composerHoldToTalk() }
            .holdToTalk(voice, haptics, onVoiceSend)
    }
    return Modifier.glassClickable(enabled = actionable, onClick = onClick)
}

@Composable
private fun TalkHalo(talk: SpeechState) {
    val level by
        animateFloatAsState(
            if (talk.phase == SpeechPhase.Listening) talk.level else 0f,
            tween(90),
            label = "talk-level",
        )
    Box(
        Modifier.size(IconButtonSize.Medium.box)
            .graphicsLayer {
                val scale = 1f + 0.45f * level
                scaleX = scale
                scaleY = scale
            }
            .background(MiuixTheme.colorScheme.onBackground.copy(alpha = 0.12f), CircleShape),
    )
}

private fun sendFace(mic: Boolean, showStop: Boolean): SendFace =
    when {
        mic -> SendFace.Mic
        showStop -> SendFace.Stop
        else -> SendFace.Send
    }

private fun sendOrStop(
    state: TextFieldState,
    showStop: Boolean,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    if (showStop) {
        onStop()
    } else {
        val text = state.text.toString()
        state.clearText()
        onSend(text)
    }
}

@Composable
private fun SendFaceIcon(shown: SendFace, canSend: Boolean) {
    val colors = MiuixTheme.colorScheme
    Icon(
        imageVector =
            when (shown) {
                SendFace.Mic -> MiuixSymbolIcons.Mic
                SendFace.Stop -> ZetaIcons.Stop
                SendFace.Send -> ZetaIcons.ArrowUp
            },
        contentDescription =
            when (shown) {
                SendFace.Mic -> null
                SendFace.Stop -> Strings.composerStop()
                SendFace.Send -> Strings.composerSend()
            },
        modifier = Modifier.size(IconButtonSize.Medium.icon),
        tint =
            when {
                shown == SendFace.Send && !canSend -> colors.disabledOnSurface
                else -> colors.onBackground
            },
    )
}

private enum class SendFace {
    Send,
    Stop,
    Mic,
}

private val IdleTalk: StateFlow<SpeechState> = MutableStateFlow(SpeechState())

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
