package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FastGuiSettingsPatch
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.RUN_GUI_TASK
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolLocation
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.ToolTerminalBlock
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.core.collapsedTextPreview
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.phone.tools.BrowserTools
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.FoldResize
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalIndicatorsActive
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.foldEnter
import com.dzshzx.zeta.ui.components.foldExit
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatusTag
import com.dzshzx.zeta.ui.components.miuix.TextOverflowFoldToggle
import com.dzshzx.zeta.ui.components.miuix.TypingIndicator
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import com.dzshzx.zeta.ui.components.miuix.rememberTextOverflowFoldState
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.userBubble
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.FindableText
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownContent
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownPreview
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownState
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.markdown.ThinkingTailWindow
import com.dzshzx.zeta.ui.markdown.markdownToPlainText
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.tasks.TaskLabels
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 聊天条目与子代理页共享的水平缩进契约：[text] 是正文、气泡与普通提示留白，[card] 是卡片外缘留白。 */
@Immutable data class ChatItemInsets(val text: Dp = ZetaSpacing.Lg, val card: Dp = text)

val LocalChatItemInsets = staticCompositionLocalOf { ChatItemInsets() }

internal val UserBubbleShape =
    RoundedCornerShape(
        topStart = ZetaCorner.Surface.dp,
        topEnd = ZetaCorner.Surface.dp,
        bottomEnd = ZetaCorner.Micro.dp,
        bottomStart = ZetaCorner.Surface.dp,
    )

/** 聊天与子代理共用的用户消息气泡容器：统一 `20dp / 4dp` 气泡轮廓、`userBubble` 纯实色底板与内边距。 */
@Composable
internal fun UserBubbleContainer(
    modifier: Modifier = Modifier,
    editing: Boolean = false,
    contentPadding: PaddingValues =
        PaddingValues(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.SmPlus),
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Column(
        modifier =
            modifier
                .widthIn(max = 316.dp)
                .clip(UserBubbleShape)
                .background(colors.userBubble, UserBubbleShape)
                .then(
                    if (editing)
                        Modifier.border(ZetaStroke.Focus.dp, colors.primary, UserBubbleShape)
                    else Modifier,
                )
                .padding(contentPadding),
        content = content,
    )
}

/**
 * 传入 [onExpandText] 时，己方长消息默认按 [collapsedLines] 行折叠，展开前通知列表暂停贴底；长按菜单含复制，能改写时还有编辑和删除。[editing]
 * 时描一圈主题色边，表示正在编辑它。 菜单是 [LongPressMenu]（从气泡边上弹出，带长按震动），要在 Miuix 的 Scaffold
 * 里才显示。另一个会话发来的消息（[UserItem.peer]）画成会话消息卡片（[PeerMessage]，固定按 4 行折叠），编辑、删除、收藏都不挂。
 */
@Composable
fun UserBubble(
    item: UserItem,
    modifier: Modifier = Modifier,
    editing: Boolean = false,
    onEdit: (() -> Unit)? = null,
    onDelete: (() -> Unit)? = null,
    onSave: (() -> Unit)? = null,
    inset: Dp = LocalChatItemInsets.current.text,
    onExpandText: (() -> Unit)? = null,
    collapsedLines: Int = DefaultUserCollapsedLines,
) {
    val peer = item.peer
    if (peer != null) PeerMessage(item, peer, modifier, inset, onExpandText)
    else
        OwnUserBubble(
            item,
            modifier,
            editing,
            onEdit,
            onDelete,
            onSave,
            inset,
            onExpandText,
            collapsedLines,
        )
}

private const val DefaultUserCollapsedLines = 4

private const val PeerCollapsedLines = 4

@Composable
private fun PeerMessage(
    item: UserItem,
    peer: String,
    modifier: Modifier,
    inset: Dp,
    onExpandText: (() -> Unit)?,
) {
    val context = LocalContext.current
    val selectText = LocalSelectText.current
    val text by rememberUpdatedState(item.text)
    val openSelect by rememberUpdatedState(selectText)
    val hasText = item.text.isNotEmpty()
    val (previewRaw, truncated) =
        remember(item.text) { collapsedTextPreview(item.text, PeerCollapsedLines) }
    val query = LocalTextFinder.current?.query.orEmpty()
    val found = remember(item.text, query) { hasUserChunkMatch(item.text, query) }
    val fold =
        rememberTextOverflowFoldState(
            item.id,
            item.text.length,
            item.text.hashCode(),
            truncated = truncated,
            forcedOpen = found,
        )
    val canToggle = fold.overflows && !found
    Column(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(
                    start = inset,
                    end = inset,
                    top = ZetaSpacing.Lg,
                    bottom = ZetaSpacing.XsPlus,
                ),
        horizontalAlignment = Alignment.End,
    ) {
        LongPressMenu(
            entries = {
                userMenuEntries(
                    onCopy = { copyText(context, "text", text) },
                    onCopyPlain = { copyText(context, "text", markdownToPlainText(text)) },
                    onSelectText = openSelect?.let { select -> ({ select(text) }) },
                    onSave = null,
                    onEdit = null,
                    onDelete = null,
                )
            },
            enabled = hasText,
        ) {
            ZetaCard(
                modifier =
                    Modifier.widthIn(max = 316.dp)
                        .width(IntrinsicSize.Max)
                        .then(if (canToggle) Modifier.animateContentSize(FoldResize) else Modifier),
            ) {
                val peerTitle = peerSenderTitle(peer, item.peerHarness)
                val openConversation = LocalOpenConversationLink.current
                val peerSession = item.peerSession
                FoldHeaderRow(
                    icon = MiuixSymbolIcons.Community,
                    title = peerTitle,
                    expanded = fold.open.takeIf { canToggle },
                    onClick =
                        if (canToggle) {
                            { fold.toggle(onExpandText) }
                        } else null,
                )
                PeerBody(
                    item = item,
                    previewRaw = previewRaw,
                    truncated = truncated,
                    open = fold.open,
                    onOverflowChange = fold::updateVisualOverflow,
                )
                if (peerSession != null && openConversation != null) {
                    Box(
                        modifier =
                            Modifier.padding(
                                start = ZetaSpacing.MdPlus,
                                end = ZetaSpacing.MdPlus,
                                bottom = ZetaSpacing.Sm,
                            ),
                    ) {
                        Text(
                            text = Strings.chatOpenPeerConversation(),
                            modifier =
                                Modifier.clickable(role = Role.Button) {
                                    openConversation(peerSession)
                                },
                            style = MiuixTheme.textStyles.body2,
                            color = MiuixTheme.colorScheme.primary,
                        )
                    }
                }
            }
        }
    }
}

internal fun peerSenderTitle(peer: String, harness: String?): String =
    harness
        ?.takeIf { it.isNotBlank() }
        ?.let { Strings.chatFromSessionWithHarness(Harnesses.shortTitle(it), peer) }
        ?: Strings.chatFromSession(peer)

@Composable
private fun PeerBody(
    item: UserItem,
    previewRaw: String,
    truncated: Boolean,
    open: Boolean,
    onOverflowChange: (Boolean) -> Unit,
) {
    val style =
        MiuixTheme.textStyles.body1.copy(
            lineHeight = 23.sp,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    val color = MiuixTheme.colorScheme.onBackground
    val modifier =
        Modifier.padding(
            start = ZetaSpacing.MdPlus,
            end = ZetaSpacing.MdPlus,
            bottom = ZetaSpacing.SmPlus,
        )
    if (open) {
        val chunks = remember(item.text) { splitUserTextChunks(item.text) }
        Column(modifier = modifier) {
            for (chunk in chunks) {
                key(chunk.start) {
                    FindableText(
                        text = chunk.text,
                        block = chunk.start,
                        itemId = item.id,
                        style = style,
                        color = color,
                    )
                }
            }
        }
    } else {
        Text(
            text = previewRaw,
            style = style,
            color = color,
            maxLines = PeerCollapsedLines,
            overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!truncated) onOverflowChange(it.hasVisualOverflow) },
            modifier = modifier,
        )
    }
}

