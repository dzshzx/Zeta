package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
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
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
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
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.PickedFile
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.accentBlue
import com.dzshzx.zeta.ui.components.accentCyan
import com.dzshzx.zeta.ui.components.accentPurple
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PickerList
import com.dzshzx.zeta.ui.components.miuix.PickerRow
import com.dzshzx.zeta.ui.components.miuix.Thumbnail
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.glassFloatSurface
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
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

/** 权限模式的值和按界面语言的名字；每次取时出字，界面语言变了也对。 */
val PermissionModes: List<Pair<String, String>>
    get() =
        listOf(
            "default" to Strings.composerModeDefault(),
            "acceptEdits" to Strings.composerModeAcceptEdits(),
            "plan" to Strings.composerModePlan(),
            "auto" to Strings.composerModeAuto(),
            "bypassPermissions" to Strings.composerModeBypass(),
        )

/**
 * 工具 [harness]
 * 能用的权限模式和名字，按工具描述里的先后。聊天页用中枢给的模式清单（[com.dzshzx.zeta.core.Conversation.permissionModes]），
 * 配置页、定时任务、通知触发和中枢还没推来时用它。
 */
fun permissionModesOf(harness: String): List<Pair<String, String>> =
    Harnesses.desc(harness).permissionModes.map { it to permissionModeLabel(it) }

/** 工具 [harness] 默认工具放行的几档和名字，按工具描述里的先后；认不出的档位显示原值。 */
fun toolPermissionsOf(harness: String): List<Pair<String, String>> =
    Harnesses.desc(harness).toolPermissions.map { it to toolPermissionLabel(it) }

private fun toolPermissionLabel(value: String): String =
    when (value) {
        "request-review" -> Strings.settingsAgyToolPermRequestReview()
        "proceed-in-sandbox" -> Strings.settingsAgyToolPermSandbox()
        "always-proceed" -> Strings.settingsAgyToolPermAlways()
        "strict" -> Strings.settingsAgyToolPermStrict()
        else -> value
    }

fun permissionModeLabel(mode: String): String =
    PermissionModes.firstOrNull { it.first == mode }?.second ?: mode

/**
 * 输入卡片：圆角面板里是输入框，下面是底栏：左边附件键和 [tools]，右边 [status] 和圆形发送键，空出来的地方在中间。
 * 底栏只放定宽的图标按钮（[BarButton]、[BarMenuButton]），间距在这里统一给，窄屏也不会挤。
 */
