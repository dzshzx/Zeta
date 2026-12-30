package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentControls
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentAvatar
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardTextInset
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.miuix.UnavailablePage
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.disabledButton
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.rememberRetainedWhile
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.tasks.StopTaskRow
import com.dzshzx.zeta.ui.tasks.TaskLabels
import com.dzshzx.zeta.ui.tasks.formatAgentTreeWorktreeLabel
import com.dzshzx.zeta.ui.tasks.label
import com.dzshzx.zeta.ui.tasks.stopSummary
import com.dzshzx.zeta.ui.tasks.taskStateColor
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.squircle.squircleBackground
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val SubagentItemInsets =
    ChatItemInsets(text = CardTextInset, card = CardGroupHorizontalPadding)

/** 当前子代理页面链路上已打开的全部调用/规范 ID，用于拦截自引用与祖先环路，避免嵌套子代理离页时 `clearSubagent` 误伤外层缓存。 */
internal val LocalSubagentAncestors = compositionLocalOf<Set<String>> { emptySet() }

/**
 * 子代理查看页：聊天里点开发起子代理的那一步、后台任务面板里点子代理进来。[conversationKey] 是所在对话的 key， [toolUseId]
 * 是发起子代理的那一步。页面开着时核心增量读它的记录、推过来（conv.subagent）；它的步骤里又派了子代理时，可以接着点进去。 它在后台任务清单里时，概要里另有用时和停止；给了
 * [onOpenConversation]（从后台任务面板进来）时还有所属对话，点了切过去。
 */