@Composable
private fun OwnUserBubble(
    item: UserItem,
    modifier: Modifier,
    editing: Boolean,
    onEdit: (() -> Unit)?,
    onDelete: (() -> Unit)?,
    onSave: (() -> Unit)?,
    inset: Dp,
    onExpandText: (() -> Unit)?,
    collapsedLines: Int,
) {
    val context = LocalContext.current
    val selectText = LocalSelectText.current
    val text by rememberUpdatedState(item.text)
    val edit by rememberUpdatedState(onEdit)
    val delete by rememberUpdatedState(onDelete)
    val save by rememberUpdatedState(onSave)
    val openSelect by rememberUpdatedState(selectText)
    val hasText = item.text.isNotEmpty()
    val canSave = onSave != null && item.text.isNotBlank()
    val hasMenu = hasText || canSave || onEdit != null || onDelete != null
    Column(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(
                    start = inset,
                    end = inset,
                    top = ZetaSpacing.Lg,
                    bottom = ZetaSpacing.XsPlus,
                ),
        horizontalAlignment = Alignment.End,
    ) {
        val files =
            remember(item.files, item.images) {
                item.files.withoutImageFiles(item.images.map { it.original })
            }
        LongPressMenu(
            entries = {
                userMenuEntries(
                    onCopy = if (hasText) ({ copyText(context, "text", text) }) else null,
                    onCopyPlain =
                        if (hasText) ({ copyText(context, "text", markdownToPlainText(text)) })
                        else null,
                    onSelectText =
                        if (hasText && openSelect != null) ({ openSelect?.invoke(text) }) else null,
                    onSave = if (canSave) ({ save?.invoke() }) else null,
                    onEdit = if (edit != null) ({ edit?.invoke() }) else null,
                    onDelete = if (delete != null) ({ delete?.invoke() }) else null,
                )
            },
            enabled = hasMenu,
        ) {
            OwnUserContent(item, files, editing, onExpandText, collapsedLines)
        }
    }
}

@Composable
private fun OwnUserContent(
    item: UserItem,
    files: List<String>,
    editing: Boolean,
    onExpandText: (() -> Unit)?,
    collapsedLines: Int,
) {
    val filePreview = LocalFilePreviewHost.current
    val hasText = item.text.isNotEmpty()
    var viewingIndex by remember { mutableStateOf<Int?>(null) }
    Column(horizontalAlignment = Alignment.End) {
        if (item.images.isNotEmpty()) {
            UserImages(
                item = item,
                last = !hasText && files.isEmpty(),
                onOpenImage = { viewingIndex = it },
            )
        }
        files.forEachIndexed { index, path ->
            val bottom = if (!hasText && index == files.lastIndex) 0.dp else 6.dp
            val isFolder = AttachedPaths.isFolder(path)
            val imageIndex = item.images.indexOfFirst { it.original == path }
            val canPreviewVideo = !isFolder && AttachedPaths.isVideo(path)
            val onClick: (() -> Unit)? =
                when {
                    imageIndex >= 0 -> ({ viewingIndex = imageIndex })
                    !isFolder && filePreview != null -> ({
                            filePreview.openFileLink(FileLinkTarget(AttachedPaths.path(path)))
                        })
                    else -> null
                }
            FileChip(
                name = AttachedPaths.label(path),
                folder = isFolder,
                onClick = onClick,
                onClickLabel =
                    when {
                        imageIndex >= 0 -> Strings.chatImage()
                        canPreviewVideo -> Strings.filePreviewPlay()
                        else -> null
                    },
                modifier = Modifier.padding(bottom = bottom),
            )
        }
        if (hasText) {
            UserTextBubble(item, editing, onExpandText, collapsedLines)
        }
    }
    viewingIndex?.let { start ->
        ImageViewer(item.images, start.coerceIn(0, (item.images.size - 1).coerceAtLeast(0))) {
            viewingIndex = null
        }
    }
}

private const val UserThumbnailMax = 4

fun List<String>.withoutImageFiles(originals: List<String?>): List<String> = filterNot {
    it in originals
}

@Composable
private fun UserImages(
    item: UserItem,
    last: Boolean,
    onOpenImage: (Int) -> Unit,
) {
    Row(
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus),
        modifier =
            Modifier.padding(
                bottom = if (last) 0.dp else 6.dp,
            ),
    ) {
        item.images.take(UserThumbnailMax).forEachIndexed { index, image ->
            ChatThumbnail(
                ref = image,
                size = if (item.images.size == 1) 148.dp else 76.dp,
                onOpen = { onOpenImage(index) },
            )
        }
    }
}

@Composable
private fun UserTextBubble(
    item: UserItem,
    editing: Boolean,
    onExpandText: (() -> Unit)?,
    collapsedLines: Int,
) {
    val colors = MiuixTheme.colorScheme
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    UserBubbleContainer(editing = editing) {
        val style = ZetaType.Body
        if (onExpandText == null || isGuaranteedShortSingleLine(item.text, collapsedLines)) {
            UserTextChunks(item, answer, style, colors.onBackground)
            return@UserBubbleContainer
        }
        val query = LocalTextFinder.current?.query.orEmpty()
        val found = remember(item.text, query) { hasUserChunkMatch(item.text, query) }
        val (previewRaw, truncated) =
            remember(item.text, collapsedLines) { collapsedTextPreview(item.text, collapsedLines) }
        val fold =
            rememberTextOverflowFoldState(
                item.id,
                item.text.length,
                item.text.hashCode(),
                collapsedLines,
                truncated = truncated,
                forcedOpen = found,
            )
        if (fold.open) {
            UserTextChunks(item, answer, style, colors.onBackground)
        } else {
            val previewStyled =
                remember(previewRaw, answer) { cachedMarkdownSourceText(previewRaw, answer) }
            val backdrop = rememberInlineCodeBackdrop(previewStyled)
            Text(
                text = previewStyled,
                modifier = Modifier.inlineCodeBackdrop(backdrop),
                style = style,
                color = colors.onBackground,
                maxLines = collapsedLines,
                overflow = TextOverflow.Ellipsis,
                onTextLayout = {
                    backdrop?.onTextLayout(it)
                    if (!truncated) fold.updateVisualOverflow(it.hasVisualOverflow)
                },
            )
        }
        TextOverflowFoldToggle(
            state = fold,
            contentPadding = PaddingValues(top = ZetaSpacing.Sm, bottom = ZetaSpacing.Xxs),
            onExpand = onExpandText,
        )
    }
}

@Composable
private fun UserTextChunks(
    item: UserItem,
    answer: MarkdownStyle,
    style: TextStyle,
    color: Color,
) {
    val chunks = remember(item.text) { splitUserTextChunks(item.text) }
    for (chunk in chunks) {
        key(chunk.start) {
            val styled =
                remember(chunk, answer) {
                    cachedMarkdownSourceText(chunk.text, answer, chunk.initialFence)
                }
            FindableText(
                text = styled,
                block = chunk.start,
                itemId = item.id,
                style = style,
                color = color,
            )
        }
    }
}

private fun isGuaranteedShortSingleLine(text: String, collapsedLines: Int): Boolean {
    if (collapsedLines < DefaultUserCollapsedLines || text.length >= 80) return false
    var weight = 0
    for (i in 0 until text.length) {
        val ch = text[i]
        if (ch == '\n' || ch == '\r') return false
        weight += if (ch.code > 0x7F) 2 else 1
        if (weight >= 80) return false
    }
    return true
}

private fun userMenuEntries(
    onCopy: (() -> Unit)?,
    onCopyPlain: (() -> Unit)?,
    onSelectText: (() -> Unit)?,
    onSave: (() -> Unit)?,
    onEdit: (() -> Unit)?,
    onDelete: (() -> Unit)?,
): List<MenuEntry> {
    val main = buildList {
        if (onCopy != null) add(MenuItem(Strings.chatCopy(), MiuixSymbolIcons.Copy, onCopy))
        if (onCopyPlain != null) {
            add(MenuItem(Strings.chatCopyPlainText(), MiuixSymbolIcons.Copy, onCopyPlain))
        }
        if (onSelectText != null) {
            add(MenuItem(Strings.chatSelectText(), MiuixSymbolIcons.SelectAll, onSelectText))
        }
        if (onSave != null)
            add(MenuItem(Strings.chatSaveAsPrompt(), MiuixSymbolIcons.Favorites, onSave))
        if (onEdit != null) add(MenuItem(Strings.chatEdit(), MiuixSymbolIcons.Edit, onEdit))
    }
    val danger =
        if (onDelete != null) {
            listOf(MenuItem(Strings.chatDelete(), MiuixSymbolIcons.Delete, onDelete, alert = true))
        } else {
            emptyList()
        }
    return listOf(MenuEntry(items = main), MenuEntry(items = danger))
}

@Composable
fun DiscardFinishedMarkdownStates(
    cache: StreamingMarkdownStateCache,
    items: List<ChatItem>,
) {
    val streamingIds =
        remember(items) {
            items.mapNotNullTo(HashSet()) { item ->
                when (item) {
                    is AnswerItem -> item.id.takeIf { item.streaming }
                    is ThoughtItem -> item.id.takeIf { item.streaming }
                    else -> null
                }
            }
        }
    LaunchedEffect(cache, streamingIds) { cache.discardWhenUnused(streamingIds) }
}

private val AnswerActionsEnter = foldEnter(expandFrom = Alignment.Top)
private val AnswerActionsExit = foldExit(shrinkTowards = Alignment.Top)

