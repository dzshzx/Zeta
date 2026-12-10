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
    // 模型按设备的模型清单说显示名（和设置页一样），清单还没读到时先显示原始 ID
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
    val liveBlurItems =
        remember(conversation, toolUseId) { { conversation.subagent(toolUseId)?.items } }
    CompositionLocalProvider(
        LocalBackend provides conversation.backend,
        LocalImageContext provides
            remember(conversation, toolUseId) { ImageLoadContext(conversation, toolUseId) },
        LocalToolDetailContext provides
            remember(conversation, toolUseId) { ToolDetailContext(conversation, toolUseId) },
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
                // 重新订阅：清空本地旧结果让页面立即回到「正在读取」，再请中枢重读一遍记录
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
            liveBlurItems = liveBlurItems,
        )
    }
    // 它自己又派的子代理：记录在同一个会话的目录里，照样看
    SlideInPage(nested, onBack = { nested = null }) {
        SubagentScreen(conversationKey, it, onBack = { nested = null }, onOpenConversation)
    }
}

/** 子代理在后台任务清单里的那一项：[canStop] 是对话的进程还在（停得了），[onStop] 停掉它。 */
class SubagentTask(val task: BackgroundTask, val canStop: Boolean, val onStop: () -> Unit)

/** 子代理所属的对话：名字，和点了切过去。 */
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
    /** 完整模型 ID 给人看的名字。 */
    modelName: (String) -> String = { it },
    /** 记录读不出来时重读一遍。 */
    onRetry: (() -> Unit)? = null,
    /** 按工作组与思考步骤实时读取未过滤正文，仅在对应思考行展开时订阅。 */
    liveThinkingText: ((String, ThinkingStep) -> String)? = null,
    /** 存在已展开思考行时供页面毛玻璃冻结状态监听的实时条目流。 */
    liveBlurItems: (() -> List<ChatItem>?)? = null,
) {
    var confirmStop by remember { mutableStateOf(false) }
    // 核心的第一份还没推到时，指令先用任务清单里的那份
    val prompt = log.prompt.ifEmpty { task?.task?.command }
    val listState = rememberLazyListState()
    val markdownCache = remember { StreamingMarkdownStateCache() }
    val expandedThinking = remember { ExpandedWorkTracker() }
    // 一开始停在概要上；拉到底以后跟着新步骤走，往上翻就不跟了
    val follow = rememberFollowBottom(listState, following = false)
    // 子代理还在跑时步骤随时变；界面看不见时这一页不跟着重组、测量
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
                if (expandedThinking.hasAnyExpanded) liveBlurItems?.invoke() else null
            },
            dialogs = {
                SubagentStopDialog(task, confirmStop) { confirmStop = false }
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

/** 子代理执行失败时的展示文案：依次取核心推送的 [ConvSubagent.error]、后台任务 error、以及后台任务 failed 时的 summary。 */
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
    expandedThinking: ExpandedWorkTracker,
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
        // 和聊天页一样直接排在底板上：工作组自己是分组卡，再套一层卡片就超过两层了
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

/** 概要：说明、状态、用时、子代理类型、模型、思考强度、工具调用次数、所属对话（知道的才列），运行中最后是停止：步骤在下面一直变长，按钮放在最后会被挤着走，所以放在这组里。 */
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

/**
 * 状态的说法和颜色：核心给的结论（conv.subagent 的 state）换成文案。在跑和结局照后台任务的说法和颜色（[TaskLabels.state]、
 * [taskStateColor]），别的不另上色；协同工作板的成员照看板的说法（工作中、等待、已终止），在干活时用进行中的颜色。 和 Windows 版一样。
 */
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

/** 一步都还没有、又不在跑时：读不出来是出错行（给人看的一句、原因原文和重试，和别处一块内容读不出来时一样），别的是一句说明。 */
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

/** 一步都还没有、又不在跑时的说明（读失败另有出错行）。 */
private fun noStepsText(log: ConvSubagent): String =
    when (log.state) {
        SubagentState.Missing -> Strings.chatSubagentMissing()
        SubagentState.Loading -> Strings.commonReading()
        else -> Strings.chatNoStepsYet()
    }

/** 步骤里的一条（和聊天里的条目一样，缩进由入口的 [LocalChatItemInsets] 统一提供）；头尾和上下的内容留开一点。 */
@Composable
private fun SubagentStep(
    index: Int,
    count: Int,
    item: ChatItem,
    markdownCache: StreamingMarkdownStateCache,
    onOpenSubagent: ((String) -> Unit)?,
    expandedThinking: ExpandedWorkTracker,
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
        // 之后续派给它的消息
        is UserItem -> UserBubble(item)
        is NoticeItem -> NoticeRow(item)
    }
    if (index == count - 1) Spacer(Modifier.height(10.dp))
}