@Composable
fun SubagentScreen(
    conversationKey: String,
    toolUseId: String,
    onBack: () -> Unit,
    onOpenConversation: ((String) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    if (conversation == null) {
        UnavailablePage(Strings.chatSubagent(), Strings.chatChatClosed(), onBack)
        return
    }
    WatchWhileStarted(
        conversation,
        toolUseId,
        onStart = { conversation.watchSubagent(toolUseId, true) },
        onStop = { conversation.watchSubagent(toolUseId, false) },
    )
    DisposableEffect(conversation, toolUseId) {
        onDispose { conversation.clearSubagent(toolUseId) }
    }
    var nested by remember(conversationKey, toolUseId) { mutableStateOf<String?>(null) }
    val nestedTransition = remember(conversationKey, toolUseId) { MutableTransitionState(false) }
    nestedTransition.targetState = nested != null
    val nestedScrubbing = remember(conversationKey, toolUseId) { mutableStateOf(false) }
    val parentAncestors = LocalSubagentAncestors.current
    var selfAliases by remember(conversation, toolUseId) { mutableStateOf<Set<String>>(emptySet()) }
    val ancestorsForNested =
        remember(parentAncestors, toolUseId, selfAliases) {
            buildSet {
                addAll(parentAncestors)
                if (toolUseId.isNotBlank()) add(toolUseId)
                addAll(selfAliases)
            }
        }
    val context = LocalContext.current
    val filePreview = rememberFilePreviewHost(conversation.backend, conversation.key to toolUseId)
    val linkBase = rememberFileLinkBase(conversation)
    Box(Modifier.fillMaxSize()) {
        ProvideFilePreviewMarkdownLocals(filePreview = filePreview, linkBase = linkBase) {
            ProvideConversationRenderContext(
                backend = conversation.backend,
                conversation = conversation,
                subagentId = toolUseId,
            ) {
                CompositionLocalProvider(
                    LocalOpenConversationLink provides
                        remember(conversation, conversations, context, onBack) {
                            { targetId ->
                                conversations.openConversationLink(
                                    backend = conversation.backend,
                                    sessionId = targetId,
                                    onOpened = onBack,
                                    onMissing = {
                                        context.showToast(Strings.chatConversationNotFound())
                                    },
                                )
                            }
                        },
                ) {
                    ProvidePageOcclusion(
                        occluded = {
                            filePreview.occludesUnderlying ||
                                (nested != null &&
                                    nestedTransition.isSettledVisible &&
                                    !nestedScrubbing.value)
                        },
                        isolateNavigation = {
                            filePreview.hasVisibleOverlay ||
                                nested != null ||
                                nestedTransition.isVisibleOrTransitioning
                        },
                    ) {
                        val log =
                            whileStarted { conversation.subagentListView(toolUseId) }
                                ?: ConvSubagent(toolUseId)
                        // 聊天步骤传调用 ID，执行树传代理 ID。拿到记录后用规范 ID 找回同一行的名字、头像与计时。
                        val agentId = log.meta?.agentId?.takeIf { it.isNotBlank() }
                        val root = whileStarted {
                            conversation.agentTree?.roots?.firstOrNull {
                                it.id == toolUseId || it.id == agentId
                            }
                        }
                        val task = whileStarted {
                            conversation.tasks.list.firstOrNull {
                                it.kind == TaskKind.Agent &&
                                    (it.toolUseId == toolUseId ||
                                        it.id == toolUseId ||
                                        it.id == agentId)
                            }
                        }
                        val resolvedAliases =
                            remember(agentId, task?.id, task?.toolUseId) {
                                setOfNotNull(
                                    agentId,
                                    task?.id?.takeIf { it.isNotBlank() },
                                    task?.toolUseId?.takeIf { it.isNotBlank() },
                                )
                            }
                        SideEffect {
                            if (selfAliases != resolvedAliases) selfAliases = resolvedAliases
                        }
                        val canStopTask = whileStarted {
                            task != null && conversation.canStopSubagent(task.id, task.toolUseId)
                        }
                        val showStopTask = whileStarted {
                            task != null &&
                                (task.stopping || canStopTask || conversation.hasAgentControl)
                        }
                        val isProcessAlive = whileStarted { conversation.isProcessAlive }
                        val hasAgentControl = whileStarted { conversation.hasAgentControl }
                        val controlTargetId = agentId ?: task?.id ?: toolUseId
                        var subagentControls by
                            remember(conversation, controlTargetId) {
                                mutableStateOf<SubagentControls?>(null)
                            }
                        var directStopping by
                            remember(conversation, controlTargetId) { mutableStateOf(false) }
                        LaunchedEffect(
                            conversation,
                            controlTargetId,
                            isProcessAlive,
                            hasAgentControl,
                            log.state,
                        ) {
                            subagentControls =
                                if (isProcessAlive && hasAgentControl) {
                                    conversation.querySubagentControls(controlTargetId)
                                } else {
                                    null
                                }
                        }
                        LaunchedEffect(log.state, subagentControls?.canStop) {
                            if (log.state.isTerminal || subagentControls?.canStop != true) {
                                directStopping = false
                            }
                        }
                        val canDirectStop =
                            subagentControls?.canStop == true && !log.state.isTerminal
                        val liveThinking =
                            remember(conversation, toolUseId) {
                                { workId: String, step: ThinkingStep ->
                                    conversation.liveSubagentThinking(toolUseId, workId, step)
                                }
                            }
                        val liveItemText =
                            remember(conversation, toolUseId) {
                                { index: Int, item: ChatItem ->
                                    conversation.liveSubagentItemText(toolUseId, index, item)
                                }
                            }
                        SubagentPage(
                            log,
                            onBack,
                            onOpenSubagent = { targetId ->
                                if (
                                    nested == null &&
                                        targetId.isNotBlank() &&
                                        targetId != toolUseId &&
                                        targetId !in parentAncestors &&
                                        targetId !in resolvedAliases
                                ) {
                                    nested = targetId
                                }
                            },
                            root = root,
                            onRetry = {
                                conversation.clearSubagent(toolUseId)
                                conversation.watchSubagent(toolUseId, false)
                                conversation.watchSubagent(toolUseId, true)
                            },
                            task =
                                task?.let {
                                    SubagentTask(
                                        task = it,
                                        canStop = canStopTask || subagentControls?.canStop == true,
                                        showStop =
                                            showStopTask || subagentControls?.canStop == true,
                                        onStop = { conversation.stopTask(it.id) },
                                    )
                                },
                            owner =
                                onOpenConversation?.let { open ->
                                    SubagentOwner(conversation.label()) {
                                        open(conversation.openKey)
                                    }
                                },
                            liveThinking = liveThinking,
                            liveItemText = liveItemText,
                            canDirectStop = canDirectStop,
                            directStopping = directStopping,
                            onDirectStop = {
                                if (!directStopping) {
                                    directStopping = true
                                    conversation.stopTask(controlTargetId)
                                }
                            },
                            canSendFollowUp = subagentControls?.canSend == true,
                            onSendFollowUp = { text ->
                                conversation.sendToSubagent(controlTargetId, text).onFailure { err
                                    ->
                                    context.showToast(
                                        Strings.subagentSendFailed(
                                            err.message?.takeIf { it.isNotBlank() }
                                                ?: Strings.coreFailed(),
                                        ),
                                    )
                                }
                            },
                        )
                    }
                    ProvidePageOcclusion(
                        occluded = {
                            nested != null &&
                                nestedTransition.isSettledVisible &&
                                !nestedScrubbing.value
                        },
                        isolateNavigation = {
                            nested != null || nestedTransition.isVisibleOrTransitioning
                        },
                    ) {
                        FilePreviewOverlays(filePreview)
                    }
                }
            }
        }
        CompositionLocalProvider(LocalSubagentAncestors provides ancestorsForNested) {
            SubagentOverlay(
                conversationKey = conversationKey,
                agentId = nested,
                onBack = { nested = null },
                onOpenConversation = onOpenConversation,
                state = nestedTransition,
                onBackScrubChange = { nestedScrubbing.value = it },
            )
        }
    }
}

/** 从当前对话打开一层子代理。手势返回与顶栏返回共用关闭动作，退出动画期间沿用原来的 ID。 */
@Composable
internal fun SubagentOverlay(
    conversationKey: String,
    agentId: String?,
    onBack: () -> Unit,
    onOpenConversation: ((String) -> Unit)?,
    state: MutableTransitionState<Boolean> = remember { MutableTransitionState(agentId != null) },
    onBackScrubChange: ((Boolean) -> Unit)? = null,
) {
    state.targetState = agentId != null
    val shown = rememberRetainedWhile(agentId, keepWhenNull = state.isVisibleOrTransitioning)
    SlideInPage(
        state = state,
        onBack = onBack,
        onBackScrubChange = onBackScrubChange,
    ) {
        shown?.let { id ->
            key(conversationKey, id) {
                SubagentScreen(conversationKey, id, onBack, onOpenConversation)
            }
        }
    }
}

/** 子代理在后台任务清单里的那一项：[canStop] 是对话的进程还在且允许单停，[showStop] 决定是否展示停止行，[onStop] 停掉它。 */
class SubagentTask(
    val task: BackgroundTask,
    val canStop: Boolean,
    val showStop: Boolean = canStop,
    val onStop: () -> Unit,
)

class SubagentOwner(val label: String, val onOpen: () -> Unit)

/** 子代理的对话记录。指令和后续消息共用聊天气泡，工具步骤默认收起。更多面板里可以查看代理属性、回到所属对话或停止后台任务。 */
@Composable
fun SubagentPage(
    log: ConvSubagent,
    onBack: () -> Unit,
    onOpenSubagent: ((String) -> Unit)? = null,
    task: SubagentTask? = null,
    owner: SubagentOwner? = null,
    onRetry: (() -> Unit)? = null,
    liveThinking: ((String, ThinkingStep) -> ThinkingStep)? = null,
    liveItemText: ((Int, ChatItem) -> String)? = null,
    root: ChatAgentTreeRoot? = null,
    canDirectStop: Boolean = false,
    directStopping: Boolean = false,
    onDirectStop: (() -> Unit)? = null,
    canSendFollowUp: Boolean = false,
    onSendFollowUp: (suspend (String) -> Result<Unit>)? = null,
) {
    var showDetails by remember(log.toolUseId) { mutableStateOf(false) }
    var confirmStop by remember(log.toolUseId) { mutableStateOf(false) }
    val prompt = log.prompt.ifBlank { task?.task?.command.orEmpty() }
    val title =
        root?.role?.ifBlank { root.label.ifBlank { root.typeName } }?.takeIf { it.isNotBlank() }
            ?: log.meta?.description?.takeIf { it.isNotBlank() }
            ?: task?.task?.let(TaskLabels::title)
            ?: log.meta?.agentType?.takeIf { it.isNotBlank() }
            ?: Strings.chatSubagent()
    val model = log.modelName.ifBlank { log.meta?.model.orEmpty() }
    val effort = effortLabel(log.meta?.effort).orEmpty()
    val listState = rememberLazyListState()
    val markdownCache = remember { StreamingMarkdownStateCache() }
    val follow = rememberFollowBottom(listState)
    val items = log.items
    // 有些记录的第一条就是委派指令。优先沿用它的附件，避免同一条指令显示两次。
    val promptInLog =
        (items.firstOrNull() as? UserItem)?.takeIf {
            it.peer == null && it.text == prompt && prompt.isNotBlank()
        }
    DiscardFinishedMarkdownStates(markdownCache, items)
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    var hasListSelection by remember { mutableStateOf(false) }
    CompositionLocalProvider(LocalChatItemInsets provides SubagentItemInsets) {
        MiuixPageScaffold(
            title = title,
            titleContent = {
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = ZetaSpacing.XsPlus),
                    horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    AgentAvatar(root?.id ?: log.toolUseId)
                    Text(
                        text = title.singleLine(),
                        modifier = Modifier.semantics { heading() },
                        style = MiuixTheme.textStyles.headline2,
                        fontWeight = ZetaFontWeight.PageTitle,
                        color = MiuixTheme.colorScheme.onBackground,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            },
            onBack = onBack,
            actions = {
                val showTaskStop =
                    task != null && task.task.running && task.canStop && !task.task.stopping
                val showDirectStop =
                    !showTaskStop &&
                        (task == null || !task.task.running) &&
                        canDirectStop &&
                        !directStopping &&
                        onDirectStop != null
                if (showTaskStop || showDirectStop) {
                    IconActionButton(
                        icon = ZetaIcons.Stop,
                        contentDescription = Strings.tasksStop(),
                        tint = statusTextColor(StatusTone.Error),
                        onClick = { confirmStop = true },
                    )
                }
                IconActionButton(
                    MiuixSymbolIcons.More,
                    Strings.componentsMore(),
                    onClick = { showDetails = true },
                )
            },
            topBarBottomContent = { SubagentInfoLine(log, root, task?.task, model, effort) },
            bottomBar =
                if (canSendFollowUp && onSendFollowUp != null) {
                    {
                        SubagentFollowUpBar(
                            onSend = { text ->
                                onSendFollowUp(text).also { if (it.isSuccess) follow.resume() }
                            },
                        )
                    }
                } else {
                    null
                },
            isContentScrolled = scrolled,
        ) { scope ->
            Box(Modifier.fillMaxSize()) {
                ProvideSelectionScrollViewport(
                    scrollable = listState,
                    contentPadding = scope.contentPadding,
                    onSelectionChange = follow::onSelectionChange,
                    modifier = Modifier.fillMaxSize(),
                ) {
                    TextSelectionContainer(
                        modifier = Modifier.fillMaxSize(),
                        scrollsInternally = true,
                        onHasSelectionChange = { hasListSelection = it },
                    ) {
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.miuixPageScroll().followBottom(follow, listState),
                            contentPadding = scope.contentPadding,
                        ) {
                            subagentErrorText(log, task)?.let { error ->
                                textBlock("error", error, title = Strings.tasksError())
                            }
                            if (prompt.isNotBlank()) {
                                item(key = "prompt") {
                                    DisableTextSelection {
                                        val message = promptInLog ?: UserItem("prompt", prompt)
                                        UserBubble(message, onExpandText = follow::pause)
                                    }
                                }
                            }
                            subagentStepsContent(
                                log = log,
                                items =
                                    if (promptInLog != null) items.subList(1, items.size)
                                    else items,
                                indexOffset = if (promptInLog != null) 1 else 0,
                                markdownCache = markdownCache,
                                onOpenSubagent = onOpenSubagent,
                                onExpandUser = follow::pause,
                                onRetry = onRetry,
                                liveThinking = liveThinking,
                                liveItemText = liveItemText,
                                externalSelectionActive = hasListSelection,
                            )
                            item(key = "miuix_page_tail") { Spacer(Modifier.height(32.dp)) }
                        }
                    }
                }
                VerticalScrollBar(
                    adapter = rememberScrollBarAdapter(listState),
                    modifier = Modifier.align(Alignment.CenterEnd).fillMaxHeight(),
                    trackPadding = scope.contentPadding,
                )
                PageBottomSheet(
                    show = showDetails,
                    title = Strings.chatSubagent(),
                    onDismissRequest = { showDetails = false },
                ) {
                    SubagentSummary(
                        log = log,
                        root = root,
                        title = title,
                        model = model,
                        effort = effort,
                        task = task,
                        owner = owner,
                        canDirectStop = canDirectStop,
                        directStopping = directStopping,
                        onDirectStop = onDirectStop,
                    ) {
                        showDetails = false
                        confirmStop = true
                    }
                }
                SubagentStopDialog(
                    task = task,
                    title = title,
                    canDirectStop = canDirectStop,
                    onDirectStop = onDirectStop,
                    show = confirmStop,
                ) {
                    confirmStop = false
                }
                val previewHost = LocalFilePreviewHost.current
                if (previewHost != null && !previewHost.hasVisibleOverlay) {
                    FilePreviewDialogs(previewHost)
                }
            }
        }
    }
}