@Composable
fun AnswerBlock(
    item: AnswerItem,
    cache: StreamingMarkdownStateCache,
    modifier: Modifier = Modifier,
    actions: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    inset: Dp = LocalChatItemInsets.current.text,
    copyable: Boolean = true,
    liveText: (() -> String)? = null,
    wrapSelection: Boolean = true,
    externalSelectionActive: Boolean = false,
    externallyDriven: Boolean = false,
) {
    val displayText = item.displayText
    val imageGroups = item.answerImages?.groups.orEmpty()
    val streamingState = if (item.streaming) cache.getOrCreate(item.id) else cache.states[item.id]
    var revealComplete by remember(item.id) { mutableStateOf(false) }
    val wasExternallyDriven = remember(item.id) { booleanArrayOf(false) }
    if (externallyDriven) {
        wasExternallyDriven[0] = true
    }
    val effectiveRevealComplete = revealComplete || (wasExternallyDriven[0] && !externallyDriven)
    var hasSelection by remember(item.id) { mutableStateOf(false) }
    val selectionActive = if (wrapSelection) hasSelection else externalSelectionActive
    val useStreaming =
        streamingState != null &&
            (externallyDriven || item.streaming || !effectiveRevealComplete || selectionActive)
    Column(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(
                    start = inset,
                    end = inset,
                    top = ZetaSpacing.Xs,
                    bottom = ZetaSpacing.XsPlus,
                ),
    ) {
        if (item.streaming && item.text.isBlank()) {
            TypingIndicator(Modifier.padding(top = ZetaSpacing.Xs))
        } else {
            val content: @Composable () -> Unit = {
                if (useStreaming && streamingState != null) {
                    StreamingAnswerContent(
                        streamingState = streamingState,
                        displayText = displayText,
                        liveText = liveText,
                        isStreaming = item.streaming,
                        externallyDriven = externallyDriven,
                        onRevealCompleteChange = { revealComplete = it },
                    )
                } else {
                    StaticMarkdown(
                        content = displayText,
                        tone = MarkdownTone.Answer,
                        modifier = Modifier.fillMaxWidth(),
                        findItem = item.id,
                    )
                }
            }
            if (wrapSelection) {
                TextSelectionContainer(
                    modifier = Modifier.fillMaxWidth(),
                    onHasSelectionChange =
                        if (useStreaming) { selected -> hasSelection = selected } else null,
                ) {
                    content()
                }
            } else {
                content()
            }
        }
        DisableTextSelection {
            AnswerImageGroups(imageGroups)
            AnswerActionRow(
                text = item.text,
                visible = copyable && !item.streaming && item.text.isNotBlank(),
                trailing = trailing,
                actions = actions,
            )
        }
    }
}

@Composable
private fun StreamingAnswerContent(
    streamingState: StreamingMarkdownState,
    displayText: String,
    liveText: (() -> String)?,
    isStreaming: Boolean,
    externallyDriven: Boolean,
    onRevealCompleteChange: (Boolean) -> Unit,
) {
    val placeholder: (@Composable () -> Unit)? =
        if (isStreaming) {
            { TypingIndicator(Modifier.padding(top = ZetaSpacing.Xs)) }
        } else {
            null
        }
    if (externallyDriven) {
        StreamingMarkdownContent(
            state = streamingState,
            tone = MarkdownTone.Answer,
            modifier = Modifier.fillMaxWidth(),
            placeholder = placeholder,
            enableReveal = true,
        )
        return
    }
    DisposableEffect(streamingState) {
        streamingState.attachContent()
        onDispose { streamingState.detachContent() }
    }
    StreamingMarkdown(
        state = streamingState,
        contentProvider = liveText ?: { displayText },
        isStreaming = isStreaming,
        tone = MarkdownTone.Answer,
        modifier = Modifier.fillMaxWidth(),
        placeholder = placeholder,
        onRevealCompleteChange = onRevealCompleteChange,
    )
}

@Composable
fun ThoughtBlock(
    item: ThoughtItem,
    cache: StreamingMarkdownStateCache,
    modifier: Modifier = Modifier,
    inset: Dp = LocalChatItemInsets.current.text,
    liveText: (() -> String)? = null,
    wrapSelection: Boolean = true,
    externalSelectionActive: Boolean = false,
    externallyDriven: Boolean = false,
) {
    AnswerBlock(
        AnswerItem(
            id = item.id,
            text = item.text,
            streaming = item.streaming,
            renderedText = item.renderedText,
            conversationLinks = item.conversationLinks,
        ),
        cache,
        modifier,
        inset = inset,
        copyable = false,
        liveText = liveText,
        wrapSelection = wrapSelection,
        externalSelectionActive = externalSelectionActive,
        externallyDriven = externallyDriven,
    )
}

