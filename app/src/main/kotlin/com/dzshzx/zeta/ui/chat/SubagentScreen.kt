package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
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
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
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
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardTextInset
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.tasks.ElapsedRow
import com.dzshzx.zeta.ui.tasks.StopTaskRow
import com.dzshzx.zeta.ui.tasks.TaskLabels
import com.dzshzx.zeta.ui.tasks.label
import com.dzshzx.zeta.ui.tasks.stopSummary
import com.dzshzx.zeta.ui.tasks.taskStateColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.SmallTitle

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
        MiuixPage(title = Strings.chatSubagent(), onBack = onBack) {
            item(key = "gone") {
                PreferenceGroup {
                    item { EmptyRow(Strings.chatChatClosed()) }
                }
            }
        }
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
    val task =
        conversation.tasks.list.firstOrNull {
            it.kind == TaskKind.Agent && (it.toolUseId == toolUseId || it.id == toolUseId)
        }
    LaunchedEffect(conversation.backend, conversation.harness) {
        deviceSettings.ensureModelChoices(conversation.backend, conversation.harness)
    }
    val models = deviceSettings.modelChoices(conversation.backend, conversation.harness)
    val context = LocalContext.current
    val log = whileStarted { conversation.subagentListView(toolUseId) } ?: ConvSubagent(toolUseId)
    val liveThinkingText =
        remember(conversation, toolUseId) {
            { workId: String, step: ThinkingStep ->
                conversation.liveSubagentThinkingText(toolUseId, workId, step.id, step.text)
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
            liveBlurVersion = liveBlurVersion,
        )
        FilePreviewOverlays(filePreview)
    }
    SlideInPage(nested, onBack = { nested = null }) {
        SubagentScreen(conversationKey, it, onBack = { nested = null }, onOpenConversation)
    }
}

/** 子代理在后台任务清单里的那一项：[canStop] 是对话的进程还在（停得了），[onStop] 停掉它。 */
class SubagentTask(val task: BackgroundTask, val canStop: Boolean, val onStop: () -> Unit)

class SubagentOwner(val label: String, val onOpen: () -> Unit)

/**
 * 页面本身：概要、交给它的指令、它的步骤（和聊天里一样的条目），运行中最后一行在动。记录还没读到时，说明、类型和指令由核心先用发起它的 Agent 调用的参数填上（conv.subagent 的
 * meta、prompt）。[task] 是它在后台任务清单里的那一项（用时、停止、出错的原因），[owner] 是所属对话，没有就不列。
 */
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
    liveBlurVersion: (() -> Int)? = null,
) {
    var confirmStop by remember { mutableStateOf(false) }
    val prompt = log.prompt.ifEmpty { task?.task?.command }
    val listState = rememberLazyListState()
    val markdownCache = remember { StreamingMarkdownStateCache() }
    val expandedThinking = remember { ExpandedThinkingTracker() }
    val follow = rememberFollowBottom(listState, following = false)
    val items = whileStarted { log.items }
    DiscardFinishedMarkdownStates(markdownCache, items)
    val subagentInsets = ChatItemInsets(text = CardTextInset, card = CardGroupHorizontalPadding)
    CompositionLocalProvider(LocalChatItemInsets provides subagentInsets) {
        MiuixPage(
            title = Strings.chatSubagent(),
            onBack = onBack,
            listState = listState,
            listModifier = Modifier.followBottom(follow, listState),
            blurExtraKey = {
                if (expandedThinking.hasAnyExpanded) liveBlurVersion?.invoke() else null
            },
            dialogs = {
                SubagentStopDialog(task, confirmStop) { confirmStop = false }
                val previewHost = LocalFilePreviewHost.current
                if (previewHost != null && !previewHost.hasOverlayOpen) {
                    FilePreviewDialogs(previewHost)
                }
            },
        ) {
            item(key = "info") {
                SubagentSummary(log, task, owner, modelName) { confirmStop = true }
            }
            subagentErrorText(log, task)?.let { error ->
                textBlock("error", error, title = Strings.tasksError())
            }
            prompt?.let {
                textBlock(
                    "prompt",
                    it,
                    title = Strings.chatInstructions(),
                    collapsible = true,
                )
            }
            subagentStepsContent(
                log = log,
                items = items,
                markdownCache = markdownCache,
                onOpenSubagent = onOpenSubagent,
                onRetry = onRetry,
                expandedThinking = expandedThinking,
                liveThinkingText = liveThinkingText,
            )
        }
    }
}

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
    markdownCache: StreamingMarkdownStateCache,
    onOpenSubagent: ((String) -> Unit)?,
    onRetry: (() -> Unit)?,
    expandedThinking: ExpandedThinkingTracker,
    liveThinkingText: ((String, ThinkingStep) -> String)?,
) {
    item(key = "steps-title") { SmallTitle(text = Strings.chatSteps()) }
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
    if (count == 0) {
        item(key = "empty") { NoSteps(log, onRetry) }
    }
    itemsIndexed(
        items,
        key = { _, item -> item.id },
        contentType = { _, item -> item::class },
    ) { index, item ->
        SubagentStep(
            index = index,
            count = count,
            item = item,
            markdownCache = markdownCache,
            onOpenSubagent = onOpenSubagent,
            expandedThinking = expandedThinking,
            liveThinkingText = liveThinkingText,
        )
    }
    if (tail) {
        item(key = "working") {
            TypingRow(Strings.chatWorking(), inset = LocalChatItemInsets.current.text)
        }
    }
}

