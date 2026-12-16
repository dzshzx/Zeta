package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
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
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentAvatar
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardTextInset
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.miuix.UnavailablePage
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.tasks.StopTaskRow
import com.dzshzx.zeta.ui.tasks.TaskLabels
import com.dzshzx.zeta.ui.tasks.label
import com.dzshzx.zeta.ui.tasks.stopSummary
import com.dzshzx.zeta.ui.tasks.taskStateColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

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
    val deviceSettings = LocalDeviceSettings.current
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
    var nested by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(conversation.backend, conversation.harness) {
        deviceSettings.ensureModelChoices(conversation.backend, conversation.harness)
    }
    val models = deviceSettings.modelChoices(conversation.backend, conversation.harness)
    val context = LocalContext.current
    val log = whileStarted { conversation.subagentListView(toolUseId) } ?: ConvSubagent(toolUseId)
    // 聊天步骤传调用 ID，执行树传代理 ID。拿到记录后用规范 ID 找回同一行的名字、头像与计时。
    val agentId = log.meta?.agentId?.takeIf { it.isNotBlank() }
    val root = whileStarted {
        conversation.agentTree?.roots?.firstOrNull { it.id == toolUseId || it.id == agentId }
    }
    val task = whileStarted {
        conversation.tasks.list.firstOrNull {
            it.kind == TaskKind.Agent &&
                (it.toolUseId == toolUseId || it.id == toolUseId || it.id == agentId)
        }
    }
    val liveThinkingText =
        remember(conversation, toolUseId) {
            { workId: String, step: ThinkingStep ->
                conversation.liveSubagentThinkingText(toolUseId, workId, step.id, step.text)
            }
        }
    val liveItemText =
        remember(conversation, toolUseId) {
            { index: Int, item: ChatItem ->
                conversation.liveSubagentItemText(toolUseId, index, item)
            }
        }
    val liveBlurVersion = remember(conversation) { { conversation.subagentLiveVersion() } }
    val filePreview = rememberFilePreviewHost(conversation.backend, conversation.key to toolUseId)
    CompositionLocalProvider(
        LocalBackend provides conversation.backend,
        LocalImageContext provides
            remember(conversation, toolUseId) { ImageLoadContext(conversation, toolUseId) },
        LocalToolDetailContext provides
            remember(conversation, toolUseId) { ToolDetailContext(conversation, toolUseId) },
        LocalOpenFileLink provides filePreview::openFileLink,
        LocalFilePreviewHost provides filePreview,
        LocalOpenConversationLink provides
            remember(conversation, conversations, context, onBack) {
                { targetId ->
                    conversations.openConversationLink(
                        backend = conversation.backend,
                        sessionId = targetId,
                        onOpened = onBack,
                        onMissing = { context.showToast(Strings.chatConversationNotFound()) },
                    )
                }
            },
    ) {
        SubagentPage(
            log,
            onBack,
            onOpenSubagent = { nested = it },
            root = root,
            modelName = models::idName,
            onRetry = {
                conversation.clearSubagent(toolUseId)
                conversation.watchSubagent(toolUseId, false)
                conversation.watchSubagent(toolUseId, true)
            },
            task =
                task?.let {
                    SubagentTask(
                        task = it,
                        canStop = conversation.isProcessAlive,
                        onStop = { conversation.stopTask(it.id) },
                    )
                },
            owner =
                onOpenConversation?.let { open ->
                    SubagentOwner(conversation.label()) { open(conversation.openKey) }
                },
            liveThinkingText = liveThinkingText,
            liveItemText = liveItemText,
            liveBlurVersion = liveBlurVersion,
        )
        FilePreviewOverlays(filePreview)
    }
    SubagentOverlay(conversationKey, nested, onBack = { nested = null }, onOpenConversation)
}

/** 从当前对话打开一层子代理。手势返回与顶栏返回共用关闭动作，退出动画期间沿用原来的 ID。 */
@Composable
internal fun SubagentOverlay(
    conversationKey: String,
    agentId: String?,
    onBack: () -> Unit,
    onOpenConversation: ((String) -> Unit)?,
) {
    SlideInPage(agentId, onBack = onBack) {
        SubagentScreen(conversationKey, it, onBack, onOpenConversation)
    }
}

/** 子代理在后台任务清单里的那一项：[canStop] 是对话的进程还在（停得了），[onStop] 停掉它。 */
class SubagentTask(val task: BackgroundTask, val canStop: Boolean, val onStop: () -> Unit)