@Composable
internal fun AnswerActionRow(
    text: String,
    visible: Boolean,
    modifier: Modifier = Modifier,
    bottomMarginPx: () -> Int = LocalChatBottomBarHeightPx.current,
    trailing: (@Composable () -> Unit)? = null,
    actions: (@Composable () -> Unit)? = null,
) {
    val animateVisibility = remember { mutableStateOf(!visible) }
    val bar: @Composable (Modifier) -> Unit = { barModifier ->
        val selectText = LocalSelectText.current
        ChatActionBar(
            modifier = barModifier.padding(top = ZetaSpacing.XsPlus),
            trailing = trailing,
        ) {
            CopyIconButton(
                text = text,
                size = IconButtonSize.Small,
                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
            MessageCopyMoreButton(
                text = text,
                onSelectText = selectText?.let { open -> { open(text) } },
                bottomMarginPx = bottomMarginPx,
            )
            actions?.invoke()
        }
    }
    if (!animateVisibility.value) {
        if (visible) bar(modifier)
    } else {
        AnimatedVisibility(
            visible = visible,
            modifier = modifier,
            enter = AnswerActionsEnter,
            exit = AnswerActionsExit,
        ) {
            bar(Modifier)
        }
    }
}

@Composable
internal fun AnswerImageGroups(groups: List<List<ImageRef>>) {
    groups.forEach { group ->
        key(group.first().key) {
            if (group.size == 1)
                ChatImage(group.first(), Modifier.padding(top = ZetaSpacing.SmPlus))
            else ImageGallery(group, Modifier.padding(top = ZetaSpacing.SmPlus))
        }
    }
}

@Composable
fun NoticeRow(
    item: NoticeItem,
    modifier: Modifier = Modifier,
    inset: Dp = LocalChatItemInsets.current.text,
    cardInset: Dp = LocalChatItemInsets.current.card,
    onOpenCompaction: ((NoticeItem) -> Unit)? = null,
    wrapSelection: Boolean = true,
) {
    val colors = MiuixTheme.colorScheme
    if (item.error || item.isHookContext) {
        val horizontal = if (item.error) cardInset else inset
        val rowModifier =
            modifier.fillMaxWidth().padding(horizontal = horizontal, vertical = ZetaSpacing.XsPlus)
        val content: @Composable () -> Unit = {
            if (item.error) NoticeBlock(item.said(), StatusTone.Error)
            else SmallNote(item.said(), modifier = Modifier.fillMaxWidth())
        }
        if (wrapSelection) {
            TextSelectionContainer(modifier = rowModifier) { content() }
        } else {
            Box(modifier = rowModifier) { content() }
        }
    } else if (item.isCompaction) {
        val clickable = onOpenCompaction != null
        val clickLabel = if (clickable) Strings.compactionViewDetails() else null
        DisableTextSelection {
            Box(
                modifier =
                    modifier.fillMaxWidth().padding(horizontal = inset, vertical = ZetaSpacing.Sm),
                contentAlignment = Alignment.Center,
            ) {
                Row(
                    modifier =
                        Modifier.clip(CircleShape)
                            .background(baseSurfaceColor(), CircleShape)
                            .border(
                                ZetaStroke.Hairline.dp,
                                colors.outline.copy(alpha = 0.5f),
                                CircleShape,
                            )
                            .then(
                                if (clickable) {
                                    Modifier.clickable(
                                        role = Role.Button,
                                        onClickLabel = clickLabel,
                                    ) {
                                        onOpenCompaction(item)
                                    }
                                } else {
                                    Modifier
                                },
                            )
                            .padding(
                                start = ZetaSpacing.Md,
                                end = if (clickable) 10.dp else 12.dp,
                                top = 5.dp,
                                bottom = 5.dp,
                            ),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus),
                ) {
                    Icon(
                        imageVector = ZetaIcons.CompactContext,
                        contentDescription = null,
                        modifier = Modifier.size(13.dp),
                        tint = colors.onSurfaceVariantSummary,
                    )
                    Text(
                        text = item.said(),
                        style = ZetaType.Caption,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (clickable) {
                        Icon(
                            imageVector = MiuixSymbolIcons.ChevronForward,
                            contentDescription = null,
                            modifier = Modifier.size(11.dp),
                            tint = colors.onSurfaceVariantSummary,
                        )
                    }
                }
            }
        }
    } else {
        DisableTextSelection {
            Box(
                modifier =
                    modifier.fillMaxWidth().padding(horizontal = inset, vertical = ZetaSpacing.Sm),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = item.said(),
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

/** 聊天里的可折叠卡片（图片组 [ImageGallery]）：分组卡（Miuix [Card]）里一个卡片头一级的可折叠块（[FoldBlock]），点标题行收起或展开，高度变化有动画。 */
@Composable
fun WorkCard(
    icon: ImageVector,
    title: String,
    expanded: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    ZetaCard(modifier = modifier.fillMaxWidth()) {
        FoldBlock(
            open = expanded,
            level = FoldHeaderLevel.Card,
            header = {
                FoldHeaderRow(icon = icon, title = title, expanded = expanded, onClick = onToggle)
            },
            content = content,
        )
    }
}

/**
 * 一组连续的思考与工具调用，不画外框：仅含 1 步时直接渲染该步骤（对齐 Windows 单步直出）；含多步时默认折叠成左对齐的一行摘要，点开是逐步的时间轴（[WorkTimeline]）。 给了
 * [onOpenSubagent] 时，点启动步骤进入子代理页；带图的启动步骤原地展开，进入子代理的链接放在详情里。 [live]
 * 是这一轮还停在这一组（它是对话的最后一项、回合没结束）：运行中思考在收起态会露出最近 3 行活体尾窗，点标题或尾窗展开全文。
 */
private class WorkGroupStats(
    val running: WorkStep?,
    val toolCount: Int,
    val failedCount: Int,
    val expandable: Boolean,
)

private fun computeWorkGroupStats(steps: List<WorkStep>): WorkGroupStats {
    var running: WorkStep? = null
    var toolCount = 0
    var failedCount = 0
    var hasThinkingText = false
    for (step in steps) {
        if (step.running) running = step
        if (step is ToolStep) {
            toolCount++
            if (step.status == ToolStatus.Failed) failedCount++
        } else if (!hasThinkingText && step is ThinkingStep && step.text.isNotBlank()) {
            hasThinkingText = true
        }
    }
    return WorkGroupStats(
        running = running,
        toolCount = toolCount,
        failedCount = failedCount,
        expandable = toolCount > 0 || running != null || hasThinkingText,
    )
}

@Composable
fun WorkGroup(
    item: WorkItem,
    modifier: Modifier = Modifier,
    onOpenSubagent: ((String) -> Unit)? = null,
    inset: Dp = LocalChatItemInsets.current.text,
    liveThinking: ((ThinkingStep) -> ThinkingStep)? = null,
    live: () -> Boolean = { false },
) {
    val folds = rememberWorkFolds(item.id)
    val prevStepCount = remember(item.id) { intArrayOf(item.steps.size) }
    val singleStep = item.steps.singleOrNull()
    if (singleStep != null) {
        SideEffect { prevStepCount[0] = 1 }
        Column(
            modifier =
                modifier.fillMaxWidth().padding(horizontal = inset, vertical = ZetaSpacing.Xxs),
        ) {
            WorkStepRow(
                step = singleStep,
                expanded = folds.isOpen(singleStep.id),
                onExpandedChange = { folds.set(singleStep.id, it) },
                onOpenSubagent = onOpenSubagent,
                place = StepPlace.Timeline,
                liveThinking = liveThinking,
                live = live,
            )
        }
        return
    }
    val migrateOpen = prevStepCount[0] == 1 && folds.isOpen(item.steps.first().id)
    var expanded by rememberSaveable(item.id) { mutableStateOf(migrateOpen) }
    val groupExpanded = expanded || migrateOpen
    SideEffect {
        if (migrateOpen && !expanded) {
            expanded = true
        }
        prevStepCount[0] = item.steps.size
    }
    val stats = remember(item.steps) { computeWorkGroupStats(item.steps) }
    val running = stats.running
    val toolCount = stats.toolCount
    val expandable = stats.expandable
    val open = expandable && groupExpanded
    val lang = UiLanguage.current
    val summary =
        remember(item.steps.size, toolCount, stats.failedCount, lang) {
            workSummarySaid(item.steps.size, toolCount, stats.failedCount)
        }
    val isLive = live()
    val liveThinkingStep = (running as? ThinkingStep)?.takeIf { isLive }
    val hasLiveThinkingText =
        liveThinkingStep != null && rememberHasThinkingText(liveThinkingStep, liveThinking)
    val showLiveThinkingPreview = !open && hasLiveThinkingText
    val summaryRunning = running.takeIf { !open }
    Column(
        modifier = modifier.fillMaxWidth().padding(horizontal = inset, vertical = ZetaSpacing.Xxs),
    ) {
        WorkSummaryRow(
            title =
                if (open) {
                    summary
                } else {
                    rememberWorkGroupTitle(
                        summary = summary,
                        running = running,
                        toolCount = toolCount,
                        showLiveThinkingPreview = showLiveThinkingPreview,
                        liveThinking = liveThinking,
                    )
                },
            icon =
                when {
                    toolCount == 0 -> ZetaIcons.Lightbulb
                    open -> MiuixSymbolIcons.SelectAll
                    else -> workIcon(running)
                },
            running = summaryRunning,
            expanded = open.takeIf { expandable },
            onToggle = { expanded = !groupExpanded },
            liveThinking = liveThinking,
        )
        var everShowedTail by remember { mutableStateOf(showLiveThinkingPreview) }
        if (showLiveThinkingPreview && !everShowedTail) everShowedTail = true
        if (isLive || running != null || everShowedTail) {
            val initialTailShown = remember { showLiveThinkingPreview }
            val tailVisibleState = remember { MutableTransitionState(initialTailShown) }
            tailVisibleState.targetState = showLiveThinkingPreview
            AnimatedVisibility(
                visibleState = tailVisibleState,
                enter = FoldEnter,
                exit = FoldExit,
            ) {
                val shownLiveStep =
                    rememberRetained(liveThinkingStep.takeIf { showLiveThinkingPreview })
                if (shownLiveStep != null) {
                    ThinkingTailPreview(
                        step = shownLiveStep,
                        liveThinking = liveThinking,
                        backdrop = baseSurfaceColor(),
                        bodyStart = TimelineInset,
                        onClick = {
                            folds.set(shownLiveStep.id, true)
                            expanded = true
                        },
                    )
                }
            }
        }
        val initialOpen = remember { open }
        var everOpened by remember { mutableStateOf(open) }
        if (open && !everOpened) everOpened = true
        if (open || everOpened) {
            val timelineVisibleState = remember { MutableTransitionState(initialOpen) }
            timelineVisibleState.targetState = open
            AnimatedVisibility(
                visibleState = timelineVisibleState,
                enter = FoldEnter,
                exit = FoldExit,
            ) {
                val workDiffs = remember(item.steps) { collectWorkItemDiffs(item.steps) }
                val diffStepCount =
                    remember(item.steps) {
                        item.steps.count {
                            val t = it as? ToolStep
                            t != null && (t.diffs.isNotEmpty() || t.diff != null)
                        }
                    }
                Column(Modifier.fillMaxWidth()) {
                    if (workDiffs.size >= 2) {
                        MultiFileDiffSummaryRow(
                            diffs = workDiffs,
                            showCounts = diffStepCount > 1,
                            modifier =
                                Modifier.padding(
                                    start = TimelineInset,
                                    bottom = ZetaSpacing.XsPlus,
                                ),
                        )
                    }
                    WorkTimeline(
                        item.steps,
                        folds,
                        onOpenSubagent,
                        liveThinking,
                        live = live,
                    )
                }
            }
        }
    }
}

/** 工作组的一行摘要：复用 [FoldHeaderRow]（Step 级）保持与时间轴一致的槽宽、首行高度、运行态高亮与扫光。 */
@Composable
private fun WorkSummaryRow(
    title: String,
    icon: ImageVector,
    running: WorkStep?,
    expanded: Boolean?,
    onToggle: () -> Unit,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
) {
    val stall = rememberRunningThinkingStall(running, liveThinking)
    val shownTitle = resolveThinkingStallTitle(stall, title)
    FoldHeaderRow(
        icon = icon,
        title = shownTitle,
        expanded = expanded,
        onClick = if (expanded != null) onToggle else null,
        level = FoldHeaderLevel.Step,
        active = running != null,
        fillTitle = false,
    ) {
        if (stall != null) {
            if (stall.hasText) ElapsedText(thinkingStalledLabel(stall.seconds, hasText = true))
        } else if (running != null) {
            StepElapsedLabel(running)
        }
    }
}

internal const val ThinkingStallMs = 20_000L

internal data class ThinkingStall(val seconds: Int, val hasText: Boolean)

private class ThinkingProgressTracker(var lastLen: Int, var lastAdvanceMs: Long)

private fun trimmedLength(s: String): Int {
    var start = 0
    var end = s.length
    while (start < end && s[start].isWhitespace()) start++
    while (end > start && s[end - 1].isWhitespace()) end--
    return end - start
}

/** 仅在步骤为进行中的思考时读取对话上下文并订阅停顿状态，避免非思考工作组无谓重组。 */
@Composable
private fun rememberRunningThinkingStall(
    step: WorkStep?,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
): ThinkingStall? {
    val thinking = (step as? ThinkingStep)?.takeIf { it.running } ?: return null
    val mainConversation =
        LocalToolDetailContext.current.takeIf { it.subagentId.isEmpty() }?.conversation
    val paused = mainConversation?.let { !it.isProcessAlive || it.pending != null } ?: true
    val latestThinking by rememberUpdatedState(thinking)
    val latestLiveThinking by rememberUpdatedState(liveThinking)
    val liveText = remember {
        { (latestLiveThinking?.invoke(latestThinking) ?: latestThinking).text }
    }
    return rememberThinkingStalled(thinking, liveText, paused)
}

private fun resolveThinkingStallTitle(stall: ThinkingStall?, fallback: String): String =
    if (stall != null && !stall.hasText) {
        thinkingStalledLabel(stall.seconds, hasText = false)
    } else {
        fallback
    }

private fun computeThinkingStall(
    tracker: ThinkingProgressTracker,
    textLen: Int,
    now: Long,
): ThinkingStall? {
    if (now < tracker.lastAdvanceMs) {
        tracker.lastAdvanceMs = now
    }
    if (textLen != tracker.lastLen) {
        tracker.lastLen = textLen
        tracker.lastAdvanceMs = now
    }
    val stalledMs = (now - tracker.lastAdvanceMs).coerceAtLeast(0L)
    return if (stalledMs >= ThinkingStallMs) {
        ThinkingStall(
            seconds = (stalledMs / 1_000L).coerceIn(0L, Int.MAX_VALUE.toLong()).toInt(),
            hasText = textLen > 0,
        )
    } else {
        null
    }
}

/** 追踪进行中思考步骤的正文长度推进；连续静止达到 [ThinkingStallMs] 时返回停顿秒数与是否已有非空白正文，未停顿或暂停时返回 null。 */
@Composable
internal fun rememberThinkingStalled(
    step: ThinkingStep,
    liveText: () -> String,
    paused: Boolean,
): ThinkingStall? {
    if (!step.running || paused || !LocalIndicatorsActive.current) return null
    val currentLiveText by rememberUpdatedState(liveText)
    val now = rememberNow()
    val textLen = trimmedLength(currentLiveText())
    val tracker = remember(step.id) { ThinkingProgressTracker(textLen, now) }
    return computeThinkingStall(tracker, textLen, now)
}

internal fun thinkingStalledLabel(stalledSeconds: Int, hasText: Boolean): String =
    if (hasText) {
        Strings.chatWaitedSeconds(stalledSeconds)
    } else {
        "${Strings.chatWaitingReply()} · ${formatElapsed(stalledSeconds * 1_000L)}"
    }

@Composable
private fun rememberHasThinkingText(
    step: ThinkingStep,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
): Boolean =
    if (step.running && liveThinking != null) {
        key(step.id) {
            val nonBlank =
                remember(step, liveThinking) {
                    derivedStateOf { liveThinking(step).text.isNotBlank() }
                }
            whileStarted { nonBlank.value }
        }
    } else {
        step.text.isNotBlank()
    }

@Composable
private fun rememberLiveThinkingPreview(
    step: ThinkingStep,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
): String =
    if (liveThinking != null) {
        key(step.id) {
            // 流式输出逐段改思考内容，摘要多半没变，没变就不重组标题。
            val live =
                remember(step, liveThinking) { derivedStateOf { liveThinking(step).preview } }
            whileStarted { live.value }
        }
    } else {
        step.preview
    }

@Composable
private fun rememberWorkGroupTitle(
    summary: String,
    running: WorkStep?,
    toolCount: Int,
    showLiveThinkingPreview: Boolean,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
): String =
    when {
        running is ToolStep -> Strings.chatWorkRunningStep(toolCount, running.titleSaid())
        running is ThinkingStep ->
            if (showLiveThinkingPreview) {
                Strings.chatThinking()
            } else {
                rememberLiveThinkingPreview(running, liveThinking).ifEmpty {
                    Strings.chatThinking()
                }
            }
        else -> summary
    }

fun workIcon(running: WorkStep?): ImageVector =
    when (running) {
        is ToolStep -> running.look.iconVector()
        null -> MiuixSymbolIcons.SelectAll
        else -> ZetaIcons.Lightbulb
    }

/** 无时间轴缩进的平铺步骤行，展开状态自己记。 */
@Composable
fun WorkStepRow(step: WorkStep, onOpenSubagent: ((String) -> Unit)?) {
    var expanded by rememberSaveable(step.id) { mutableStateOf(false) }
    WorkStepRow(
        step = step,
        expanded = expanded,
        onExpandedChange = { expanded = it },
        onOpenSubagent = onOpenSubagent,
        place = StepPlace.Flat,
    )
}

@Composable
internal fun WorkStepRow(
    step: WorkStep,
    expanded: Boolean,
    onExpandedChange: (Boolean) -> Unit,
    onOpenSubagent: ((String) -> Unit)?,
    place: StepPlace,
    liveThinking: ((ThinkingStep) -> ThinkingStep)? = null,
    live: () -> Boolean = { false },
) {
    val toolStep = step as? ToolStep
    val thinkingStep = step as? ThinkingStep
    val allDiffs =
        if (toolStep != null) {
            remember(toolStep.diffs, toolStep.diff) { toolStep.allDiffs() }
        } else {
            emptyList()
        }
    val locations = toolStep?.locations.orEmpty()
    val terminals = toolStep?.terminals.orEmpty()
    if (toolStep != null && allDiffs.isNotEmpty() && terminals.isEmpty()) {
        return FileEditStepRow(toolStep, allDiffs, expanded, onExpandedChange, place)
    }
    val hasThinkingText =
        thinkingStep != null && rememberHasThinkingText(thinkingStep, liveThinking)
    val isLiveThinking = thinkingStep != null && thinkingStep.running && live()
    val showThinkingTail = isLiveThinking && !expanded && hasThinkingText
    val subagent = if (toolStep != null && toolStep.subagent) onOpenSubagent else null
    val lang = UiLanguage.current
    val summary =
        remember(step, place, hasThinkingText, lang) {
            stepSummary(step, place, hasThinkingText)
        }
    val headerTitle =
        if (thinkingStep != null && thinkingStep.running && !expanded && !showThinkingTail) {
            rememberLiveThinkingPreview(thinkingStep, liveThinking).ifEmpty { summary.title }
        } else {
            summary.title
        }
    val fileActivity = toolStep?.look?.fileActivity
    val isFailedRunGui =
        toolStep != null &&
            toolStep.look.phoneTool == RUN_GUI_TASK &&
            toolStep.status == ToolStatus.Failed
    val loadToolDetail =
        expanded && (fileActivity == null || (toolStep.look.resultInDetail && !toolStep.running))
    val toolDetailData =
        if (toolStep != null) rememberToolDetailData(toolStep, load = loadToolDetail) else null
    val detail = rememberWorkStepDetail(step, expanded, place, toolDetailData)
    val standbyHint =
        remember(
            isFailedRunGui,
            toolStep?.look?.guiStandbyId,
            toolStep?.look?.guiStandbyName,
            toolStep?.result,
            toolDetailData?.text,
        ) {
            if (!isFailedRunGui) null
            else {
                val lookId = toolStep.look.guiStandbyId.trim()
                if (lookId.isNotEmpty()) {
                    FastGuiStandbyHint(
                        id = lookId,
                        name = toolStep.look.guiStandbyName.trim().ifEmpty { lookId },
                    )
                } else {
                    parseFastGuiStandbyHint(toolStep.result)
                        ?: parseFastGuiStandbyHint(toolDetailData?.text)
                }
            }
        }
    val stepConversation =
        if (standbyHint != null) {
            LocalToolDetailContext.current.takeIf { it.subagentId.isEmpty() }?.conversation
        } else null
    val images = toolStep?.images.orEmpty()
    val filePath = toolStep?.filePath.orEmpty()
    val liveConversation =
        if (expanded && toolStep != null && toolStep.id.isNotEmpty() && toolStep.look.liveOutput) {
            LocalToolDetailContext.current.takeIf { it.subagentId.isEmpty() }?.conversation
        } else null
    if (liveConversation != null) WatchLiveCommandOutput(liveConversation, step.id)
    val showLocations =
        toolStep != null &&
            locations.isNotEmpty() &&
            (locations.size > 1 ||
                locations.any { it.line != null && it.line > 0 } ||
                toolStep.look.act == "run")
    val showFilePathBar =
        toolStep != null &&
            !showLocations &&
            filePath.isNotBlank() &&
            toolStep.look.act != "run" &&
            fileActivity == null
    val hasStaticBody =
        hasThinkingText ||
            detail.isNotBlank() ||
            images.isNotEmpty() ||
            fileActivity != null ||
            showFilePathBar ||
            showLocations ||
            terminals.isNotEmpty() ||
            allDiffs.isNotEmpty()
    val hasLiveOutputBody =
        liveConversation != null &&
            !hasStaticBody &&
            rememberHasLiveCommandOutput(liveConversation, step.id)
    val thinkingTranslation =
        if (thinkingStep != null && hasThinkingText) {
            rememberThinkingTranslationPresentation(
                step = thinkingStep,
                text = thinkingStep.text,
                expanded = expanded,
                liveThinking = liveThinking,
            )
        } else {
            null
        }
    Column(Modifier.fillMaxWidth()) {
        FoldBlock(
            open = expanded && (hasStaticBody || hasLiveOutputBody),
            bodyStart = place.bodyStart,
            header = {
                CopyPathMenu(path = filePath) {
                    WorkStepHeaderRow(
                        step = step,
                        summary = summary,
                        title = headerTitle,
                        expandable =
                            summary.expandable ||
                                images.isNotEmpty() ||
                                showFilePathBar ||
                                showLocations ||
                                terminals.isNotEmpty() ||
                                allDiffs.isNotEmpty(),
                        expanded = expanded,
                        subagent = subagent.takeIf { images.isEmpty() },
                        place = place,
                        liveThinking = liveThinking,
                        thinkingControl = thinkingTranslation?.control,
                        onToggle = { onExpandedChange(!expanded) },
                    )
                }
            },
        ) {
            if (subagent != null && images.isNotEmpty()) {
                Text(
                    text = Strings.chatViewSubagentSteps(),
                    style = MiuixTheme.textStyles.body2,
                    color = MiuixTheme.colorScheme.primary,
                    modifier = Modifier.clickable(role = Role.Button) { subagent(step.id) },
                )
            }
            if (showLocations) {
                ToolLocationsSection(locations, place)
            }
            if (showFilePathBar) {
                FilePathBar(path = filePath, inset = 0.dp)
            }
            if (thinkingStep != null && hasThinkingText) {
                val retainedPresentation =
                    rememberRetained(thinkingTranslation?.takeIf { expanded })
                ThinkingStepDetail(
                    step = thinkingStep,
                    segments = retainedPresentation?.segments.orEmpty(),
                    hasOpenTail = retainedPresentation?.hasOpenTail == true,
                    openTailIndex = retainedPresentation?.openTailIndex ?: 0,
                    openTailTextProvider = retainedPresentation?.openTailTextProvider,
                    fallbackText = thinkingStep.text,
                )
            } else if (toolStep != null && fileActivity != null) {
                FileActivityCard(
                    step = toolStep,
                    activity = fileActivity,
                    detail = toolDetailData,
                    place = place,
                )
            } else if (toolStep != null && toolStep.look.act == "run") {
                CommandDetail(toolStep, detail, toolDetailData, place)
            } else if (detail.isNotBlank()) {
                MonoBlock(
                    detail,
                    containerColor = place.backdrop(),
                    onPage = place != StepPlace.Flat,
                    muted = true,
                )
            }
            if (terminals.isNotEmpty()) {
                ToolTerminalsSection(terminals, place)
            }
            if (allDiffs.isNotEmpty() && toolStep != null) {
                Column(
                    modifier = Modifier.padding(top = ZetaSpacing.XsPlus),
                    verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                ) {
                    allDiffs.forEachIndexed { index, diff ->
                        key(diff.path.ifEmpty { index }) {
                            FileChangeCard(
                                diff = diff,
                                images = emptyList(),
                                stepId = toolStep.id,
                                running = toolStep.running,
                                detailVer = toolStep.look.detailVer,
                            )
                        }
                    }
                }
            }
            if (liveConversation != null) LiveCommandOutputSection(liveConversation, step.id, place)
            images.forEach { image -> ChatImage(image) }
        }
        if (standbyHint != null && stepConversation != null) {
            FastGuiStandbyRetryAction(
                conversation = stepConversation,
                standby = standbyHint,
                bodyStart = place.bodyStart,
            )
        }
        var everShowedTail by remember { mutableStateOf(showThinkingTail) }
        if (showThinkingTail && !everShowedTail) everShowedTail = true
        if (isLiveThinking || everShowedTail) {
            val initialTailShown = remember { showThinkingTail }
            val tailVisibleState = remember { MutableTransitionState(initialTailShown) }
            tailVisibleState.targetState = showThinkingTail
            AnimatedVisibility(
                visibleState = tailVisibleState,
                enter = FoldEnter,
                exit = FoldExit,
            ) {
                val shownLiveStep = rememberRetained(thinkingStep.takeIf { showThinkingTail })
                if (shownLiveStep != null) {
                    ThinkingTailPreview(
                        step = shownLiveStep,
                        liveThinking = liveThinking,
                        backdrop = place.backdrop(),
                        bodyStart = place.bodyStart,
                        onClick = { onExpandedChange(true) },
                    )
                }
            }
        }
    }
}

@Composable
private fun WatchLiveCommandOutput(conversation: Conversation, stepId: String) {
    if (conversation.isProcessAlive) {
        WatchWhileStarted(
            conversation,
            stepId,
            onStart = { conversation.watchTaskOutput(stepId, true) },
            onStop = { conversation.watchTaskOutput(stepId, false) },
        )
    }
}

@Composable
private fun rememberHasLiveCommandOutput(conversation: Conversation, stepId: String): Boolean {
    val hasOutputState =
        remember(conversation, stepId) {
            derivedStateOf {
                conversation.tasks.outputs[stepId]?.let {
                    it.error == null && it.text.trimEnd().isNotEmpty()
                } == true
            }
        }
    return whileStarted { hasOutputState.value }
}

@Composable
private fun LiveCommandOutputSection(
    conversation: Conversation,
    stepId: String,
    place: StepPlace,
) {
    val outputState =
        remember(conversation, stepId) { derivedStateOf { conversation.tasks.outputs[stepId] } }
    val liveOutput = whileStarted { outputState.value } ?: return
    if (liveOutput.error != null) return
    val text = liveOutput.text.trimEnd()
    if (text.isEmpty()) return
    LiveCommandOutputBlock(
        text = text,
        totalBytes = liveOutput.totalBytes,
        truncated = liveOutput.truncated,
        place = place,
    )
}

/** 从 `run_gui_task` 失败结果文本中提取的显式备用端点信息。 */
internal data class FastGuiStandbyHint(val id: String, val name: String)

private val FAST_GUI_BODY_SECTION_PREFIXES =
    arrayOf(
        "reply:",
        "last_observation:",
        "error:",
        "warnings:",
        "steps:",
        "guard_triggers:",
        "usage:",
        "black_frame_turns:",
        "anr_dialog_turns:",
    )

/**
 * 仅从 `run_gui_task` 失败输出的头部字段中解析 `standby_endpoint_id` 与 `standby_endpoint_name`。
 * 遇到正文或尾部节标题时立即停止，防止引用内容误触发备用端点切换。仅在存在非空 `standby_endpoint_id` 时返回；名称缺失时回退为 ID。
 */
internal fun parseFastGuiStandbyHint(result: String?): FastGuiStandbyHint? {
    if (result.isNullOrBlank()) return null
    var id = ""
    var name = ""
    for (rawLine in result.lineSequence()) {
        val line = rawLine.trim()
        if (FAST_GUI_BODY_SECTION_PREFIXES.any { line.startsWith(it) }) break
        when {
            line.startsWith("standby_endpoint_id:") -> {
                id = line.removePrefix("standby_endpoint_id:").trim()
            }
            line.startsWith("standby_endpoint_name:") -> {
                name = line.removePrefix("standby_endpoint_name:").trim()
            }
        }
    }
    if (id.isEmpty()) return null
    return FastGuiStandbyHint(id = id, name = name.ifEmpty { id })
}

@Composable
private fun FastGuiStandbyRetryAction(
    conversation: Conversation,
    standby: FastGuiStandbyHint,
    bodyStart: Dp,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    var switching by remember(standby.id) { mutableStateOf(false) }
    var switchError by remember(standby.id) { mutableStateOf<String?>(null) }
    Column(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = bodyStart, top = ZetaSpacing.Xs, bottom = ZetaSpacing.Sm),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
    ) {
        ActionPill(
            text = Strings.chatFastGuiStandbyRetry(standby.name),
            icon = MiuixSymbolIcons.Refresh,
            enabled = !switching,
            onClick = {
                if (switching) return@ActionPill
                switching = true
                switchError = null
                deviceSettings.saveFastGuiSettings(
                    conversation.backend,
                    FastGuiSettingsPatch(activeId = standby.id),
                    bridge,
                ) { result ->
                    switching = false
                    result
                        .onSuccess {
                            conversation.send(Strings.chatFastGuiStandbyRetryMessage(standby.name))
                        }
                        .onFailure { err ->
                            switchError = err.problem()
                        }
                }
            },
        )
        switchError?.let { msg ->
            Text(
                text = msg,
                style = MiuixTheme.textStyles.footnote1,
                color = statusTextColor(StatusTone.Error),
            )
        }
    }
}

@Composable
private fun LiveCommandOutputBlock(
    text: String,
    totalBytes: Long,
    truncated: Boolean,
    place: StepPlace,
) {
    Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs)) {
        SmallNote(TaskLabels.outputHeader(totalBytes, truncated))
        MonoBlock(
            text,
            containerColor = place.backdrop(),
            tail = true,
            onPage = place != StepPlace.Flat,
            muted = true,
        )
    }
}

@Composable
private fun rememberWorkStepDetail(
    step: WorkStep,
    expanded: Boolean,
    place: StepPlace,
    toolDetailData: ToolDetailData?,
): String =
    when (step) {
        is ThinkingStep -> ""
        is ToolStep -> {
            val presented = toolDetailData?.text
            val result =
                step.resultSaid()?.takeIf {
                    step.hasExtraResult(place) || !presented.isNullOrBlank()
                }
            if (step.look.resultInDetail && !presented.isNullOrEmpty()) presented
            else if (expanded || presented != null) toolDetail(presented.orEmpty(), result) else ""
        }
    }

private fun ToolStep.hasExtraResult(place: StepPlace): Boolean {
    val raw = resultSaid()?.trim().orEmpty()
    if (raw.isEmpty()) return false
    if (place != StepPlace.Flat) {
        val outcome = outcomeSaid()
        if (outcome.isNotEmpty() && raw == outcome) return false
    }
    return true
}

private class StepSummary(
    val icon: ImageVector,
    val title: String,
    val expandable: Boolean,
    val status: ToolStatus?,
)

private fun stepSummary(step: WorkStep, place: StepPlace, hasThinkingText: Boolean): StepSummary =
    when (step) {
        is ThinkingStep ->
            StepSummary(ZetaIcons.Lightbulb, thinkingTitle(step), hasThinkingText, null)
        is ToolStep ->
            StepSummary(
                step.look.iconVector(),
                step.titleSaid(),
                step.look.hasDetail ||
                    !step.input.isNullOrEmpty() ||
                    step.hasExtraResult(place) ||
                    step.look.liveOutput ||
                    step.hasDiff() ||
                    step.locations.isNotEmpty() ||
                    step.terminals.isNotEmpty() ||
                    (step.look.fileActivity != null && step.status == ToolStatus.Success),
                step.status,
            )
    }

private fun thinkingTitle(step: ThinkingStep): String {
    val base =
        when {
            step.running -> Strings.chatThinking()
            step.seconds != null -> Strings.chatThinkingDoneIn(step.seconds)
            else -> Strings.chatThinkingDone()
        }
    return if (step.thoughtTokens > 0L) "$base · ${formatTokens(step.thoughtTokens)} tok" else base
}

private fun clipResult(result: String): String =
    result.trim().let { if (it.length > 3000) it.take(3000) + "\n…" else it }

private fun toolDetail(presented: String, result: String?): String = buildString {
    append(presented.trim())
    result
        ?.takeIf { it.isNotBlank() }
        ?.let {
            if (isNotEmpty()) append("\n\n")
            append(clipResult(it))
        }
}

/** 内嵌块衬着的底色：聊天里直接在页面底色上，浮窗里在卡片上。 */
@Composable
private fun StepPlace.backdrop(): Color =
    if (this == StepPlace.Flat) cardSurfaceColor() else baseSurfaceColor()

/** 时间轴上的标题：合并行里的一项只留文件名，目录写在下面一行。 */
internal fun StepPlace.stepTitle(title: String, filePath: String): String =
    if (this == StepPlace.Nested && filePath.isNotBlank()) pathName(filePath) else title

/** 标题下面的小字：有结果的一句话（或失败的原因）就写它，否则是文件所在的目录、命令本身。 */
internal fun StepPlace.stepHint(step: ToolStep): String =
    when {
        this == StepPlace.Flat -> ""
        step.outcomeSaid().isNotEmpty() -> step.outcomeSaid()
        step.filePath.isNotBlank() -> pathDir(step.filePath)
        else -> step.look.hint
    }

@Composable
internal fun StepPlace.iconTint(step: WorkStep): Color =
    if (this != StepPlace.Flat && step is ToolStep && step.status == ToolStatus.Failed)
        MiuixTheme.colorScheme.error
    else Color.Unspecified

@Composable
private fun WorkStepHeaderRow(
    step: WorkStep,
    summary: StepSummary,
    title: String,
    expandable: Boolean,
    expanded: Boolean,
    subagent: ((String) -> Unit)?,
    place: StepPlace,
    liveThinking: ((ThinkingStep) -> ThinkingStep)? = null,
    thinkingControl: ThinkingControlSpec? = null,
    onToggle: () -> Unit,
) {
    val tool = step as? ToolStep
    val outcome = tool?.outcomeSaid().orEmpty()
    val filePath = tool?.filePath.orEmpty()
    val lang = UiLanguage.current
    val stall = rememberRunningThinkingStall(step, liveThinking)
    val baseTitle = remember(place, title, filePath, lang) { place.stepTitle(title, filePath) }
    val shownTitle = resolveThinkingStallTitle(stall, baseTitle)
    val hint = remember(place, tool, lang) { tool?.let(place::stepHint).orEmpty() }
    val headerRow: @Composable (Modifier, Boolean) -> Unit = { rowModifier, fillWidth ->
        FoldHeaderRow(
            icon = summary.icon.takeIf { place != StepPlace.Nested },
            title = shownTitle,
            hint = hint,
            hintFromEnd = outcome.isEmpty() && filePath.isNotEmpty(),
            hintMono = tool?.look?.act == "run" && tool.resultCode.isEmpty(),
            halo = place == StepPlace.Timeline && step.highlighted(),
            bullet = place == StepPlace.Nested,
            iconTint = place.iconTint(step),
            expanded = expanded.takeIf { subagent == null && expandable },
            onClick =
                when {
                    subagent != null -> ({ subagent(step.id) })
                    expandable -> onToggle
                    else -> null
                },
            modifier = rowModifier,
            level = FoldHeaderLevel.Step,
            active = step.running,
            fillTitle = step !is ThinkingStep,
            fillWidth = fillWidth,
            onClickLabel = if (subagent != null) Strings.chatViewSubagentSteps() else null,
        ) {
            if (step is ToolStep) {
                val diffCounts =
                    remember(step.diffs, step.diff) {
                        val diffs = step.allDiffs()
                        if (diffs.isEmpty()) null
                        else diffs.sumOf { it.added } to diffs.sumOf { it.removed }
                    }
                if (diffCounts != null) {
                    ChangeCounts(
                        added = diffCounts.first,
                        removed = diffCounts.second,
                        modifier = Modifier.padding(start = ZetaSpacing.Sm),
                    )
                }
                FileActivityBadge(step)
            }
            if (stall != null) {
                if (stall.hasText) ElapsedText(thinkingStalledLabel(stall.seconds, hasText = true))
            } else {
                ToolStatusTrail(step, place)
            }
            if (step is ToolStep && step.look.phoneTool == BrowserTools.NAME) BrowserStepButton()
            if (subagent != null) SubagentOpener()
        }
    }
    if (step is ThinkingStep) {
        val hasThinkingControl = thinkingControl != null
        var everHadControl by remember { mutableStateOf(hasThinkingControl) }
        if (hasThinkingControl && !everHadControl) everHadControl = true
        if (!hasThinkingControl && !expanded && !everHadControl) {
            headerRow(Modifier, true)
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                headerRow(
                    Modifier.weight(1f, fill = !hasThinkingControl),
                    !hasThinkingControl,
                )
                AnimatedVisibility(
                    visible = hasThinkingControl,
                    enter = fadeIn(ZetaMotion.EffectsFast),
                    exit = fadeOut(ZetaMotion.EffectsFast),
                ) {
                    val retainedControl = rememberRetained(thinkingControl)
                    if (retainedControl != null) {
                        ThinkingTranslateControl(retainedControl)
                    }
                }
            }
        }
    } else {
        headerRow(Modifier, true)
    }
}

@Composable
private fun rememberStepElapsed(step: WorkStep): String? {
    val now = if (step.running && step.startedAt > 0L) rememberNow() else 0L
    val ms = step.elapsedMs(now) ?: return null
    // 很快做完的不闪一下用时
    if (ms < (if (step.running) 3_000L else 1_000L)) return null
    return formatElapsed(ms)
}

@Composable
internal fun StepElapsedLabel(step: WorkStep) {
    rememberStepElapsed(step)?.let { ElapsedText(it) }
}

@Composable
internal fun ElapsedText(text: String) {
    Text(
        text = text,
        style = ZetaType.Caption,
        color = rememberWorkInk().muted,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.padding(start = ZetaSpacing.Sm),
    )
}

@Composable
internal fun ToolStatusTrail(step: WorkStep, place: StepPlace) {
    val tool = step as? ToolStep
    if (tool?.status != ToolStatus.Failed) return StepElapsedLabel(step)
    val elapsed = rememberStepElapsed(tool)
    val exitCode = tool.look.exitCode
    if (exitCode != null) {
        StatusTag(
            Strings.chatExitCode(exitCode),
            StatusTone.Error,
            Modifier.padding(start = ZetaSpacing.Sm),
        )
        if (elapsed != null) ElapsedText(elapsed)
        return
    }
    if (place == StepPlace.Flat) {
        StatusDotLabel(
            StatusTone.Error,
            if (elapsed != null) "${Strings.chatFailed()} · $elapsed" else Strings.chatFailed(),
            Modifier.padding(start = ZetaSpacing.Sm),
            mutedText = true,
        )
        return
    }
    if (tool.outcomeSaid().isEmpty()) {
        // 没有展开原因时在行尾用简短状态词点出失败；有原因时图标与红晕已标出失败，不重复写
        Text(
            text = Strings.chatFailed(),
            style = ZetaType.Caption,
            color = statusTextColor(StatusTone.Error),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(start = ZetaSpacing.Sm),
        )
    }
    if (elapsed != null) ElapsedText(elapsed)
}

@Composable
private fun SubagentOpener() {
    Icon(
        imageVector = MiuixSymbolIcons.Forward,
        contentDescription = null,
        modifier = Modifier.padding(start = ZetaSpacing.XsPlus).size(IconButtonSize.Small.icon),
        tint = MiuixTheme.colorScheme.primary,
    )
}

/** 命令的详情分两块：命令本身（能一键复制）和它的输出。核心没说哪段是命令时合成一块。 */
@Composable
private fun CommandDetail(step: ToolStep, detail: String, data: ToolDetailData?, place: StepPlace) {
    val bundled = step.look.resultInDetail
    val command = (if (bundled) data?.head else data?.text).orEmpty().trim()
    val output =
        when {
            !bundled -> step.resultSaid()?.let(::clipResult).orEmpty()
            else -> detail.removePrefix(data?.head.orEmpty()).trim()
        }
    if (command.isNotEmpty()) {
        val header =
            step.titleSaid().takeIf { it.isNotBlank() && it != command } ?: Strings.tasksCommand()
        MonoBlock(
            command,
            containerColor = place.backdrop(),
            title = header,
            onPage = place != StepPlace.Flat,
        )
    }
    if (output.isNotEmpty())
        MonoBlock(
            output,
            containerColor = place.backdrop(),
            onPage = place != StepPlace.Flat,
            muted = true,
        )
}

private const val CollapsedLiveThinkingLines = 3

@Composable
private fun ThinkingTailPreview(
    step: ThinkingStep,
    liveThinking: ((ThinkingStep) -> ThinkingStep)?,
    backdrop: Color,
    bodyStart: Dp,
    onClick: () -> Unit,
) {
    Box(
        Modifier.fillMaxWidth()
            .padding(start = bodyStart, top = ZetaSpacing.Xxs, bottom = ZetaSpacing.XsPlus)
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = rememberSquircleIndication(ZetaCorner.Control),
                role = Role.Button,
                onClickLabel = Strings.chatExpand(),
                onClick = onClick,
            ),
    ) {
        ThinkingTail(
            step = step,
            text = { (liveThinking?.invoke(it) ?: it).text },
            backdrop = backdrop,
            maxLines = CollapsedLiveThinkingLines,
        )
    }
}