@Composable
fun Composer(
    state: TextFieldState,
    busy: Boolean,
    enabled: Boolean,
    attachments: List<Attachment>,
    files: List<FileUpload>,
    commands: List<SlashCommand>,
    configCommandsEnabled: Boolean = false,
    onPickImages: () -> Unit,
    onTakePhoto: () -> Unit,
    onPickFiles: () -> Unit,
    /** 引用 Linux 里的文件夹（从手机这边选）；对话在远程主机上时没有这一项（null）。 */
    onPickFolder: (() -> Unit)?,
    /** 直接输入 Linux 里的路径。 */
    onEnterPath: () -> Unit,
    /** 打开常用指令（存下来的提问），点一条填进输入框。 */
    onOpenPrompts: () -> Unit,
    onRemoveAttachment: (Attachment) -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    /** 用户开始输入斜杠命令：趁这时把进程起好，拿到最新的命令清单。 */
    onSlashTyped: () -> Unit,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
    modifier: Modifier = Modifier,
    /** 附件键后面的底栏按钮（权限模式、思考强度、上下文圆环）。 */
    tools: @Composable () -> Unit = {},
    /** 发送键左边的底栏按钮（主机负载）。 */
    status: @Composable () -> Unit = {},
    /** 按住说话（见 HoldToTalk.kt）；手机上没有识别服务时为 null。 */
    voice: HoldToTalk? = null,
    /** 挂在输入框上的焦点，调用方用它把焦点给输入框。 */
    focus: FocusRequester = remember { FocusRequester() },
    /** 当前对话使用的命令行工具，决定空闲占位文案。 */
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
) {
    val colors = MiuixTheme.colorScheme
    val canSend = hasSomethingToSend(enabled, state.text, attachments, files)
    val talk by (voice?.input?.state ?: IdleTalk).collectAsState()
    val talking = talk.active
    val cancelling = talking && voice?.cancelling == true
    // 说话时输入卡片描一圈主题色，滑进取消区换成红色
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
    var trayOpen by remember { mutableStateOf(false) }
    val imeOpen = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(imeOpen, talking, enabled) {
        if (imeOpen || talking || !enabled) trayOpen = false
    }
    Column(modifier = modifier.fillMaxWidth()) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .chatPanelSurface(ChatPanelShape, glass = true)
                    .border(1.dp, talkBorder, ChatPanelShape)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
        ) {
            ComposerSlash(state, commands, configCommandsEnabled, harness, onSlashTyped)
            if (attachments.isNotEmpty() || files.isNotEmpty()) {
                ComposerAttachments(attachments, files, onRemoveAttachment, onRemoveFile)
            }
            ComposerField(state, talk, busy, enabled, textStyle, focus, harness)
            ComposerActionRow(
                state = state,
                talk = talk,
                cancelling = cancelling,
                busy = busy,
                canSend = canSend,
                enabled = enabled,
                trayOpen = trayOpen,
                onToggleTray = {
                    val next = !trayOpen
                    if (next) keyboard?.hide()
                    trayOpen = next
                },
                tools = tools,
                status = status,
                voice = voice,
                onSend = onSend,
                onStop = onStop,
            )
        }
        AttachmentTray(
            visible = trayOpen,
            items =
                attachmentTrayItems(
                    onTakePhoto = onTakePhoto,
                    onPickImages = onPickImages,
                    onPickFiles = onPickFiles,
                    onPickFolder = onPickFolder,
                    onEnterPath = onEnterPath,
                    onOpenPrompts = onOpenPrompts,
                ),
            onPick = { item ->
                trayOpen = false
                item.onClick()
            },
        )
    }
}

/** 输入卡片底栏：说话时只留提示与麦克风，平时放附件切换键、工具、状态与发送键。 */
@Composable
private fun ComposerActionRow(
    state: TextFieldState,
    talk: SpeechState,
    cancelling: Boolean,
    busy: Boolean,
    canSend: Boolean,
    enabled: Boolean,
    trayOpen: Boolean,
    onToggleTray: () -> Unit,
    tools: @Composable () -> Unit,
    status: @Composable () -> Unit,
    voice: HoldToTalk?,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (talk.active) {
            TalkHint(talk, cancelling, Modifier.weight(1f).padding(start = 6.dp))
        } else {
            AttachToggleButton(trayOpen = trayOpen, enabled = enabled, onClick = onToggleTray)
            tools()
            Spacer(Modifier.weight(1f))
            status()
        }
        SendButton(
            state = state,
            talk = talk,
            cancelling = cancelling,
            busy = busy,
            canSend = canSend,
            enabled = enabled,
            voice = voice,
            onSend = onSend,
            onStop = onStop,
        )
    }
}

/** 展开/收起底部附件托盘的 `+` / `×` 切换按钮。 */
@Composable
private fun AttachToggleButton(trayOpen: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    BarButton(
        description = if (trayOpen) Strings.commonClose() else Strings.composerAttach(),
        enabled = enabled,
        colors = barChipColors(if (trayOpen) colors.primary else null),
        onClick = onClick,
    ) {
        Icon(
            imageVector = if (trayOpen) MiuixSymbolIcons.Close1 else ZetaIcons.Plus,
            contentDescription = null,
        )
    }
}

/** 输入卡片描边的目标颜色：说话时是主题色，滑进取消区换成红色，平时透明。 */
@Composable
private fun talkBorderTarget(talking: Boolean, cancelling: Boolean): Color {
    val colors = MiuixTheme.colorScheme
    return when {
        cancelling -> colors.error.copy(alpha = 0.6f)
        talking -> colors.primary.copy(alpha = 0.5f)
        else -> Color.Transparent
    }
}