class SubagentOwner(val label: String, val onOpen: () -> Unit)

/** 子代理的对话记录。指令和后续消息共用聊天气泡，工具步骤默认收起。更多面板里可以查看代理属性、回到所属对话或停止后台任务。 */
@Composable
fun SubagentPage(
    log: ConvSubagent,
    onBack: () -> Unit,
    onOpenSubagent: ((String) -> Unit)? = null,
    task: SubagentTask? = null,
    owner: SubagentOwner? = null,
    modelName: (String) -> String = { it },
    onRetry: (() -> Unit)? = null,
    liveThinkingText: ((String, ThinkingStep) -> String)? = null,
    liveItemText: ((Int, ChatItem) -> String)? = null,
    liveBlurVersion: (() -> Int)? = null,
    root: ChatAgentTreeRoot? = null,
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
    val model = log.modelName.ifBlank { log.meta?.model?.let(modelName).orEmpty() }
    val effort = effortLabel(log.meta?.effort).orEmpty()
    val listState = rememberLazyListState()
    val markdownCache = remember { StreamingMarkdownStateCache() }
    val expandedThinking = remember { ExpandedThinkingTracker() }
    val follow = rememberFollowBottom(listState)
    val items = log.items
    val hasStreamingText =
        remember(items) {
            items.any { (it is AnswerItem && it.streaming) || (it is ThoughtItem && it.streaming) }
        }
    // 有些记录的第一条就是委派指令。优先沿用它的附件，避免同一条指令显示两次。
    val promptInLog =
        (items.firstOrNull() as? UserItem)?.takeIf {
            it.peer == null && it.text == prompt && prompt.isNotBlank()
        }
    DiscardFinishedMarkdownStates(markdownCache, items)
    val subagentInsets = ChatItemInsets(text = CardTextInset, card = CardGroupHorizontalPadding)
    CompositionLocalProvider(LocalChatItemInsets provides subagentInsets) {
        MiuixPage(
            title = title,
            titleContent = {
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = 6.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    AgentAvatar(root?.id ?: log.toolUseId)
                    Text(
                        text = title.singleLine(),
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
                IconActionButton(
                    MiuixSymbolIcons.More,
                    Strings.componentsMore(),
                    onClick = { showDetails = true },
                )
            },
            topBarBottomContent = { SubagentInfoLine(log, root, task?.task, model, effort) },
            listState = listState,
            listModifier = Modifier.followBottom(follow, listState),
            onSelectionChange = follow::onSelectionChange,
            blurExtraKey = {
                subagentBlurExtraKey(
                    hasExpandedThinking = expandedThinking.hasAnyExpanded,
                    hasStreamingText = hasStreamingText,
                    liveBlurVersion = liveBlurVersion,
                )
            },
            dialogs = {
                PageBottomSheet(
                    show = showDetails,
                    title = Strings.chatSubagent(),
                    onDismissRequest = { showDetails = false },
                ) {
                    SubagentSummary(log, root, title, model, effort, task, owner) {
                        showDetails = false
                        confirmStop = true
                    }
                }
                SubagentStopDialog(task, confirmStop) { confirmStop = false }
                val previewHost = LocalFilePreviewHost.current
                if (previewHost != null && !previewHost.hasOverlayOpen) {
                    FilePreviewDialogs(previewHost)
                }
            },
        ) {
            subagentErrorText(log, task)?.let { error ->
                textBlock("error", error, title = Strings.tasksError())
            }
            if (prompt.isNotBlank()) {
                item(key = "prompt") {
                    val message = promptInLog ?: UserItem("prompt", prompt)
                    UserBubble(message, onExpandText = follow::pause)
                }
            }
            subagentStepsContent(
                log = log,
                items = if (promptInLog != null) items.subList(1, items.size) else items,
                indexOffset = if (promptInLog != null) 1 else 0,
                markdownCache = markdownCache,
                onOpenSubagent = onOpenSubagent,
                onRetry = onRetry,
                expandedThinking = expandedThinking,
                liveThinkingText = liveThinkingText,
                liveItemText = liveItemText,
            )
        }
    }
}

internal fun subagentBlurExtraKey(
    hasExpandedThinking: Boolean,
    hasStreamingText: Boolean,
    liveBlurVersion: (() -> Int)?,
): Any? = if (hasExpandedThinking || hasStreamingText) liveBlurVersion?.invoke() else null

internal fun subagentErrorText(log: ConvSubagent, task: SubagentTask?): String? =
    log.error.takeIf { it.isNotEmpty() }
        ?: task?.task?.error?.takeIf { it.isNotEmpty() }
        ?: task?.task?.takeIf { it.state == TaskState.Failed }?.summary?.takeIf { it.isNotEmpty() }

@Composable
private fun SubagentStopDialog(task: SubagentTask?, show: Boolean, onDismiss: () -> Unit) {
    if (task == null) return
    ConfirmDialog(
        show = show,
        title = Strings.tasksStopConfirm(),
        summary = stopSummary(task.task),
        confirmText = Strings.tasksStop(),
        destructive = true,
        onConfirm = {
            onDismiss()
            task.onStop()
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
    onRetry: (() -> Unit)?,
    expandedThinking: ExpandedThinkingTracker,
    liveThinkingText: ((String, ThinkingStep) -> String)?,
    liveItemText: ((Int, ChatItem) -> String)?,
) {
    if (log.skipped > 0) {
        item(key = "skipped") {
            NoticeRow(
                NoticeItem(
                    "skipped",
                    Strings.chatEarlierNotLoaded(log.skipped),
                    error = false,
                ),
            )
        }
    }
    val tail = log.state == SubagentState.Running
    val count = items.size + if (tail) 1 else 0
    if (count == 0 && log.state != SubagentState.Loading) {
        item(key = "empty") { NoSteps(log, onRetry) }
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
            expandedThinking = expandedThinking,
            liveThinkingText = liveThinkingText,
            liveItemText = liveItemText,
        )
    }
    if (tail) {
        item(key = "working") {
            TypingRow(Strings.chatWorking(), inset = LocalChatItemInsets.current.text)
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
    val modelLabel = listOf(model, effort).filter(String::isNotBlank).joinToString(" · ")
    Row(
        Modifier.fillMaxWidth().padding(horizontal = CardTextInset),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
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
    onStop: () -> Unit,
) {
    val entry = task?.task
    val (state, color) = stateLabel(log)
    val description = log.meta?.description?.takeIf { it.isNotBlank() } ?: entry?.description
    GlassSectionCard(insideMargin = PaddingValues(vertical = 4.dp)) {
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
        val uses = log.toolUses.takeIf { it > 0 } ?: entry?.toolUses
        if (uses != null) ValueRow(Strings.chatToolCalls(), Strings.chatTimes(uses))
        owner?.let { ValuePickerRow(Strings.tasksConversation(), it.label, it.onOpen) }
        if (entry?.running == true) StopTaskRow(entry, task.canStop, onStop)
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
        SubagentState.Waiting -> Strings.agentTreeStatusWaiting() to Color.Unspecified
        SubagentState.Completed -> taskLabel(TaskState.Completed)
        SubagentState.Failed -> taskLabel(TaskState.Failed)
        SubagentState.Stopped -> taskLabel(TaskState.Stopped)
        SubagentState.Killed -> Strings.agentTreeStatusKilled() to Color.Unspecified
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
    expandedThinking: ExpandedThinkingTracker,
    liveThinkingText: ((String, ThinkingStep) -> String)?,
    liveItemText: ((Int, ChatItem) -> String)?,
) {
    if (index == 0) Spacer(Modifier.height(10.dp))
    when (item) {
        is AnswerItem ->
            AnswerBlock(
                item,
                markdownCache,
                liveText =
                    if (item.streaming && liveItemText != null) {
                        { liveItemText(realIndex, item) }
                    } else null,
            )
        is ThoughtItem ->
            ThoughtBlock(
                item,
                markdownCache,
                liveText =
                    if (item.streaming && liveItemText != null) {
                        { liveItemText(realIndex, item) }
                    } else null,
            )
        is WorkItem -> {
            val stepLiveText = liveThinkingText?.let { reader ->
                remember(reader, item.id) { { step: ThinkingStep -> reader(item.id, step) } }
            }
            val onThinkingExpanded =
                remember(expandedThinking, item.id) {
                    { stepId: String, open: Boolean ->
                        expandedThinking.setExpanded("${item.id}:$stepId", open)
                    }
                }
            WorkGroup(
                item,
                onOpenSubagent = onOpenSubagent,
                liveThinkingText = stepLiveText,
                onThinkingExpandedChange = onThinkingExpanded,
            )
        }
        is UserItem -> UserBubble(item)
        is NoticeItem -> NoticeRow(item)
    }
    if (index == count - 1) Spacer(Modifier.height(10.dp))
}
