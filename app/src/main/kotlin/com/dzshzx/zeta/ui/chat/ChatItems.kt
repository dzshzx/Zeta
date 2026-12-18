package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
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
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.tools.BrowserTools
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.FoldResize
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.breathing
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TypingIndicator
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.userBubble
import com.dzshzx.zeta.ui.components.whileStarted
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
import com.dzshzx.zeta.ui.tasks.TaskLabels
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 聊天条目与子代理页、数字助理浮窗共享的水平缩进契约：[text] 是正文、气泡与普通提示留白，[card] 是卡片外缘留白。 */
@Immutable data class ChatItemInsets(val text: Dp = 20.dp, val card: Dp = text)

val LocalChatItemInsets = staticCompositionLocalOf { ChatItemInsets() }

private val UserBubbleShape =
    SquircleShape(
        topStart = ZetaCorner.Surface,
        topEnd = ZetaCorner.Surface,
        bottomEnd = ZetaCorner.Micro,
        bottomStart = ZetaCorner.Surface,
    )

/**
 * 传入 [onExpandText] 时，长消息默认折叠，展开前通知列表暂停贴底。长按菜单：复制，能改写时还有编辑和删除。[editing] 时描一圈主题色边，表示正在编辑它。 菜单是
 * [LongPressMenu]（从气泡边上弹出，带长按震动），要在 Miuix 的 Scaffold
 * 里才显示。另一个会话发来的消息（[UserItem.peer]）画成会话消息卡片（[PeerMessage]），编辑、删除、收藏都不挂。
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
) {
    val peer = item.peer
    if (peer != null) PeerMessage(item, peer, modifier, inset)
    else OwnUserBubble(item, modifier, editing, onEdit, onDelete, onSave, inset, onExpandText)
}

private const val PeerCollapsedLines = 4

@Composable
private fun PeerMessage(item: UserItem, peer: String, modifier: Modifier, inset: Dp) {
    val context = LocalContext.current
    val text by rememberUpdatedState(item.text)
    val menu =
        remember(context) {
            userMenuEntries(
                onCopy = { copyText(context, "text", text) },
                onSave = null,
                onEdit = null,
                onDelete = null,
            )
        }
    var expanded by rememberSaveable(item.id) { mutableStateOf(false) }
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
) {
    val context = LocalContext.current
    val text by rememberUpdatedState(item.text)
    val edit by rememberUpdatedState(onEdit)
    val delete by rememberUpdatedState(onDelete)
    val save by rememberUpdatedState(onSave)
    val hasText = item.text.isNotEmpty()
    val canSave = onSave != null && item.text.isNotBlank()
    val menu =
        remember(hasText, onEdit != null, onDelete != null, canSave, context) {
            userMenuEntries(
                onCopy = if (hasText) ({ copyText(context, "text", text) }) else null,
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
        val files =
            remember(item.files, item.images) {
                item.files.withoutImageFiles(item.images.take(UserThumbnailMax).map { it.original })
            }
        LongPressMenu(entries = menu) { OwnUserContent(item, files, editing, onExpandText) }
    }
}

@Composable
private fun OwnUserContent(
    item: UserItem,
    files: List<String>,
    editing: Boolean,
    onExpandText: (() -> Unit)?,
) {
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
            UserTextBubble(item, editing, onExpandText)
        }
    }
}

private const val UserThumbnailMax = 4

fun List<String>.withoutImageFiles(originals: List<String?>): List<String> = filterNot {
    it in originals
}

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

@Composable
private fun UserTextBubble(item: UserItem, editing: Boolean, onExpandText: (() -> Unit)?) {
    val colors = MiuixTheme.colorScheme
    val answer = rememberMarkdownStyle(MarkdownTone.Answer)
    val text = remember(item.text, answer) { markdownSourceText(item.text, answer) }
    Column(
        modifier =
            Modifier.widthIn(max = 316.dp)
                .background(colors.userBubble, UserBubbleShape)
                .then(
                    if (editing) Modifier.border(1.dp, colors.primary, UserBubbleShape)
                    else Modifier,
                )
                .padding(horizontal = 16.dp, vertical = 10.5.dp),
    ) {
        val style =
            MiuixTheme.textStyles.body1.copy(
                lineHeight = 23.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )
        if (onExpandText == null) {
            FindableText(
                text = text,
                block = 0,
                itemId = item.id,
                style = style,
                color = colors.onBackground,
            )
        } else {
            var expanded by rememberSaveable(item.id, item.text) { mutableStateOf(false) }
            var overflows by remember(item.text) { mutableStateOf(false) }
            Text(
                text = text,
                style = style,
                color = colors.onBackground,
                maxLines = if (expanded) Int.MAX_VALUE else 4,
                overflow = TextOverflow.Ellipsis,
                onTextLayout = { if (!expanded) overflows = it.hasVisualOverflow },
            )
            if (overflows || expanded) {
                FoldToggleRow(
                    text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = expanded,
                    contentPadding = PaddingValues(top = 8.dp, bottom = 2.dp),
                ) {
                    if (!expanded) onExpandText()
                    expanded = !expanded
                }
            }
        }
    }
}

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
    actions: (@Composable () -> Unit)? = null,
    inset: Dp = LocalChatItemInsets.current.text,
    copyable: Boolean = true,
    liveText: (() -> String)? = null,
) {
    val displayText = item.displayText
    val imageGroups = item.answerImages?.groups.orEmpty()
    val streamingState =
        if (item.streaming || cache.states.containsKey(item.id)) cache.getOrCreate(item.id)
        else null
    var revealComplete by remember(item.id) { mutableStateOf(false) }
    var hasSelection by remember(item.id) { mutableStateOf(false) }
    val useStreaming = streamingState != null && (item.streaming || !revealComplete || hasSelection)
    Column(
        modifier =
            modifier.fillMaxWidth().padding(start = inset, end = inset, top = 4.dp, bottom = 6.dp),
    ) {
        if (item.text.isBlank() && item.streaming) {
            TypingIndicator(Modifier.padding(top = 4.dp))
        } else {
            TextSelectionContainer(
                modifier = Modifier.fillMaxWidth(),
                onHasSelectionChange =
                    if (useStreaming) { selected -> hasSelection = selected } else null,
            ) {
                if (useStreaming) {
                    StreamingAnswerContent(
                        streamingState = streamingState,
                        displayText = displayText,
                        liveText = liveText,
                        isStreaming = item.streaming,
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

@Composable
private fun StreamingAnswerContent(
    streamingState: StreamingMarkdownState,
    displayText: String,
    liveText: (() -> String)?,
    isStreaming: Boolean,
    onRevealCompleteChange: (Boolean) -> Unit,
) {
    DisposableEffect(streamingState) {
        streamingState.attachContent()
        onDispose { streamingState.detachContent() }
    }
    val latestRevealCompleteChange by rememberUpdatedState(onRevealCompleteChange)
    val onRevealComplete =
        remember(streamingState) {
            { complete: Boolean ->
                if (complete) {
                    streamingState.snapshot?.let(staticMarkdownDocumentCache::put)
                }
                latestRevealCompleteChange(complete)
            }
        }
    StreamingMarkdown(
        state = streamingState,
        contentProvider = liveText ?: { displayText },
        isStreaming = isStreaming,
        tone = MarkdownTone.Answer,
        modifier = Modifier.fillMaxWidth(),
        onRevealCompleteChange = onRevealComplete,
    )
}

@Composable
fun ThoughtBlock(
    item: ThoughtItem,
    cache: StreamingMarkdownStateCache,
    modifier: Modifier = Modifier,
    inset: Dp = LocalChatItemInsets.current.text,
    liveText: (() -> String)? = null,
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
    )
}

@Composable
private fun AnswerImageGroups(groups: List<List<ImageRef>>) {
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
        val horizontal = if (item.error) cardInset else inset
        TextSelectionContainer(
            modifier = modifier.fillMaxWidth().padding(horizontal = horizontal, vertical = 6.dp),
        ) {
            if (item.error) NoticeBlock(item.said(), StatusTone.Error)
            else
                SmallNote(
                    item.said(),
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
    Card(modifier = modifier.fillMaxWidth()) {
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
 * 一组连续的思考与工具调用，不画外框：默认折叠成左对齐的一行摘要（下面露出思考预览和改了哪些文件），点开是逐步的时间轴（[WorkTimeline]）。 给了 [onOpenSubagent]
 * 时，点启动步骤进入子代理页。带图的启动步骤先展开，进入子代理的链接放在详情里。
 */
