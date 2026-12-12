package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.tools.BrowserTools
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.FoldResize
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TypingIndicator
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.userBubble
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.markdown.FindableText
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownState
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.markdown.findOccurrences
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 聊天条目与子代理页、数字助理浮窗共享的水平缩进契约：[text] 是正文、气泡与普通提示留白，[card] 是卡片外缘留白。 */
@Immutable data class ChatItemInsets(val text: Dp = 20.dp, val card: Dp = text)

/** 当前列表上下文的聊天条目水平缩进：聊天页默认 `20.dp`，子代理页与浮窗在列表入口提供各自口径。 */
val LocalChatItemInsets = staticCompositionLocalOf { ChatItemInsets() }

private val UserBubbleShape =
    SquircleShape(
        topStart = ZetaCorner.Surface,
        topEnd = ZetaCorner.Surface,
        bottomEnd = ZetaCorner.Micro,
        bottomStart = ZetaCorner.Surface,
    )

/**
 * 长按菜单：复制，能改写时还有编辑和删除（照 Eta）。[editing] 时描一圈主题色边，表示正在编辑它。 菜单是 [LongPressMenu]（从气泡边上弹出，带长按震动），要在
 * Miuix 的 Scaffold 里才显示。另一个会话发来的消息（[UserItem.peer]）画成会话消息卡片（[PeerMessage]），编辑、删除、收藏都不挂。
 */
@Composable
fun UserBubble(
    item: UserItem,
    modifier: Modifier = Modifier,
    editing: Boolean = false,
    onEdit: (() -> Unit)? = null,
    onDelete: (() -> Unit)? = null,
    /** 收藏为常用指令。 */
    onSave: (() -> Unit)? = null,
    inset: Dp = LocalChatItemInsets.current.text,
) {
    val peer = item.peer
    if (peer != null) PeerMessage(item, peer, modifier, inset)
    else OwnUserBubble(item, modifier, editing, onEdit, onDelete, onSave, inset)
}

/** 会话消息收着时露出正文的前几行。 */
private const val PeerCollapsedLines = 4

/**
 * 另一个 Claude Code 会话发来的消息（会话互通）：和用户消息一样是 Claude 要回应的输入，所以靠右；但不是用户亲手写的，不用用户的气泡，用工作组那样的分组卡（Miuix
 * [Card]）：顶上一行图标和「来自对话 名字」，下面是正文。正文排出来超过 [PeerCollapsedLines] 行时默认收着，点顶上那行展开；对话内查找命中它时展开。 长按复制正文。
 */