/** 有没有东西可发：输入栏可用、没有文件在复制，且有字、有图片或有传好的文件。 */
private fun hasSomethingToSend(
    enabled: Boolean,
    text: CharSequence,
    attachments: List<Attachment>,
    files: List<FileUpload>,
): Boolean =
    enabled &&
        files.none { it.uploading } &&
        (text.isNotBlank() || attachments.isNotEmpty() || files.any { it.path != null })

/** 光标前那个词是“/名字”（在开头或空白后面，见 [SlashToken]）时，输入框上方提示可用的斜杠命令；点一条只换掉那个词。 */
@Composable
private fun ComposerSlash(
    state: TextFieldState,
    commands: List<SlashCommand>,
    configCommandsEnabled: Boolean,
    harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT,
    onSlashTyped: () -> Unit,
) {
    val typed = state.text.toString()
    val cursor = state.selection
    val slash = if (cursor.collapsed) SlashToken.at(typed, cursor.start) else null
    LaunchedEffect(slash != null) { if (slash != null) onSlashTyped() }
    if (slash == null) return
    val available =
        remember(commands, configCommandsEnabled, harness, UiLanguage.current) {
            ClaudeConfigCommand.suggestions(commands, configCommandsEnabled, harness)
        }
    val suggestions =
        remember(slash.prefix, available) { slashSuggestions(slash.prefix, available) }
    if (suggestions.isEmpty()) return
    SlashSuggestions(suggestions) { name ->
        val (text, caret) = slash.complete(typed, name)
        state.edit {
            replace(0, length, text)
            selection = TextRange(caret)
        }
    }
}

/** 要提示的斜杠命令：名字以 [slash] 开头的排前面，名字里含有它的跟在后面；内部命令（“__”开头）不列。 */
private fun slashSuggestions(slash: String, commands: List<SlashCommand>): List<SlashCommand> {
    val visible = commands.filter { !it.name.startsWith("__") }
    return visible.filter { it.name.lowercase().startsWith(slash) } +
        visible.filter {
            !it.name.lowercase().startsWith(slash) && it.name.lowercase().contains(slash)
        }
}

/** 输入框上方的斜杠命令提示，点一条把命令填进输入框（[onPick]）。 */
@Composable
private fun SlashSuggestions(suggestions: List<SlashCommand>, onPick: (String) -> Unit) {
    val colors = MiuixTheme.colorScheme
    // 左右和输入框里的文字、下面的分隔线同一条线；按下的高亮由 PickerRow 往两边伸出去
    PickerList(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(max = 232.dp)
                .padding(start = 6.dp, end = 6.dp, bottom = 4.dp),
    ) {
        items(suggestions, key = { it.name }) { command ->
            SlashSuggestionRow(command) { onPick(command.name) }
        }
    }
    HorizontalDivider(
        modifier = Modifier.padding(horizontal = 6.dp),
        color = colors.dividerLine,
    )
    Spacer(Modifier.height(4.dp))
}

/** 一条斜杠命令提示：主题色的命令名，后面跟灰色的参数提示，说明在下一行。 */
@Composable
private fun SlashSuggestionRow(command: SlashCommand, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val hintStyle =
        MiuixTheme.textStyles.body2.toSpanStyle().copy(color = colors.onSurfaceVariantSummary)
    PickerRow(
        title =
            buildAnnotatedString {
                append("/${command.name}")
                if (command.argumentHint.isNotBlank()) {
                    withStyle(hintStyle) { append("  ${command.argumentHint}") }
                }
            },
        onClick = onClick,
        subtitle = command.description.ifBlank { null },
        titleColor = colors.primary,
    )
}

/** 输入框上方一排待发的附件：文件（复制中、复制失败的注明）和图片缩略图（图片文件只画一张缩略图，复制中时淡一些，点一下看大图），各带移除键，横向滚动。 */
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