@Composable
private fun SubagentFollowUpBar(
    onSend: suspend (String) -> Result<Unit>,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val fieldState = rememberTextFieldState()
    val fieldFocused = remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    var sending by remember { mutableStateOf(false) }
    val trimmed = fieldState.text.toString().trim()
    val canSend = trimmed.isNotEmpty() && !sending
    ClearFocusOnImeHide(isFieldFocused = { fieldFocused.value })
    fun dispatch() {
        val body = fieldState.text.toString().trim()
        if (body.isEmpty() || sending) return
        sending = true
        scope.launch {
            val result = onSend(body)
            if (result.isSuccess) {
                fieldState.clearText()
            }
            sending = false
        }
    }
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(horizontal = CardGroupHorizontalPadding, vertical = ZetaSpacing.Sm)
                .squircleBackground(
                    color = SolidSurface.capsuleFill(),
                    cornerRadius = ZetaCorner.Card.dp,
                )
                .squircleBorder(
                    width = SolidSurface.StrokeWidth.dp,
                    color = SolidSurface.strokeColor(),
                    cornerRadius = ZetaCorner.Card.dp,
                )
                .padding(
                    start = ZetaSpacing.Md,
                    end = ZetaSpacing.Sm,
                    top = ZetaSpacing.Xs,
                    bottom = ZetaSpacing.Xs,
                ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
    ) {
        val hint = Strings.subagentSendHint()
        Box(
            modifier = Modifier.weight(1f),
            contentAlignment = Alignment.CenterStart,
        ) {
            if (fieldState.text.isEmpty()) {
                Text(
                    text = hint,
                    modifier =
                        Modifier.fillMaxWidth().padding(vertical = ZetaSpacing.Sm).semantics {
                            hideFromAccessibility()
                        },
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            BasicTextField(
                state = fieldState,
                enabled = !sending,
                textStyle = MiuixTheme.textStyles.body2.copy(color = colors.onBackground),
                cursorBrush = SolidColor(colors.primary),
                lineLimits =
                    TextFieldLineLimits.MultiLine(minHeightInLines = 1, maxHeightInLines = 4),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                onKeyboardAction = { dispatch() },
                modifier =
                    Modifier.fillMaxWidth()
                        .onFocusChanged { fieldFocused.value = it.isFocused }
                        .semantics { contentDescription = hint },
                decorator = { innerTextField ->
                    Box(
                        modifier =
                            Modifier.fillMaxWidth()
                                .heightIn(min = ZetaControlSize.Touch)
                                .padding(vertical = ZetaSpacing.Sm),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        innerTextField()
                    }
                },
            )
        }
        val fillColor =
            if (canSend) colors.primary
            else colors.onBackground.copy(alpha = if (colors.isDark) 0.08f else 0.06f)
        val iconTint = if (canSend) colors.onPrimary else colors.disabledOnSurface
        val sendDescription = Strings.composerSend()
        Box(
            modifier =
                Modifier.size(IconButtonSize.Medium.box)
                    .clip(CircleShape)
                    .semantics { contentDescription = sendDescription }
                    .then(
                        if (canSend) {
                            Modifier.clickable(role = Role.Button, onClick = ::dispatch)
                        } else {
                            Modifier.disabledButton(active = false)
                        },
                    )
                    .drawBehind { drawCircle(fillColor, 16.dp.toPx()) },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = ZetaIcons.ArrowUp,
                contentDescription = null,
                modifier = Modifier.size(IconButtonSize.Medium.icon),
                tint = iconTint,
            )
        }
    }
}

internal fun subagentErrorText(log: ConvSubagent, task: SubagentTask?): String? =
    log.error.takeIf { it.isNotEmpty() }
        ?: task?.task?.error?.takeIf { it.isNotEmpty() }
        ?: task?.task?.takeIf { it.state == TaskState.Failed }?.summary?.takeIf { it.isNotEmpty() }

private val SubagentState.isTerminal: Boolean
    get() =
        this == SubagentState.Completed ||
            this == SubagentState.Failed ||
            this == SubagentState.Stopped ||
            this == SubagentState.Killed

@Composable
private fun SubagentStopDialog(
    task: SubagentTask?,
    title: String,
    canDirectStop: Boolean,
    onDirectStop: (() -> Unit)?,
    show: Boolean,
    onDismiss: () -> Unit,
) {
    val useTask = task != null && task.task.running && task.canStop
    if (!useTask && !(canDirectStop && onDirectStop != null)) return
    val summary =
        if (task != null) stopSummary(task.task)
        else title.clipChars(80, "…") + "\n" + Strings.tasksStopAgentNote()
    ConfirmDialog(
        show = show,
        title = Strings.tasksStopConfirm(),
        summary = summary,
        confirmText = Strings.tasksStop(),
        destructive = true,
        onConfirm = {
            onDismiss()
            if (useTask) task!!.onStop() else onDirectStop?.invoke()
        },
        onDismissRequest = onDismiss,
    )
}

private fun LazyListScope.subagentStepsContent(
    log: ConvSubagent,
    items: List<ChatItem>,
    indexOffset: Int,
    markdownCache: StreamingMarkdownStateCache,
    onOpenSubagent: ((String) -> Unit)?,
    onExpandUser: () -> Unit,
    onRetry: (() -> Unit)?,
    liveThinking: ((String, ThinkingStep) -> ThinkingStep)?,
    liveItemText: ((Int, ChatItem) -> String)?,
    externalSelectionActive: Boolean,
) {
    if (log.skipped > 0) {
        item(key = "skipped") {
            NoticeRow(
                NoticeItem(
                    "skipped",
                    Strings.chatEarlierNotLoaded(log.skipped),
                    error = false,
                ),
                wrapSelection = false,
            )
        }
    }
    val tail = log.state == SubagentState.Running && !isTailProducing(items.lastOrNull())
    val count = items.size + if (tail) 1 else 0
    if (count == 0 && log.state != SubagentState.Loading) {
        item(key = "empty") { DisableTextSelection { NoSteps(log, onRetry) } }
    }
    itemsIndexed(
        items,
        key = { _, item -> item.id },
        contentType = { _, item -> item::class },
    ) { index, item ->
        SubagentStep(
            index = index,
            realIndex = index + indexOffset,
            count = count,
            item = item,
            markdownCache = markdownCache,
            onOpenSubagent = onOpenSubagent,
            onExpandUser = onExpandUser,
            liveThinking = liveThinking,
            liveItemText = liveItemText,
            externalSelectionActive = externalSelectionActive,
        )
    }
    if (tail) {
        item(key = "working") {
            DisableTextSelection {
                TypingRow(
                    inset = LocalChatItemInsets.current.text,
                    contentDescription = Strings.chatWorking(),
                )
            }
        }
    }
}

@Composable
private fun elapsed(log: ConvSubagent, root: ChatAgentTreeRoot?, task: BackgroundTask?): String? {
    val start =
        root?.startedAt?.takeIf { it > 0 } ?: task?.startedAt?.takeIf { it > 0 } ?: return null
    val end = root?.endedAt?.takeIf { it > 0 } ?: task?.endedAt
    val now =
        when {
            end != null -> end
            log.state == SubagentState.Running || log.state == SubagentState.Waiting ->
                rememberNow()
            else -> return null
        }
    return formatElapsed(now - start)
}

@Composable
private fun SubagentInfoLine(
    log: ConvSubagent,
    root: ChatAgentTreeRoot?,
    task: BackgroundTask?,
    model: String,
    effort: String,
) {
    val colors = MiuixTheme.colorScheme
    val secondary = colors.onSurfaceVariantSummary
    val (state, color) = stateLabel(log)
    val modelLabel =
        log.modelText.ifBlank {
            listOf(model, effort).filter(String::isNotBlank).joinToString(" · ")
        }
    val worktreeText = formatAgentTreeWorktreeLabel(log.worktree, log.worktreeLabel)
    Column(
        Modifier.fillMaxWidth().padding(horizontal = CardTextInset),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xxs),
    ) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (modelLabel.isNotEmpty())
                Text(
                    text = modelLabel,
                    style = MiuixTheme.textStyles.footnote1,
                    color = secondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            Text(
                text = state,
                style = MiuixTheme.textStyles.footnote1,
                color = if (color == Color.Unspecified) secondary else color,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (modelLabel.isEmpty()) Spacer(Modifier.weight(1f))
            elapsed(log, root, task)?.let {
                Text(
                    text = it,
                    style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                    color = secondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (worktreeText.isNotEmpty()) {
            Text(
                text = Strings.promptDelegatedWorktree(worktreeText),
                style = MiuixTheme.textStyles.footnote1,
                color =
                    if (log.worktree?.isDirtyPreserved == true) statusTextColor(StatusTone.Warning)
                    else secondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SubagentSummary(
    log: ConvSubagent,
    root: ChatAgentTreeRoot?,
    title: String,
    model: String,
    effort: String,
    task: SubagentTask?,
    owner: SubagentOwner?,
    canDirectStop: Boolean = false,
    directStopping: Boolean = false,
    onDirectStop: (() -> Unit)? = null,
    onStop: () -> Unit,
) {
    val entry = task?.task
    val (state, color) = stateLabel(log)
    val description = log.meta?.description?.takeIf { it.isNotBlank() } ?: entry?.description
    SheetSectionCard(insideMargin = PaddingValues(vertical = ZetaSpacing.Xs)) {
        BasicComponent(
            title = title,
            summary = description?.takeIf { it.isNotBlank() && it != title },
        )
        ValueRow(Strings.chatStatus(), state, color = color)
        elapsed(log, root, entry)?.let {
            val active = log.state == SubagentState.Running || log.state == SubagentState.Waiting
            ValueRow(if (active) Strings.tasksElapsedRunning() else Strings.tasksElapsedTook(), it)
        }
        (log.meta?.agentType ?: entry?.agentType ?: root?.typeName)
            ?.takeIf { it.isNotBlank() }
            ?.let {
                ValueRow(Strings.chatSubagentType(), it)
            }
        if (model.isNotBlank()) ValueRow(Strings.chatModel(), model)
        if (effort.isNotBlank()) ValueRow(Strings.chatEffort(), effort)
        val worktreeText = formatAgentTreeWorktreeLabel(log.worktree, log.worktreeLabel)
        val worktreePath = log.worktree?.path?.trim().orEmpty()
        if (worktreeText.isNotEmpty() || worktreePath.isNotEmpty()) {
            ValueRow(
                title = Strings.agentTreeWorktreeLabel(),
                value = worktreeText.ifBlank { worktreePath },
                summary = worktreePath.takeIf { it.isNotEmpty() && it != worktreeText },
                color =
                    if (log.worktree?.isDirtyPreserved == true) statusTextColor(StatusTone.Warning)
                    else Color.Unspecified,
            )
        }
        val uses = log.toolUses.takeIf { it > 0 } ?: entry?.toolUses
        if (uses != null) ValueRow(Strings.chatToolCalls(), Strings.chatTimes(uses))
        owner?.let { ValuePickerRow(Strings.tasksConversation(), it.label, it.onOpen) }
        if (entry?.running == true && (entry.stopping || task.showStop)) {
            StopTaskRow(entry, task.canStop, onStop)
        } else if (canDirectStop && onDirectStop != null) {
            DangerRow(
                title =
                    if (directStopping) Strings.tasksStoppingEllipsis()
                    else Strings.tasksStopThis(),
                enabled = !directStopping,
                onClick = onStop,
            )
        }
    }
}

@Composable
private fun stateLabel(log: ConvSubagent): Pair<String, Color> {
    if (log.swarmStatusText.isNotBlank()) {
        val color =
            when (log.state) {
                SubagentState.Running -> statusTextColor(StatusTone.Running)
                SubagentState.Failed -> statusTextColor(StatusTone.Error)
                else -> Color.Unspecified
            }
        return log.swarmStatusText to color
    }
    return when (log.state) {
        SubagentState.Running -> taskLabel(TaskState.Running)
        SubagentState.Waiting -> CoreStrings.agentTreeStatusWaiting() to Color.Unspecified
        SubagentState.Completed -> taskLabel(TaskState.Completed)
        SubagentState.Failed -> taskLabel(TaskState.Failed)
        SubagentState.Stopped -> taskLabel(TaskState.Stopped)
        SubagentState.Killed -> CoreStrings.agentTreeStatusKilled() to Color.Unspecified
        SubagentState.Loading -> Strings.commonReading() to Color.Unspecified
        SubagentState.ReadFailed -> Strings.chatReadFailed() to statusTextColor(StatusTone.Error)
        SubagentState.Missing -> Strings.chatNoRecord() to Color.Unspecified
        SubagentState.Unfinished -> Strings.chatUnfinished() to Color.Unspecified
    }
}

@Composable
private fun taskLabel(state: TaskState) = TaskLabels.state(state) to taskStateColor(state)

@Composable
private fun NoSteps(log: ConvSubagent, onRetry: (() -> Unit)?) {
    if (log.state == SubagentState.ReadFailed) {
        PreferenceGroup {
            item {
                ErrorRow(
                    title = Strings.chatSubagentReadFailed(),
                    summary = log.failure,
                    onRetry = onRetry,
                )
            }
        }
    } else {
        FooterHint(summary = noStepsText(log))
    }
}

private fun noStepsText(log: ConvSubagent): String =
    when (log.state) {
        SubagentState.Missing -> Strings.chatSubagentMissing()
        else -> Strings.chatNoStepsYet()
    }

@Composable
private fun SubagentStep(
    index: Int,
    realIndex: Int,
    count: Int,
    item: ChatItem,
    markdownCache: StreamingMarkdownStateCache,
    onOpenSubagent: ((String) -> Unit)?,
    onExpandUser: () -> Unit,
    liveThinking: ((String, ThinkingStep) -> ThinkingStep)?,
    liveItemText: ((Int, ChatItem) -> String)?,
    externalSelectionActive: Boolean,
) {
    if (index == 0) Spacer(Modifier.height(ZetaSpacing.SmPlus))
    when (item) {
        is AnswerItem ->
            AnswerBlock(
                item,
                markdownCache,
                liveText =
                    if (item.streaming && liveItemText != null) {
                        { liveItemText(realIndex, item) }
                    } else null,
                wrapSelection = false,
                externalSelectionActive = externalSelectionActive,
            )
        is ThoughtItem ->
            ThoughtBlock(
                item,
                markdownCache,
                liveText =
                    if (item.streaming && liveItemText != null) {
                        { liveItemText(realIndex, item) }
                    } else null,
                wrapSelection = false,
                externalSelectionActive = externalSelectionActive,
            )
        is WorkItem -> {
            DisableTextSelection {
                val stepLiveThinking = liveThinking?.let { reader ->
                    remember(reader, item.id) { { step: ThinkingStep -> reader(item.id, step) } }
                }
                WorkGroup(
                    item,
                    onOpenSubagent = onOpenSubagent,
                    liveThinking = stepLiveThinking,
                )
            }
        }
        is UserItem -> DisableTextSelection { UserBubble(item, onExpandText = onExpandUser) }
        is NoticeItem -> NoticeRow(item, wrapSelection = false)
    }
    if (index == count - 1) Spacer(Modifier.height(ZetaSpacing.SmPlus))
}