@Composable
fun WorkGroup(
    item: WorkItem,
    modifier: Modifier = Modifier,
    expandedByDefault: Boolean = false,
    onOpenSubagent: ((String) -> Unit)? = null,
    inset: Dp = LocalChatItemInsets.current.card,
    liveThinkingText: ((ThinkingStep) -> String)? = null,
) {
    var expanded by rememberSaveable(item.id) { mutableStateOf(expandedByDefault) }
    val folds = rememberWorkFolds(item.id)
    val running = item.steps.lastOrNull { it.running }
    val toolCount = item.steps.count { it is ToolStep }
    val singleFinishedThinking =
        (item.steps.singleOrNull() as? ThinkingStep)?.takeIf { !it.running }
    val expandable =
        toolCount > 0 ||
            running != null ||
            item.steps.any { it is ThinkingStep && it.text.isNotBlank() }
    val open = expandable && expanded
    Column(modifier = modifier.fillMaxWidth().padding(horizontal = inset, vertical = 4.dp)) {
        WorkSummaryRow(
            title =
                rememberWorkGroupTitle(
                    expanded = expanded,
                    running = running,
                    toolCount = toolCount,
                    singleFinishedThinking = singleFinishedThinking,
                    liveThinkingText = liveThinkingText,
                ),
            running = running,
            expanded = expanded.takeIf { expandable },
            onToggle = { expanded = !expanded },
        )
        AnimatedVisibility(visible = open, enter = FoldEnter, exit = FoldExit) {
            if (singleFinishedThinking != null && singleFinishedThinking.text.isNotBlank()) {
                Box(Modifier.padding(bottom = 8.dp)) {
                    WorkStepDetail(
                        singleFinishedThinking,
                        singleFinishedThinking.text,
                        StepPlace.Timeline,
                    )
                }
            } else {
                WorkTimeline(item.steps, folds, onOpenSubagent, liveThinkingText)
            }
        }
        AnimatedVisibility(visible = !open, enter = FoldEnter, exit = FoldExit) {
            Column(modifier = Modifier.fillMaxWidth()) {
                CollapsedThinkingSection(
                    steps = item.steps,
                    running = running,
                    toolCount = toolCount,
                    onExpand = { stepId ->
                        if (stepId != null) folds.set(stepId, true)
                        expanded = true
                    },
                )
                CollapsedFileChanges(
                    item.steps,
                    onShowAll = {
                        folds.openChanges(item.steps)
                        expanded = true
                    },
                )
            }
        }
    }
}