/** 待发文件的名字，复制中、复制失败时在前面注明。 */
private fun uploadLabel(file: FileUpload): String =
    when {
        file.failed -> Strings.composerUploadFailed(file.name)
        file.uploading -> Strings.composerUploading(file.name)
        else -> file.name
    }

/** 待发的图片文件：画内联那份的小图，没有（放回的、草稿里恢复的）从主机上取；还在复制时淡一些。 */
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

/** 输入栏里待发图片的缩略图边长。 */
private val AttachmentThumbnailSize = 64.dp

/** 一张待发图片的缩略图，右上角是移除键；点一下全屏看：有本机原文件 [local]（这次选的、分享来的）时看原图，直接读本机、不经主机；没有、读不了时看要发给模型的那份缩小图。 */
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

/** 看大图时本机原文件整份读进内存（再经内联图交给看图页），超过这么大的不读，看缩小图。 */
private const val MAX_ORIGINAL_VIEW_BYTES = 32L * 1024 * 1024

/** 输入栏里看大图用的那张：本机原文件读得到、不太大就是它，否则是缩小图。 */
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

/** 输入框；空着时下面垫一行占位提示，说话时垫着识别出的字（输入框这时是空的，松手后整段发出去）。 */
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
    // 配色取回答的 Markdown 样式（它按会变的配色值记忆，切深浅色时跟着换）
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val markdown = remember(answer) { ComposerMarkdownStyle(answer) }
    // 行内代码的圆角底块：输入框的排版结果里没有注解，照着色的那份画（同回答、用户气泡里的行内代码）；跟着输入框自己的滚动走
    val backdrop = rememberInlineCodeBackdrop(markdown.styled(state.text.toString()))
    val scroll = rememberScrollState()
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .defaultMinSize(minHeight = 36.dp)
                .padding(horizontal = 6.dp, vertical = 5.dp),
        contentAlignment = Alignment.TopStart,
    ) {
        when {
            // 说话时输入框是空的：识别出的字实时显示在这里，松手后整段发出去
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
                    color = colors.onSecondaryContainer,
                )
        }
        BasicTextField(
            state = state,
            modifier =
                Modifier.fillMaxWidth().focusRequester(focus).inlineCodeBackdrop(backdrop, scroll),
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

private fun listeningText(phase: SpeechPhase): String =
    if (phase == SpeechPhase.Finishing) Strings.composerRecognizing()
    else Strings.composerListening()

private data class TrayAction(val label: String, val icon: ImageVector, val onClick: () -> Unit)

/** 附件托盘入口：第一行拍照、相册、文件，第二行文件夹（有的话）、输入路径、常用指令。 */
private fun attachmentTrayItems(
    onTakePhoto: () -> Unit,
    onPickImages: () -> Unit,
    onPickFiles: () -> Unit,
    onPickFolder: (() -> Unit)?,
    onEnterPath: () -> Unit,
    onOpenPrompts: () -> Unit,
): List<TrayAction> =
    listOfNotNull(
        TrayAction(Strings.composerMenuCamera(), ZetaIcons.Camera, onTakePhoto),
        TrayAction(Strings.composerMenuImages(), MiuixSymbolIcons.Image, onPickImages),
        TrayAction(Strings.composerMenuFiles(), ZetaIcons.Paperclip, onPickFiles),
        onPickFolder?.let { TrayAction(Strings.composerMenuFolder(), MiuixSymbolIcons.Folder, it) },
        TrayAction(Strings.composerMenuEnterPath(), MiuixSymbolIcons.Edit, onEnterPath),
        TrayAction(Strings.composerMenuPrompts(), MiuixSymbolIcons.Favorites, onOpenPrompts),
    )

/** 输入面板下方悬浮的 3 列圆角玻璃附件托盘。 */
@Composable
private fun AttachmentTray(
    visible: Boolean,
    items: List<TrayAction>,
    onPick: (TrayAction) -> Unit,
) {
    AnimatedVisibility(visible = visible, enter = FoldEnter, exit = FoldExit) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items.chunked(AttachmentTrayColumns).forEach { rowItems ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    rowItems.forEach { item ->
                        AttachmentTrayCard(item, Modifier.weight(1f)) { onPick(item) }
                    }
                    repeat(AttachmentTrayColumns - rowItems.size) { Spacer(Modifier.weight(1f)) }
                }
            }
        }
    }
}