/** 正在想的内容只露最后几行：底端对齐，超出的从顶上裁掉，裁口用已知实底色 [backdrop] 主画布渐变覆盖渐隐（跳过 `saveLayer`）。高度封顶，想得再多也不推着页面往上跑。 */
@Composable
private fun ThinkingTail(
    step: ThinkingStep,
    text: (ThinkingStep) -> String,
    backdrop: Color,
    maxLines: Int = CollapsedLiveThinkingLines,
) {
    val state = remember(step.id) { StreamingMarkdownState() }
    val window = remember(step.id) { ThinkingTailWindow() }
    val frozenTail = remember(step.id) { arrayOfNulls<String>(1) }
    DisposableEffect(state) {
        state.attachContent()
        onDispose { state.detachContent() }
    }
    val lineHeight = rememberMarkdownStyle(MarkdownTone.Thinking).body.lineHeight
    val maxHeight = with(LocalDensity.current) { lineHeight.toDp() } * maxLines
    Box(
        Modifier.fillMaxWidth().heightIn(max = maxHeight).clipToBounds().drawWithContent {
            drawContent()
            if (size.height >= maxHeight.toPx() - 1f) {
                val fade = size.height * 0.4f
                drawRect(
                    Brush.verticalGradient(
                        0f to backdrop,
                        1f to backdrop.copy(alpha = 0f),
                        endY = fade,
                    ),
                    size = Size(size.width, fade),
                )
            }
        },
    ) {
        Box(Modifier.fillMaxWidth().wrapContentHeight(Alignment.Bottom, unbounded = true)) {
            StreamingMarkdownPreview(
                state = state,
                contentProvider = {
                    if (step.running) {
                        window.slice(text(step)).also { if (it.isNotEmpty()) frozenTail[0] = it }
                    } else {
                        // 退场动画期冻结最后一帧非空尾窗，保持流式模式且不写交接缓存，避免重跑终态解析与污染静态缓存
                        frozenTail[0]
                            ?: window.slice(text(step)).also {
                                if (it.isNotEmpty()) frozenTail[0] = it
                            }
                    }
                },
                tone = MarkdownTone.Thinking,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
internal fun ToolLocationsSection(locations: List<ToolLocation>, place: StepPlace) {
    val colors = MiuixTheme.colorScheme
    val surface = if (place == StepPlace.Flat) Modifier.nestedBlock() else Modifier.pageBlock()
    Column(
        modifier =
            Modifier.fillMaxWidth()
                .padding(bottom = ZetaSpacing.XsPlus)
                .then(surface)
                .padding(horizontal = ZetaSpacing.SmPlus, vertical = ZetaSpacing.XsPlus),
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        locations.forEachIndexed { index, loc ->
            key("${loc.path}:${loc.line}:$index") {
                CopyPathMenu(path = loc.path) {
                    Text(
                        text = formatToolLocation(loc),
                        style = ZetaType.CodeCompact,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.MiddleEllipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun ToolTerminalsSection(terminals: List<ToolTerminalBlock>, place: StepPlace) {
    val filePreview = LocalFilePreviewHost.current
    Column(
        modifier = Modifier.fillMaxWidth().padding(top = ZetaSpacing.XsPlus),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus),
    ) {
        terminals.forEachIndexed { index, term ->
            key(term.terminalId.ifEmpty { index }) {
                val statusPart =
                    when {
                        term.running -> Strings.tasksStateRunning()
                        term.exitCode != null && term.exitCode != 0 ->
                            Strings.chatExitCode(term.exitCode)
                        term.signal.isNotBlank() -> term.signal
                        else -> null
                    }
                val title =
                    listOfNotNull(
                            Strings.tasksCommand(),
                            term.cwd.ifBlank { null },
                            statusPart,
                        )
                        .joinToString(" · ")
                val outputText = term.output.ifEmpty { term.outputDelta }.trimEnd()
                val offerFullScreen =
                    filePreview != null && shouldOfferTerminalFullScreen(term, outputText)
                Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs)) {
                    if (term.command.isNotEmpty()) {
                        MonoBlock(
                            text = term.command,
                            containerColor = place.backdrop(),
                            title = title,
                            onPage = place != StepPlace.Flat,
                        )
                    }
                    if (outputText.isNotEmpty()) {
                        MonoBlock(
                            text = outputText,
                            containerColor = place.backdrop(),
                            title = if (term.command.isEmpty()) title else null,
                            tail = term.running,
                            onPage = place != StepPlace.Flat,
                            muted = true,
                        )
                    }
                    if (offerFullScreen) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.End,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = Strings.chatTerminalFullscreen(),
                                style = MiuixTheme.textStyles.body2,
                                color = MiuixTheme.colorScheme.primary,
                                modifier =
                                    Modifier.clickable(role = Role.Button) {
                                        filePreview.openTerminal = term
                                    },
                            )
                        }
                    }
                }
            }
        }
    }
}