/** 工作组的一行摘要：左对齐的灰字，箭头紧跟在后面；在跑时前面是当前这一步的图标，后面是用时。 */
@Composable
private fun WorkSummaryRow(
    title: String,
    running: WorkStep?,
    expanded: Boolean?,
    onToggle: () -> Unit,
) {
    val press =
        if (expanded == null) Modifier
        else
            Modifier.clip(SquircleShape(ZetaCorner.Control))
                .clickable(
                    onClickLabel = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    onClick = onToggle,
                )
    Row(
        modifier = Modifier.fillMaxWidth().heightIn(min = 36.dp).then(press),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (running != null) {
            Icon(
                imageVector = workIcon(running),
                contentDescription = null,
                modifier = Modifier.size(15.dp),
                tint = MiuixTheme.colorScheme.primary,
            )
            Spacer(Modifier.width(10.dp))
        }
        Text(
            text = title,
            style = MiuixTheme.textStyles.body2.copy(fontSize = 13.5.sp),
            color = rememberWorkInk().muted,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false).breathing(running != null),
        )
        if (running != null) StepElapsedLabel(running)
        if (expanded != null) Chevron(expanded)
    }
}

@Composable
private fun CollapsedThinkingSection(
    steps: List<WorkStep>,
    running: WorkStep?,
    toolCount: Int,
    onExpand: (String?) -> Unit,
) {
    if (running is ThinkingStep) return
    val pure = toolCount == 0
    var thinkingCount = 0
    var onlyThinking: ThinkingStep? = null
    for (step in steps) {
        if (step is ThinkingStep && step.text.isNotBlank()) {
            thinkingCount++
            onlyThinking = step
        }
    }
    if (thinkingCount == 0) return
    val thinkingKey: Any =
        if (thinkingCount == 1) {
            onlyThinking!!.id to onlyThinking.text
        } else {
            buildList(thinkingCount) {
                for (step in steps) {
                    if (step is ThinkingStep && step.text.isNotBlank()) {
                        add(step.id to step.text)
                    }
                }
            }
        }
    val (stepId, text) =
        remember(pure, thinkingKey) {
            if (pure) pureThinkingStepsExcerpt(steps) else latestThinkingStepPreview(steps)
        }
    if (text.isEmpty()) return
    CollapsedThinkingPreview(
        text = text,
        maxLines = if (pure) 3 else 1,
        showIcon = !pure,
        onClick = { onExpand(stepId) },
    )
}