/** 附件托盘里的单张圆角玻璃操作卡。 */
@Composable
private fun AttachmentTrayCard(
    item: TrayAction,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Column(
        modifier =
            modifier
                .height(AttachmentCardHeight)
                .glassFloatSurface(cornerRadius = ZetaCorner.XL)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = 8.dp, vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(
            imageVector = item.icon,
            contentDescription = null,
            modifier = Modifier.size(24.dp),
            tint = colors.onBackground,
        )
        Spacer(Modifier.height(8.dp))
        Text(
            text = item.label,
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

private const val AttachmentTrayColumns = 3

private val AttachmentCardHeight = 82.dp

/** 说话时底栏的提示：松开发送、上滑取消，滑进取消区时标红。 */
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

/** 底栏右端的圆形键：有东西可发时是发送，在跑又没东西可发时是停止；没东西可发、也没在跑时（或正说着话）换成按住说话的麦克风。 说话时随音量放大一圈光晕。 */
@Composable
private fun SendButton(
    state: TextFieldState,
    talk: SpeechState,
    cancelling: Boolean,
    busy: Boolean,
    canSend: Boolean,
    enabled: Boolean,
    voice: HoldToTalk?,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val talking = talk.active
    val showStop = busy && !canSend
    // 没东西可发、也没在跑时（或正说着话），发送键换成按住说话的麦克风
    val mic = voice != null && enabled && (talking || (!showStop && !canSend))
    val buttonColor by
        animateColorAsState(
            targetValue = sendButtonTarget(cancelling, talking, showStop, canSend),
            animationSpec = tween(160),
            label = "send-color",
        )
    val haptics = LocalHapticFeedback.current
    val level by
        animateFloatAsState(
            if (talk.phase == SpeechPhase.Listening) talk.level else 0f,
            tween(90),
            label = "talk-level",
        )
    val grow by animateFloatAsState(if (talking) 1.12f else 1f, tween(160), label = "talk-grow")
    Box(
        modifier =
            Modifier.size(36.dp)
                .then(
                    if (mic && voice != null) {
                        Modifier.semantics { contentDescription = Strings.composerHoldToTalk() }
                            .holdToTalk(voice, haptics) { text -> onSend(text) }
                    } else {
                        Modifier.clip(CircleShape).clickable(enabled = showStop || canSend) {
                            sendOrStop(state, showStop, onSend, onStop)
                        }
                    },
                ),
        contentAlignment = Alignment.Center,
    ) {
        // 说话时按钮后面一圈随音量放大的光晕
        if (talking) {
            Box(
                Modifier.size(36.dp)
                    .graphicsLayer {
                        val scale = 1f + 0.45f * level
                        scaleX = scale
                        scaleY = scale
                    }
                    .background(buttonColor.copy(alpha = 0.22f), CircleShape),
            )
        }
        Box(
            modifier =
                Modifier.size(32.dp)
                    .graphicsLayer {
                        scaleX = grow
                        scaleY = grow
                    }
                    .clip(CircleShape)
                    .background(buttonColor),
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
                SendFaceIcon(shown, talking, canSend)
            }
        }
    }
}

/** 发送键底色的目标颜色：说话时是主题色（滑进取消区是红色），停止键深色，能发时主题色，否则灰色。 */
@Composable
private fun sendButtonTarget(
    cancelling: Boolean,
    talking: Boolean,
    showStop: Boolean,
    canSend: Boolean,
): Color {
    val colors = MiuixTheme.colorScheme
    return when {
        cancelling -> colors.error
        talking -> colors.primary
        showStop -> colors.onBackground
        canSend -> colors.primary
        else -> colors.tonalFill
    }
}

private fun sendFace(mic: Boolean, showStop: Boolean): SendFace =
    when {
        mic -> SendFace.Mic
        showStop -> SendFace.Stop
        else -> SendFace.Send
    }

/** 点发送键：在跑又没东西可发时停下这一轮，否则发出输入框里的字并清空。 */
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

/** 发送键上的图标：麦克风、停止或向上的箭头。 */
@Composable
private fun SendFaceIcon(shown: SendFace, talking: Boolean, canSend: Boolean) {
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
        modifier =
            Modifier.size(
                when (shown) {
                    SendFace.Mic -> 17.dp
                    SendFace.Stop -> 12.dp
                    SendFace.Send -> 17.dp
                },
            ),
        tint =
            when {
                shown == SendFace.Mic && talking -> colors.onPrimary
                shown == SendFace.Mic -> colors.onSurfaceVariantSummary
                shown == SendFace.Stop -> colors.background
                canSend -> colors.onPrimary
                else -> colors.onSurfaceVariantActions
            },
    )
}

/** 发送键上显示什么。 */
private enum class SendFace {
    Send,
    Stop,
    Mic,
}

/** 没有按住说话时的识别状态（一直空闲）。 */
private val IdleTalk: StateFlow<SpeechState> = MutableStateFlow(SpeechState())

/**
 * 权限模式按钮上的盾牌：里面的字母和颜色看模式，颜色固定。 逐项确认和没指定时是灰色的 M，计划模式青色的 P，自动接受编辑紫色的 E，自动判断蓝色的 A，完全放行红色的感叹号。
 * 模式名在读屏说明、长按提示和点开的单选菜单里。
 */
@Composable
private fun permissionIcon(mode: String?): Pair<ImageVector, Color?> {
    val colors = MiuixTheme.colorScheme
    return when (mode) {
        "auto" -> ZetaIcons.ShieldA to colors.accentBlue
        "plan" -> ZetaIcons.ShieldP to colors.accentCyan
        "acceptEdits" -> ZetaIcons.ShieldE to colors.accentPurple
        "bypassPermissions" -> ZetaIcons.ShieldAlert to colors.error
        else -> ZetaIcons.ShieldM to null
    }
}

/**
 * 对话的权限按钮：上面一组是 [modes]（中枢给的模式清单，没推来时按工具描述），工具有「本对话全部放行」时分隔线下多一项（只管这个对话，不改设置）。 全部放行开没开、锁没锁都照核心给的
 * [allowAll]（没推来时当关着）：锁定（设置里的工具放行已是全部放行）时这一项打勾、不能点。开着时按钮用完全放行的红色感叹号，否则按模式。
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
) {
    val hasAllowAll = Harnesses.desc(harness).caps.allowAll
    val on = hasAllowAll && allowAll?.on == true
    val locked = allowAll?.locked == true
    val (icon, tone) = permissionIcon(if (on) "bypassPermissions" else mode)
    val label = modeLabel.ifEmpty { mode?.let(::permissionModeLabel).orEmpty() }
    val modeItems =
        modes
            .ifEmpty { permissionModesOf(harness) }
            .map { (value, label) ->
                MenuItem(text = label, selected = value == mode, onClick = { onChange(value) })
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
        listOfNotNull(
            MenuEntry(items = modeItems),
            if (hasAllowAll) MenuEntry(items = listOf(allowAllItem)) else null,
        )
    BarMenuButton(
        description =
            if (label.isNotEmpty()) Strings.composerPermissionMode(label)
            else permissionModeTitle(harness),
        entries = entries,
        colors = barChipColors(tone),
    ) {
        Icon(imageVector = icon, contentDescription = null)
    }
}

/** 权限模式那一项的叫法：另有「全部放行」的工具，模式只管怎么做（「模式」），否则是「权限模式」。 */
fun permissionModeTitle(harness: String): String =
    if (Harnesses.desc(harness).caps.allowAll) Strings.settingsFollowAgyMode()
    else Strings.settingsFollowMode()