@Composable
private fun PeerMessage(item: UserItem, peer: String, modifier: Modifier, inset: Dp) {
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    val text by rememberUpdatedState(item.text)
    val menu =
        remember(clipboard) {
            userMenuEntries(
                onCopy = { clipboard.setText(AnnotatedString(text)) },
                onSave = null,
                onEdit = null,
                onDelete = null,
            )
        }
    var expanded by rememberSaveable(item.id) { mutableStateOf(false) }
    // 收着的那版排出来超过几行才算长、才能展开；展开后不再排收着的那版，所以记下来
    var long by remember(item.id, item.text) { mutableStateOf(false) }
    val query = LocalTextFinder.current?.query.orEmpty()
    val found = remember(item.text, query) { findOccurrences(item.text, query).isNotEmpty() }
    val open = expanded || found
    Column(
        modifier =
            modifier.fillMaxWidth().padding(start = inset, end = inset, top = 16.dp, bottom = 6.dp),
        horizontalAlignment = Alignment.End,
    ) {
        LongPressMenu(entries = menu) {
            Card(
                modifier =
                    Modifier.widthIn(max = 316.dp)
                        .width(IntrinsicSize.Max)
                        .animateContentSize(FoldResize),
            ) {
                val peerTitle = peerSenderTitle(peer, item.peerHarness)
                val openConversation = LocalOpenConversationLink.current
                val peerSession = item.peerSession
                // 标题行：消息气泡图标和「来自对话 名字」；正文长时末尾带展开箭头，点整行展开或收起
                FoldHeaderRow(
                    icon = MiuixSymbolIcons.Community,
                    title = peerTitle,
                    expanded = open.takeIf { long },
                    onClick = if (long) ({ expanded = !expanded }) else null,
                )
                PeerBody(item, open, onOverflow = { long = true })
                if (peerSession != null && openConversation != null) {
                    Box(modifier = Modifier.padding(start = 14.dp, end = 14.dp, bottom = 8.dp)) {
                        LinkText(
                            text = Strings.chatOpenPeerConversation(),
                            onClick = { openConversation(peerSession) },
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

/**
 * 会话消息的正文：展开时是能被查找高亮的全文；收着时最多 [PeerCollapsedLines] 行，排不下时报 [onOverflow]。 不像用户自己的气泡那样按 Markdown
 * 着色：那份着色是为了和输入框里打字时看到的一样，这段文字不是在输入框里写的。
 */
@Composable
private fun PeerBody(item: UserItem, open: Boolean, onOverflow: () -> Unit) {
    val style =
        MiuixTheme.textStyles.body1.copy(
            lineHeight = 23.sp,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    val color = MiuixTheme.colorScheme.onBackground
    val modifier = Modifier.padding(start = 14.dp, end = 14.dp, bottom = 10.dp)
    if (open) {
        FindableText(
            text = item.text,
            block = 0,
            itemId = item.id,
            style = style,
            color = color,
            modifier = modifier,
        )
    } else {
        Text(
            text = item.text,
            style = style,
            color = color,
            maxLines = PeerCollapsedLines,
            overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (it.hasVisualOverflow) onOverflow() },
            modifier = modifier,
        )
    }
}

/** 用户自己发的消息：图片、附件和文字气泡，长按菜单见 [UserBubble]。 */
@Composable
private fun OwnUserBubble(
    item: UserItem,
    modifier: Modifier,
    editing: Boolean,
    onEdit: (() -> Unit)?,
    onDelete: (() -> Unit)?,
    onSave: (() -> Unit)?,
    inset: Dp,
) {
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    val text by rememberUpdatedState(item.text)
    val edit by rememberUpdatedState(onEdit)
    val delete by rememberUpdatedState(onDelete)
    val save by rememberUpdatedState(onSave)
    val hasText = item.text.isNotEmpty()
    val canSave = onSave != null && item.text.isNotBlank()
    val menu =
        remember(hasText, onEdit != null, onDelete != null, canSave, clipboard) {
            userMenuEntries(
                onCopy = if (hasText) ({ clipboard.setText(AnnotatedString(text)) }) else null,
                onSave = if (canSave) ({ save?.invoke() }) else null,
                onEdit = if (onEdit != null) ({ edit?.invoke() }) else null,
                onDelete = if (onDelete != null) ({ delete?.invoke() }) else null,
            )
        }
    Column(
        modifier =
            modifier.fillMaxWidth().padding(start = inset, end = inset, top = 16.dp, bottom = 6.dp),
        horizontalAlignment = Alignment.End,
    ) {
        // 图片文件和它的缩小图画成一张：画出了缩小图的文件不另画小标签（缩略图最多四张，其余的照样画小标签）
        val files =
            remember(item.files, item.images) {
                item.files.withoutImageFiles(item.images.take(UserThumbnailMax).map { it.original })
            }
        LongPressMenu(entries = menu) { OwnUserContent(item, files, editing) }
    }
}

/** 用户自己发的消息内容（缩略图、附件标签与文字气泡），整块挂在长按菜单里。 */
@Composable
private fun OwnUserContent(item: UserItem, files: List<String>, editing: Boolean) {
    val hasText = item.text.isNotEmpty()
    Column(horizontalAlignment = Alignment.End) {
        if (item.images.isNotEmpty()) {
            UserImages(item, last = !hasText && files.isEmpty())
        }
        files.forEachIndexed { index, path ->
            val bottom = if (!hasText && index == files.lastIndex) 0.dp else 6.dp
            FileChip(
                name = AttachedPaths.label(path),
                folder = AttachedPaths.isFolder(path),
                modifier = Modifier.padding(bottom = bottom),
            )
        }
        if (hasText) {
            UserTextBubble(item, editing)
        }
    }
}

/** 用户消息里最多画几张缩略图。 */
private const val UserThumbnailMax = 4

/** 去掉 [originals] 里的文件：图片文件和它的缩小图算一个，画了（或数了）缩小图的文件不再单算。排队条也用。 */
fun List<String>.withoutImageFiles(originals: List<String?>): List<String> = filterNot {
    it in originals
}

/** 用户消息带的图片：最多四张缩略图排一行，只有一张时画大些。 */
@Composable
private fun UserImages(item: UserItem, last: Boolean) {
    Row(
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier =
            Modifier.padding(
                bottom = if (last) 0.dp else 6.dp,
            ),
    ) {
        item.images.take(UserThumbnailMax).forEach { image ->
            ChatThumbnail(image, size = if (item.images.size == 1) 148.dp else 76.dp)
        }
    }
}

/** 用户消息的文字气泡；[editing] 时描一圈主题色边。字是原文，照输入框的样子按 Markdown 着色（[markdownSourceText]），查找高亮叠在上面。 */
@Composable
private fun UserTextBubble(item: UserItem, editing: Boolean) {
    val colors = MiuixTheme.colorScheme
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val text = remember(item.text, answer) { markdownSourceText(item.text, answer) }
    Column(
        modifier =
            Modifier.widthIn(max = 316.dp)
                .clip(UserBubbleShape)
                .background(colors.userBubble, UserBubbleShape)
                .then(
                    if (editing) Modifier.border(1.dp, colors.primary, UserBubbleShape)
                    else Modifier,
                )
                .padding(horizontal = 16.dp, vertical = 10.5.dp),
    ) {
        FindableText(
            text = text,
            block = 0,
            itemId = item.id,
            style =
                MiuixTheme.textStyles.body1.copy(
                    lineHeight = 23.sp,
                    lineHeightStyle = EditorialLineHeightStyle,
                ),
            color = colors.onBackground,
        )
    }
}

/** 用户消息的长按菜单：复制、收藏、编辑一组，删除单独一组、标成红色。 */
private fun userMenuEntries(
    onCopy: (() -> Unit)?,
    onSave: (() -> Unit)?,
    onEdit: (() -> Unit)?,
    onDelete: (() -> Unit)?,
): List<MenuEntry> {
    val main = buildList {
        if (onCopy != null) add(MenuItem(Strings.chatCopy(), MiuixSymbolIcons.Copy, onCopy))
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

/** 不在流式、也没有条目占着的 Markdown 流式状态随时删掉，终态结果交给静态缓存。 */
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

@Composable
fun AnswerBlock(
    item: AnswerItem,
    cache: StreamingMarkdownStateCache,
    modifier: Modifier = Modifier,
    /** 复制键后面的操作（这一轮的最后一段回答才有：重新生成、删除、分支）。 */
    actions: (@Composable () -> Unit)? = null,
    /** 左右留白：默认取 [LocalChatItemInsets]，聊天页 20dp，数字助理浮窗 16dp，子代理页 28dp。 */
    inset: Dp = LocalChatItemInsets.current.text,
    /** 写完后下面带复制键（和 [actions]）；中间说明不带。 */
    copyable: Boolean = true,
) {
    val displayText = item.displayText
    val imageGroups = item.answerImages?.groups.orEmpty()
    // 流式状态跟着消息走：结束后等逐字显现收尾，再换成可选中文本的静态排版。
    val streamingState =
        if (item.streaming || cache.states.containsKey(item.id)) cache.getOrCreate(item.id)
        else null
    var revealComplete by remember(item.id) { mutableStateOf(false) }
    Column(
        modifier =
            modifier.fillMaxWidth().padding(start = inset, end = inset, top = 4.dp, bottom = 6.dp),
    ) {
        when {
            item.text.isBlank() && item.streaming -> TypingIndicator(Modifier.padding(top = 4.dp))
            streamingState != null && (item.streaming || !revealComplete) ->
                StreamingAnswerContent(
                    streamingState = streamingState,
                    displayText = displayText,
                    isStreaming = item.streaming,
                    onRevealCompleteChange = { revealComplete = it },
                )
            else ->
                SelectionContainer {
                    StaticMarkdown(
                        content = displayText,
                        tone = MarkdownTone.Answer,
                        modifier = Modifier.fillMaxWidth(),
                        findItem = item.id,
                    )
                }
        }
        AnswerImageGroups(imageGroups)
        if (copyable && !item.streaming && item.text.isNotBlank()) {
            Row(
                modifier = Modifier.padding(top = 6.dp).offset(x = -IconButtonSize.Small.inset),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                CopyIconButton(
                    text = item.text,
                    size = IconButtonSize.Small,
                    tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                )
                actions?.invoke()
            }
        }
    }
}

/** 流式回答内容：挂载缓存引用并用稳定回调驱动 [StreamingMarkdown]，同时隔离 [AnswerBlock] 复杂度。 */
@Composable
private fun StreamingAnswerContent(
    streamingState: StreamingMarkdownState,
    displayText: String,
    isStreaming: Boolean,
    onRevealCompleteChange: (Boolean) -> Unit,
) {
    // 显示流式排版期间占着这份状态：回答结束时列表不删它，换成静态排版或滚出列表时才放开
    DisposableEffect(streamingState) {
        streamingState.attachContent()
        onDispose { streamingState.detachContent() }
    }
    val latestDisplayText = rememberUpdatedState(displayText)
    val contentProvider = remember(latestDisplayText) { { latestDisplayText.value } }
    val latestRevealCompleteChange by rememberUpdatedState(onRevealCompleteChange)
    val onRevealComplete =
        remember(streamingState) {
            { complete: Boolean ->
                // 先把终态排版交给静态缓存，换过去的第一帧就是最终排版，不经过原文占位
                if (complete) {
                    streamingState.snapshot?.let(staticMarkdownDocumentCache::put)
                }
                latestRevealCompleteChange(complete)
            }
        }
    StreamingMarkdown(
        state = streamingState,
        contentProvider = contentProvider,
        isStreaming = isStreaming,
        tone = MarkdownTone.Answer,
        modifier = Modifier.fillMaxWidth(),
        onRevealCompleteChange = onRevealComplete,
    )
}

/** 中间说明：同回答一样排正文，不带复制键。 */
@Composable
fun ThoughtBlock(
    item: ThoughtItem,
    cache: StreamingMarkdownStateCache,
    modifier: Modifier = Modifier,
    inset: Dp = LocalChatItemInsets.current.text,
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
    )
}

/** 回答正文下面的图片：单张照原样铺开，连着的几张是一个图片组。 */
@Composable
private fun AnswerImageGroups(groups: List<List<ImageRef>>) {
    // 按组的第一张图认组：流式输出时组里多了图，翻到的页和展开与否都留着
    groups.forEach { group ->
        key(group.first().key) {
            if (group.size == 1) ChatImage(group.first(), Modifier.padding(top = 10.dp))
            else ImageGallery(group, Modifier.padding(top = 10.dp))
        }
    }
}

@Composable
fun NoticeRow(
    item: NoticeItem,
    modifier: Modifier = Modifier,
    inset: Dp = LocalChatItemInsets.current.text,
    cardInset: Dp = LocalChatItemInsets.current.card,
) {
    val colors = MiuixTheme.colorScheme
    if (item.error || item.code == "noticeHookContext") {
        // 出错提示和 hook 原文都是又长又分行的块：靠左、可选中；出错的是出错提示块
        val horizontal = if (item.error) cardInset else inset
        SelectionContainer(
            modifier = modifier.fillMaxWidth().padding(horizontal = horizontal, vertical = 6.dp),
        ) {
            if (item.error) NoticeBlock(item.said(), StatusTone.Error)
            else
                Text(
                    text = item.said(),
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    modifier = Modifier.fillMaxWidth(),
                )
        }
    } else {
        Box(
            modifier = modifier.fillMaxWidth().padding(horizontal = inset, vertical = 8.dp),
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

/**
 * 思考与工具调用一组（[WorkGroup]）的卡片：分组卡（Miuix [Card]）里一个卡片头一级的可折叠块（[FoldBlock]），点标题行收起或展开，高度变化有动画。
 * [content] 是展开后的内容，[collapsed] 是收着时标题行下面露出的部分。图片组（[ImageGallery]）也是这张卡片。
 */
@Composable
fun WorkCard(
    icon: ImageVector,
    title: String,
    active: Boolean,
    expanded: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    dynamicTitle: (@Composable () -> String)? = null,
    trailing: (@Composable () -> Unit)? = null,
    collapsed: (@Composable ColumnScope.() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    Card(modifier = modifier.fillMaxWidth()) {
        FoldBlock(
            open = expanded,
            level = FoldHeaderLevel.Card,
            header = {
                FoldHeaderRow(
                    icon = icon,
                    title = dynamicTitle?.invoke() ?: title,
                    expanded = expanded,
                    onClick = onToggle,
                    active = active,
                    trailing = trailing?.let { { it() } },
                )
            },
            content = content,
        )
        if (collapsed != null) {
            AnimatedVisibility(visible = !expanded, enter = FoldEnter, exit = FoldExit) {
                Column(modifier = Modifier.fillMaxWidth()) { collapsed() }
            }
        }
    }
}

/** 追踪当前页面是否存在已展开且仍在流式运行中的 [ThinkingStep] 行，供聊天页与子代理页按需解冻页面毛玻璃。 */
@Stable
internal class ExpandedThinkingTracker {
    private val expandedStepIds = mutableStateMapOf<String, Boolean>()

    val hasAnyExpanded: Boolean
        get() = expandedStepIds.isNotEmpty()

    fun setExpanded(stepKey: String, expanded: Boolean) {
        if (expanded) expandedStepIds[stepKey] = true else expandedStepIds.remove(stepKey)
    }
}

/**
 * 一组连续的思考与工具调用：默认折叠成一行摘要，点开是逐步的时间线（[expandedByDefault] 时一开始就展开）。 给了 [onOpenSubagent]
 * 时，发起子代理的那一步点了进子代理查看页（参数是那一步的 tool_use id）。
 */
@Composable
fun WorkGroup(
    item: WorkItem,
    modifier: Modifier = Modifier,
    expandedByDefault: Boolean = false,
    onOpenSubagent: ((String) -> Unit)? = null,
    /** 卡片左右离页面边的距离：默认取 [LocalChatItemInsets]，聊天页 20dp，子代理页 12dp。 */
    inset: Dp = LocalChatItemInsets.current.card,
    liveThinkingText: ((ThinkingStep) -> String)? = null,
    onThinkingExpandedChange: ((String, Boolean) -> Unit)? = null,
) {
    var expanded by rememberSaveable(item.id) { mutableStateOf(expandedByDefault) }
    val running = item.steps.lastOrNull { it.running }
    val toolCount = item.steps.count { it is ToolStep }
    WorkCard(
        icon = workIcon(running),
        title = "",
        dynamicTitle = {
            rememberWorkGroupTitle(
                expanded = expanded,
                running = running,
                toolCount = toolCount,
                liveThinkingText = liveThinkingText,
            )
        },
        active = running != null,
        expanded = expanded,
        onToggle = { expanded = !expanded },
        modifier = modifier.padding(horizontal = inset, vertical = 4.dp),
        trailing = running?.let { { StepElapsedLabel(it) } },
        // 折叠着也直接露出改了哪些文件
        collapsed = { CollapsedFileChanges(item.steps, onShowAll = { expanded = true }) },
    ) {
        Column {
            WorkCardDivider()
            Spacer(Modifier.height(4.dp))
            item.steps.forEach { step ->
                WorkStepRow(
                    step = step,
                    onOpenSubagent = onOpenSubagent,
                    liveThinkingText = liveThinkingText,
                    onThinkingExpandedChange = onThinkingExpandedChange,
                )
            }
        }
    }
}

@Composable
private fun rememberWorkGroupTitle(
    expanded: Boolean,
    running: WorkStep?,
    toolCount: Int,
    liveThinkingText: ((ThinkingStep) -> String)?,
): String =
    when {
        running is ToolStep -> Strings.chatWorkRunningStep(toolCount, running.titleSaid())
        running is ThinkingStep ->
            if (!expanded) {
                val liveCollapsedThinking =
                    if (liveThinkingText != null) {
                        key(running.id) { whileStarted { liveThinkingText(running) } }
                    } else {
                        running.text
                    }
                thinkingPreviewLine(liveCollapsedThinking).ifBlank { Strings.chatThinking() }
            } else {
                Strings.chatThinking()
            }
        else -> if (toolCount > 0) Strings.chatStepsDone(toolCount) else Strings.chatThinkingDone()
    }

private val ThinkingWhitespaceRegex = Regex("\\s+")
private val ThinkingImageRegex = Regex("""!\[([^\]\n]*)]\([^)\n]*\)""")
private val ThinkingLinkRegex = Regex("""\[([^\]\n]*)]\([^)\n]*\)""")
private val ThinkingQuotePrefixRegex = Regex("""^(?:>\s*)+""")
private val ThinkingHeadingPrefixRegex = Regex("""^#{1,6}(?:\s+|$)""")
private val ThinkingListPrefixRegex = Regex("""^(?:[-*+]|\d+[.)])(?:\s+|$)""")
private val ThinkingSentenceSplitRegex = Regex("""(?<=[。！？])\s*|(?<=[.!?])\s+""")

private const val THINKING_MIN_LAST_LINE_CODE_POINTS = 12
private const val THINKING_MIN_LAST_SENTENCE_CODE_POINTS = 16

/** 从流式或完整思考文本提取适合收起态工作组卡片标题单行预览的最近一句摘要；全为空或仅格式符时返回空串。 */
internal fun thinkingPreviewLine(text: String): String {
    if (text.isBlank()) return ""
    val chosen = latestThinkingLine(text) ?: return ""
    return latestThinkingSentence(chosen)
}

private fun latestThinkingLine(text: String): String? {
    var latest: String? = null
    var end = text.length
    while (end > 0) {
        val nl = text.lastIndexOf('\n', end - 1)
        val line = cleanThinkingPreviewLine(text.substring(nl + 1, end))
        if (line != null) {
            if (latest != null) return line
            if (line.codePointCount() >= THINKING_MIN_LAST_LINE_CODE_POINTS) return line
            latest = line
        }
        if (nl < 0) break
        end = nl
    }
    return latest
}

private fun latestThinkingSentence(line: String): String {
    var prev: String? = null
    var last: String? = null
    fun push(seg: String) {
        val trimmed = seg.trim()
        if (trimmed.isEmpty()) return
        prev = last
        last = trimmed
    }
    var start = 0
    for (m in ThinkingSentenceSplitRegex.findAll(line)) {
        push(line.substring(start, m.range.first))
        start = m.range.last + 1
    }
    if (start <= line.length) push(line.substring(start))
    val current = last ?: return line
    return if (prev != null && current.codePointCount() < THINKING_MIN_LAST_SENTENCE_CODE_POINTS) {
        prev!!
    } else {
        current
    }
}

private fun String.codePointCount(): Int = codePointCount(0, length)

private fun cleanThinkingPreviewLine(rawLine: String): String? {
    var s = rawLine.trim()
    if (s.isEmpty() || isThinkingFenceOrDivider(s)) return null
    s = stripThinkingBlockPrefixes(s)
    if (s.isEmpty() || isThinkingFenceOrDivider(s)) return null
    s =
        s.replace(ThinkingImageRegex, "$1")
            .replace(ThinkingLinkRegex, "$1")
            .replace("**", "")
            .replace("__", "")
            .replace("`", "")
            .replace(ThinkingWhitespaceRegex, " ")
            .trim()
    return s.ifEmpty { null }
}

private fun isThinkingFenceOrDivider(trimmed: String): Boolean =
    trimmed.startsWith("```") ||
        trimmed.startsWith("~~~") ||
        (trimmed.length >= 3 && trimmed.all { it in "-*_|:= " } && trimmed.any { it in "-*_=" })

private fun stripThinkingBlockPrefixes(line: String): String {
    var s = line.replaceFirst(ThinkingQuotePrefixRegex, "").trimStart()
    s = s.replaceFirst(ThinkingListPrefixRegex, "").trimStart()
    s = s.replaceFirst(ThinkingQuotePrefixRegex, "").trimStart()
    s = s.replaceFirst(ThinkingHeadingPrefixRegex, "").trimStart()
    return s
}

/** 工作过程表头的图标：[running] 是在跑的那一步，工具用它自己的图标，思考是灯泡；都做完了（null）是对勾。数字助理浮窗也用。 */
fun workIcon(running: WorkStep?): ImageVector =
    when (running) {
        is ToolStep -> running.look.iconVector()
        null -> MiuixSymbolIcons.SelectAll
        else -> ZetaIcons.Lightbulb
    }

@Composable
fun WorkStepRow(
    step: WorkStep,
    onOpenSubagent: ((String) -> Unit)?,
    liveThinkingText: ((ThinkingStep) -> String)? = null,
    onThinkingExpandedChange: ((String, Boolean) -> Unit)? = null,
) {
    // 改文件的一步直接画成红绿对比
    if (step is ToolStep && step.diff != null) return FileEditStepRow(step, step.diff)
    // 发起子代理的一步：点了看它在做什么，不在这里展开
    val subagent = if (step is ToolStep && step.subagent) onOpenSubagent else null
    var expanded by rememberSaveable(step.id) { mutableStateOf(false) }
    TrackThinkingStepExpanded(step, expanded, onThinkingExpandedChange)
    val summary = stepSummary(step)
    val detail = rememberWorkStepDetail(step, expanded, liveThinkingText)
    val images = (step as? ToolStep)?.images.orEmpty()
    val filePath = (step as? ToolStep)?.filePath.orEmpty()
    FoldBlock(
        open = expanded && (detail.isNotBlank() || filePath.isNotBlank() || images.isNotEmpty()),
        header = {
            WorkStepHeader(step, summary, images.isNotEmpty(), expanded, filePath, subagent) {
                expanded = !expanded
            }
        },
    ) {
        if (filePath.isNotBlank()) FilePathBar(path = filePath, inset = 0.dp)
        if (detail.isNotBlank()) SelectionContainer { WorkStepDetail(step, detail) }
        images.forEach { image -> ChatImage(image) }
    }
}

@Composable
private fun TrackThinkingStepExpanded(
    step: WorkStep,
    expanded: Boolean,
    onThinkingExpandedChange: ((String, Boolean) -> Unit)?,
) {
    if (step !is ThinkingStep || !expanded || !step.running || onThinkingExpandedChange == null) {
        return
    }
    DisposableEffect(step.id, onThinkingExpandedChange) {
        onThinkingExpandedChange(step.id, true)
        onDispose { onThinkingExpandedChange(step.id, false) }
    }
}

@Composable
private fun rememberWorkStepDetail(
    step: WorkStep,
    expanded: Boolean,
    liveThinkingText: ((ThinkingStep) -> String)?,
): String =
    when (step) {
        is ThinkingStep ->
            if (expanded && step.running && liveThinkingText != null) {
                whileStarted { liveThinkingText(step) }
            } else {
                step.text
            }
        // 调用的说明展开时才去取，取到以前先只画结果；没展开过的不拼
        is ToolStep -> {
            val presented = rememberToolDetail(step, load = expanded)
            if (step.look.resultInDetail && !presented.isNullOrEmpty()) presented
            else if (expanded || presented != null)
                toolDetail(presented.orEmpty(), step.resultSaid())
            else ""
        }
    }

/** 一步在时间线里的样子：图标、标题、能不能展开，工具调用还有结果状态（思考没有）。工具调用的详情展开时才取，有参数或结果就能展开。 */
private class StepSummary(
    val icon: ImageVector,
    val title: String,
    val expandable: Boolean,
    val status: ToolStatus?,
)

private fun stepSummary(step: WorkStep): StepSummary =
    when (step) {
        is ThinkingStep ->
            StepSummary(ZetaIcons.Lightbulb, thinkingTitle(step), step.text.isNotBlank(), null)
        is ToolStep ->
            StepSummary(
                step.look.iconVector(),
                step.titleSaid(),
                step.look.hasDetail ||
                    !step.input.isNullOrEmpty() ||
                    !step.resultSaid().isNullOrBlank(),
                step.status,
            )
    }

private fun thinkingTitle(step: ThinkingStep): String =
    when {
        step.running -> Strings.chatThinking()
        step.seconds != null -> Strings.chatThinkingDoneIn(step.seconds)
        else -> Strings.chatThinkingDone()
    }

/** 工具调用展开后的详情：调用的说明，空一行接结果（太长的截到 3000 字）。 */
private fun toolDetail(presented: String, result: String?): String = buildString {
    append(presented.trim())
    result
        ?.takeIf { it.isNotBlank() }
        ?.let {
            if (isNotEmpty()) append("\n\n")
            append(
                it.trim().let { text ->
                    if (text.length > 3000) text.take(3000) + "\n…" else text
                },
            )
        }
}

/** 一步的标题行：点了展开详情，发起子代理的一步点了进子代理查看页（[subagent]）。 */
@Composable
private fun WorkStepHeader(
    step: WorkStep,
    summary: StepSummary,
    hasImages: Boolean,
    expanded: Boolean,
    filePath: String,
    subagent: ((String) -> Unit)?,
    onToggle: () -> Unit,
) {
    CopyPathMenu(path = filePath) {
        WorkStepHeaderRow(
            step = step,
            summary = summary,
            expandable = summary.expandable || hasImages || filePath.isNotBlank(),
            expanded = expanded,
            subagent = subagent,
            onToggle = onToggle,
        )
    }
}

@Composable
private fun WorkStepHeaderRow(
    step: WorkStep,
    summary: StepSummary,
    expandable: Boolean,
    expanded: Boolean,
    subagent: ((String) -> Unit)?,
    onToggle: () -> Unit,
) {
    // 发起子代理的一步点了进子代理查看页，末尾是跳转键而不是展开箭头
    FoldHeaderRow(
        icon = summary.icon,
        title = summary.title,
        expanded = expanded.takeIf { subagent == null && expandable },
        onClick =
            when {
                subagent != null -> ({ subagent(step.id) })
                expandable -> onToggle
                else -> null
            },
        level = FoldHeaderLevel.Step,
        active = step.running,
        onClickLabel = if (subagent != null) Strings.chatViewSubagentSteps() else null,
    ) {
        ToolStatusTrail(step)
        if (step is ToolStep && step.look.phoneTool == BrowserTools.NAME) BrowserStepButton()
        if (subagent != null) SubagentOpener()
    }
}

@Composable
private fun rememberStepElapsed(step: WorkStep): String? {
    val now = if (step.running && step.startedAt > 0L) rememberNow() else 0L
    val ms = step.elapsedMs(now) ?: return null
    if (!step.running && ms < 1_000L) return null
    return formatElapsed(ms)
}

@Composable
internal fun StepElapsedLabel(step: WorkStep) {
    val elapsed = rememberStepElapsed(step) ?: return
    Text(
        text = elapsed,
        style =
            MiuixTheme.textStyles.footnote1.copy(
                fontSize = 12.sp,
                fontFeatureSettings = "tnum",
            ),
        color = rememberWorkInk().muted,
        maxLines = 1,
        modifier = Modifier.padding(start = 8.dp),
    )
}

@Composable
private fun ToolStatusTrail(step: WorkStep) {
    if (step is ThinkingStep) {
        StepElapsedLabel(step)
        return
    }
    val tool = step as? ToolStep ?: return
    when (tool.status) {
        // 完成是常态，不标状态：只在用时够长时留一个用时。要留意的只有失败。
        ToolStatus.Running,
        ToolStatus.Success -> StepElapsedLabel(tool)
        ToolStatus.Failed -> {
            val elapsed = rememberStepElapsed(tool)
            StatusDotLabel(
                StatusTone.Error,
                if (elapsed != null) "${Strings.chatFailed()} · $elapsed" else Strings.chatFailed(),
                Modifier.padding(start = 8.dp),
                mutedText = true,
            )
        }
    }
}

/** 标题行末尾进子代理查看页的箭头记号：整行已由 [FoldHeaderRow] 承接点击与读屏说明，此处直接画图标与同级 [Chevron] 右缘齐平。 */
@Composable
private fun SubagentOpener() {
    Icon(
        imageVector = MiuixSymbolIcons.Forward,
        contentDescription = null,
        modifier = Modifier.padding(start = 6.dp).size(IconButtonSize.Small.icon),
        tint = MiuixTheme.colorScheme.primary,
    )
}

/** 一步展开后的详情：思考按 Markdown 排，工具调用是等宽字的内嵌块，太宽时横向滚动。 */
@Composable
private fun WorkStepDetail(step: WorkStep, detail: String) {
    if (step is ThinkingStep) {
        StaticMarkdown(
            content = detail,
            tone = MarkdownTone.Thinking,
            modifier = Modifier.fillMaxWidth(),
        )
    } else {
        MonoBlock(detail, containerColor = cardSurfaceColor())
    }
}