@Composable
private fun CollapsedThinkingPreview(
    text: String,
    maxLines: Int,
    showIcon: Boolean,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val ink = rememberWorkInk()
    val style =
        if (maxLines > 1) {
            MiuixTheme.textStyles.footnote1.copy(
                lineHeight = 19.sp,
                lineHeightStyle = EditorialLineHeightStyle,
            )
        } else {
            MiuixTheme.textStyles.footnote1
        }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(onClickLabel = Strings.chatExpand(), onClick = onClick)
                .padding(bottom = 8.dp),
        verticalAlignment = if (showIcon) Alignment.CenterVertically else Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (showIcon) {
            Icon(
                imageVector = ZetaIcons.Lightbulb,
                contentDescription = null,
                modifier = Modifier.size(13.dp),
                tint = ink.icon,
            )
        }
        Text(
            text = text,
            style = style,
            color = colors.onSurfaceVariantSummary,
            maxLines = maxLines,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun rememberWorkGroupTitle(
    expanded: Boolean,
    running: WorkStep?,
    toolCount: Int,
    singleFinishedThinking: ThinkingStep?,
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
        toolCount > 0 -> Strings.chatStepsDone(toolCount)
        singleFinishedThinking?.seconds != null ->
            Strings.chatThinkingDoneIn(singleFinishedThinking.seconds)
        else -> Strings.chatThinkingDone()
    }

private val ThinkingImageRegex = Regex("""!\[([^\]\n]*)]\([^)\n]*\)""")
private val ThinkingLinkRegex = Regex("""\[([^\]\n]*)]\([^)\n]*\)""")
private val ThinkingQuotePrefixRegex = Regex("""^(?:>\s*)+""")
private val ThinkingHeadingPrefixRegex = Regex("""^#{1,6}(?:\s+|$)""")
private val ThinkingListPrefixRegex = Regex("""^(?:[-*+]|\d+[.)])(?:\s+|$)""")

private const val THINKING_MIN_LAST_LINE_CODE_POINTS = 12
private const val THINKING_MIN_LAST_SENTENCE_CODE_POINTS = 16
private const val THINKING_MAX_SCAN_LINES = 8
private const val THINKING_MAX_RAW_LINES = 64
private const val THINKING_EXCERPT_MAX_CODE_POINTS = 240

internal fun thinkingPreviewLine(text: String): String {
    if (text.isBlank()) return ""
    val chosen = latestThinkingLine(text) ?: return ""
    return latestThinkingSentence(chosen)
}

internal fun thinkingStepsExcerpt(
    texts: List<String>,
    limit: Int = THINKING_EXCERPT_MAX_CODE_POINTS,
): String {
    val out = StringBuilder()
    var codePoints = 0
    for (text in texts) {
        if (text.isBlank()) continue
        var start = 0
        while (start <= text.length) {
            val nl = text.indexOf('\n', start).let { if (it < 0) text.length else it }
            val line = cleanThinkingPreviewLine(text.substring(start, nl))
            if (line != null) {
                if (out.isNotEmpty()) {
                    out.append(' ')
                    codePoints++
                }
                out.append(line)
                codePoints += line.codePointCount()
                if (limit > 0 && codePoints > limit) {
                    return clipCodePoints(out.toString(), limit)
                }
            }
            if (nl == text.length) break
            start = nl + 1
        }
    }
    val plain = out.toString()
    if (limit <= 0 || plain.isEmpty()) return plain
    return clipCodePoints(plain, limit)
}

private fun pureThinkingStepsExcerpt(steps: List<WorkStep>): Pair<String?, String> {
    var firstId: String? = null
    val texts = ArrayList<String>(steps.size)
    for (step in steps) {
        if (step !is ThinkingStep || step.text.isBlank()) continue
        if (firstId == null) firstId = step.id
        texts += step.text
    }
    if (texts.isEmpty()) return null to ""
    return firstId to thinkingStepsExcerpt(texts)
}

private fun latestThinkingStepPreview(steps: List<WorkStep>): Pair<String?, String> {
    for (i in steps.lastIndex downTo 0) {
        val step = steps[i] as? ThinkingStep ?: continue
        val preview = thinkingPreviewLine(step.text)
        if (preview.isNotEmpty()) return step.id to preview
    }
    return null to ""
}

private fun latestThinkingLine(text: String): String? {
    var latest: String? = null
    var prev: String? = null
    var meaningful = 0
    var end = text.length
    while (end > 0 && text[end - 1] in "\r\n \t") {
        end--
    }
    var rawLines = 0
    while (end > 0 && rawLines < THINKING_MAX_RAW_LINES) {
        rawLines++
        val nl = text.lastIndexOf('\n', end - 1)
        val line = cleanThinkingPreviewLine(text.substring(nl + 1, end))
        if (line != null) {
            if (line.codePointCount() >= THINKING_MIN_LAST_LINE_CODE_POINTS) return line
            if (latest == null) latest = line else if (prev == null) prev = line
            meaningful++
            if (meaningful >= THINKING_MAX_SCAN_LINES) break
        }
        if (nl < 0) break
        end = nl
    }
    return prev ?: latest
}

private fun clipCodePoints(text: String, limit: Int): String {
    if (limit <= 0 || text.length <= limit) return text
    var count = 0
    var cut = -1
    var i = 0
    while (i < text.length) {
        if (count == limit - 1) cut = i
        if (count == limit) return text.substring(0, cut).trimEnd() + "…"
        i += Character.charCount(text.codePointAt(i))
        count++
    }
    return text
}

private fun latestThinkingSentence(line: String): String {
    // 只显示末句或倒数第二句。行内空白已压成一个空格，英文标点后有空格才断句。
    var end = line.length
    for (i in line.lastIndex - 1 downTo 0) {
        when (line[i]) {
            '。',
            '！',
            '？' -> Unit
            '.',
            '!',
            '?' -> if (line[i + 1] != ' ') continue
            else -> continue
        }
        val sentence = line.substring(i + 1, end).trim()
        if (sentence.isEmpty()) continue
        if (
            end < line.length || sentence.codePointCount() >= THINKING_MIN_LAST_SENTENCE_CODE_POINTS
        ) {
            return sentence
        }
        end = i + 1
    }
    return line.substring(0, end)
}

private fun String.codePointCount(): Int = codePointCount(0, length)

private fun cleanThinkingPreviewLine(rawLine: String): String? {
    var s = rawLine.trim()
    if (s.isEmpty() || isThinkingFenceOrDivider(s)) return null
    if (s.first() in ">#-*+" || s.first().isDigit()) {
        s = stripThinkingBlockPrefixes(s)
        if (s.isEmpty() || isThinkingFenceOrDivider(s)) return null
    }
    if ('[' in s) s = s.replace(ThinkingImageRegex, "$1").replace(ThinkingLinkRegex, "$1")
    s = s.replace("**", "").replace("__", "").replace("`", "")
    // 多数行本来就规整，先看一眼，免得每行都跑正则。
    val irregular = "  " in s || s.any { it != ' ' && (it.isWhitespace() || it == '\u0085') }
    val cleaned =
        (if (irregular) s.singleLine() else s.trim()).ifEmpty {
            return null
        }
    return cleaned.takeIf { it.any(Char::isLetterOrDigit) }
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

fun workIcon(running: WorkStep?): ImageVector =
    when (running) {
        is ToolStep -> running.look.iconVector()
        null -> MiuixSymbolIcons.SelectAll
        else -> ZetaIcons.Lightbulb
    }

/** 数字助理浮窗里平铺的一步，展开状态自己记。 */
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
    headerModifier: Modifier = Modifier,
    liveThinkingText: ((ThinkingStep) -> String)? = null,
) {
    if (step is ToolStep && step.diff != null) {
        return FileEditStepRow(step, step.diff, expanded, onExpandedChange, place, headerModifier)
    }
    val subagent = if (step is ToolStep && step.subagent) onOpenSubagent else null
    val summary = stepSummary(step)
    val detail = rememberWorkStepDetail(step, expanded, liveThinkingText)
    val images = (step as? ToolStep)?.images.orEmpty()
    val filePath = (step as? ToolStep)?.filePath.orEmpty()
    val liveConversation =
        if (expanded && step is ToolStep && step.id.isNotEmpty() && step.look.liveOutput) {
            LocalToolDetailContext.current.takeIf { it.subagentId.isEmpty() }?.conversation
        } else null
    if (liveConversation != null) WatchLiveCommandOutput(liveConversation, step.id)
    val hasStaticBody = detail.isNotBlank() || filePath.isNotBlank() || images.isNotEmpty()
    val hasLiveOutputBody =
        liveConversation != null &&
            !hasStaticBody &&
            rememberHasLiveCommandOutput(liveConversation, step.id)
    FoldBlock(
        open = expanded && (hasStaticBody || hasLiveOutputBody),
        bodyStart = place.bodyStart,
        header = {
            CopyPathMenu(path = filePath) {
                WorkStepHeaderRow(
                    step = step,
                    summary = summary,
                    expandable = summary.expandable || images.isNotEmpty() || filePath.isNotBlank(),
                    expanded = expanded,
                    subagent = subagent.takeIf { images.isEmpty() },
                    place = place,
                    modifier = headerModifier,
                    onToggle = { onExpandedChange(!expanded) },
                )
            }
        },
    ) {
        if (subagent != null && images.isNotEmpty()) {
            LinkText(Strings.chatViewSubagentSteps(), onClick = { subagent(step.id) })
        }
        if (filePath.isNotBlank()) FilePathBar(path = filePath, inset = 0.dp)
        if (detail.isNotBlank()) WorkStepDetail(step, detail, place)
        if (liveConversation != null) LiveCommandOutputSection(liveConversation, step.id, place)
        images.forEach { image -> ChatImage(image) }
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

@Composable
private fun LiveCommandOutputBlock(
    text: String,
    totalBytes: Long,
    truncated: Boolean,
    place: StepPlace,
) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        SmallNote(TaskLabels.outputHeader(totalBytes, truncated))
        MonoBlock(text, containerColor = place.backdrop(), tail = true)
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
        is ToolStep -> {
            val presented = rememberToolDetail(step, load = expanded)
            if (step.look.resultInDetail && !presented.isNullOrEmpty()) presented
            else if (expanded || presented != null)
                toolDetail(presented.orEmpty(), step.resultSaid())
            else ""
        }
    }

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
                    !step.resultSaid().isNullOrBlank() ||
                    step.look.liveOutput,
                step.status,
            )
    }

private fun thinkingTitle(step: ThinkingStep): String =
    when {
        step.running -> Strings.chatThinking()
        step.seconds != null -> Strings.chatThinkingDoneIn(step.seconds)
        else -> Strings.chatThinkingDone()
    }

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

/** 内嵌块衬着的底色：聊天里直接在页面底色上，浮窗里在卡片上。 */
@Composable
private fun StepPlace.backdrop(): Color =
    if (this == StepPlace.Flat) cardSurfaceColor() else baseSurfaceColor()

/** 时间轴上的标题：合并行里的一项只留文件名，目录另成灰字。 */
internal fun StepPlace.stepTitle(title: String, filePath: String): String =
    if (this == StepPlace.Nested && filePath.isNotBlank()) pathName(filePath) else title

internal fun StepPlace.stepHint(step: ToolStep): String =
    when {
        this == StepPlace.Flat -> ""
        step.filePath.isNotBlank() -> pathDir(step.filePath)
        else -> step.look.hint
    }

@Composable
internal fun StepPlace.titleColor(step: WorkStep): Color =
    if (this == StepPlace.Timeline && step is ToolStep) rememberWorkInk().title
    else Color.Unspecified

@Composable
internal fun StepPlace.iconTint(step: WorkStep): Color =
    if (this != StepPlace.Flat && step is ToolStep && step.status == ToolStatus.Failed)
        MiuixTheme.colorScheme.error
    else Color.Unspecified

@Composable
private fun WorkStepHeaderRow(
    step: WorkStep,
    summary: StepSummary,
    expandable: Boolean,
    expanded: Boolean,
    subagent: ((String) -> Unit)?,
    place: StepPlace,
    modifier: Modifier,
    onToggle: () -> Unit,
) {
    FoldHeaderRow(
        icon = summary.icon.takeIf { place != StepPlace.Nested },
        title = place.stepTitle(summary.title, (step as? ToolStep)?.filePath.orEmpty()),
        hint = (step as? ToolStep)?.let(place::stepHint).orEmpty(),
        titleColor = place.titleColor(step),
        iconTint = place.iconTint(step),
        modifier = modifier,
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
        ToolStatusTrail(step, place)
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
    rememberStepElapsed(step)?.let { ElapsedText(it) }
}

@Composable
internal fun ElapsedText(text: String) {
    Text(
        text = text,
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
internal fun ToolStatusTrail(step: WorkStep, place: StepPlace) {
    val tool = step as? ToolStep
    if (tool?.status != ToolStatus.Failed) return StepElapsedLabel(step)
    val elapsed = rememberStepElapsed(tool)
    if (place == StepPlace.Flat) {
        StatusDotLabel(
            StatusTone.Error,
            if (elapsed != null) "${Strings.chatFailed()} · $elapsed" else Strings.chatFailed(),
            Modifier.padding(start = 8.dp),
            mutedText = true,
        )
        return
    }
    Text(
        text = Strings.chatFailed(),
        style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.sp),
        color = MiuixTheme.colorScheme.error,
        maxLines = 1,
        modifier = Modifier.padding(start = 8.dp),
    )
    if (elapsed != null) ElapsedText(elapsed)
}

@Composable
private fun SubagentOpener() {
    Icon(
        imageVector = MiuixSymbolIcons.Forward,
        contentDescription = null,
        modifier = Modifier.padding(start = 6.dp).size(IconButtonSize.Small.icon),
        tint = MiuixTheme.colorScheme.primary,
    )
}

@Composable
private fun WorkStepDetail(step: WorkStep, detail: String, place: StepPlace) {
    if (step is ThinkingStep) {
        TextSelectionContainer(Modifier.fillMaxWidth()) {
            StaticMarkdown(
                content = detail,
                tone = MarkdownTone.Thinking,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    } else {
        MonoBlock(detail, containerColor = place.backdrop())
    }
}