@Composable
private fun SubagentSummary(
    log: ConvSubagent,
    task: SubagentTask?,
    owner: SubagentOwner?,
    modelName: (String) -> String,
    onStop: () -> Unit,
) {
    val meta = log.meta
    val entry = task?.task
    PreferenceGroup {
        item(key = "title") {
            BasicComponent(
                title =
                    meta?.description?.takeIf { it.isNotBlank() }
                        ?: entry?.description?.takeIf { it.isNotBlank() }
                        ?: Strings.chatSubagent(),
            )
        }
        item(key = "state") {
            val (text, color) = stateLabel(log)
            ValueRow(Strings.chatStatus(), text, color = color)
        }
        entry?.let { item(key = "elapsed") { ElapsedRow(it) } }
        (meta?.agentType ?: entry?.agentType)?.let { value ->
            item(key = "type") { ValueRow(Strings.chatSubagentType(), value) }
        }
        (log.modelName.takeIf { it.isNotBlank() } ?: meta?.model?.let(modelName))?.let { value ->
            item(key = "model") { ValueRow(Strings.chatModel(), value) }
        }
        effortLabel(meta?.effort)?.let { value ->
            item(key = "effort") { ValueRow(Strings.chatEffort(), value) }
        }
        if (log.toolUses > 0)
            item(key = "tools") {
                ValueRow(Strings.chatToolCalls(), Strings.chatTimes(log.toolUses))
            }
        owner?.let {
            item(key = "conversation") {
                ValuePickerRow(Strings.tasksConversation(), it.label, it.onOpen)
            }
        }
        if (entry?.running == true) {
            item(key = "stop") { StopTaskRow(entry, task.canStop, onStop) }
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
        SubagentState.Loading -> Strings.commonReading()
        else -> Strings.chatNoStepsYet()
    }

@Composable
private fun SubagentStep(
    index: Int,
    count: Int,
    item: ChatItem,
    markdownCache: StreamingMarkdownStateCache,
    onOpenSubagent: ((String) -> Unit)?,
    expandedThinking: ExpandedThinkingTracker,
    liveThinkingText: ((String, ThinkingStep) -> String)?,
) {
    if (index == 0) Spacer(Modifier.height(10.dp))
    when (item) {
        is AnswerItem -> AnswerBlock(item, markdownCache)
        is ThoughtItem -> ThoughtBlock(item, markdownCache)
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
                expandedByDefault = true,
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
