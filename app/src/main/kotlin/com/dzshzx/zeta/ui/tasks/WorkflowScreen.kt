package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.WorkflowAgent
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.core.conv.WorkflowPage
import com.dzshzx.zeta.core.conv.WorkflowPageGroup
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.WorkflowBar
import com.dzshzx.zeta.ui.components.WorkflowMarkIcon
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.textTone
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 一次工作流（Claude Code 的 Workflow）的页面：总进度、各阶段和每个子代理。打开时订阅 [runId] 的进展，点子代理进它的查看页。 */
@Composable
fun WorkflowScreen(
    conversationKey: String,
    runId: String,
    onBack: () -> Unit,
    onOpenConversation: ((String) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    if (conversation == null) {
        WorkflowNotice(onBack) { EmptyRow(Strings.chatChatClosed()) }
        return
    }
    var openedAgent by rememberSaveable(conversationKey, runId) { mutableStateOf<String?>(null) }
    WatchWhileStarted(
        conversation,
        runId,
        onStart = { conversation.watchWorkflow(runId, true) },
        onStop = { conversation.watchWorkflow(runId, false) },
    )
    DisposableEffect(conversation, runId) { onDispose { conversation.clearWorkflowPage() } }

    val live = whileStarted { conversation.workflowPage }?.takeIf { it.run.id == runId }
    // 整页还没到时先照对话里的进度画，到了再补上每个子代理
    val page = live ?: conversation.workflows.firstOrNull { it.id == runId }?.let(::workflowPageOf)
    if (page == null) {
        WorkflowNotice(onBack) { EmptyRow(Strings.workflowGone()) }
        return
    }
    WorkflowPageView(
        page = page,
        onBack = onBack,
        canStop = conversation.isProcessAlive,
        onStop = { conversation.stopTask(runId) },
        onOpenAgent = { openedAgent = it },
    )
    SlideInPage(openedAgent, onBack = { openedAgent = null }) { agentId ->
        SubagentScreen(
            conversationKey = conversationKey,
            toolUseId = agentId,
            onBack = { openedAgent = null },
            onOpenConversation = onOpenConversation,
        )
    }
}

@Composable
private fun WorkflowNotice(onBack: () -> Unit, row: @Composable () -> Unit) {
    MiuixPage(title = Strings.workflowTitle(), onBack = onBack) {
        item(key = "notice") { PreferenceGroup { item { row() } } }
    }
}

/** 只有进度、还没有子代理明细时的页面。 */
internal fun workflowPageOf(run: WorkflowRun): WorkflowPage =
    WorkflowPage(
        run = run,
        groups =
            run.phases.mapIndexed { index, phase ->
                WorkflowPageGroup(
                    title = phase.title,
                    mark = phase.mark,
                    progress = phase.progress,
                    expanded = index == run.current,
                )
            },
    )

/** 无状态可测试的工作流页。 */
@Composable
internal fun WorkflowPageView(
    page: WorkflowPage,
    onBack: () -> Unit,
    canStop: Boolean = true,
    onStop: () -> Unit = {},
    onOpenAgent: (String) -> Unit = {},
) {
    val run = page.run
    var confirmStop by rememberSaveable { mutableStateOf(false) }
    // 用户点过的阶段照用户的，没点过的照中枢给的：阶段做完时自己收起，轮到下一个时展开
    var toggled by rememberSaveable { mutableStateOf(emptyMap<String, Boolean>()) }
    MiuixPage(
        title = run.title.ifBlank { Strings.workflowTitle() },
        subtitle = run.name,
        onBack = onBack,
        actions = {
            if (run.running && canStop) {
                IconActionButton(
                    icon = ZetaIcons.Stop,
                    contentDescription =
                        if (run.stopping) Strings.tasksStoppingEllipsis() else Strings.tasksStop(),
                    enabled = !run.stopping,
                    onClick = { confirmStop = true },
                )
            }
        },
        dialogs = {
            ConfirmDialog(
                show = confirmStop && run.running,
                title = Strings.workflowStopConfirm(),
                summary = Strings.workflowStopNote(),
                confirmText = Strings.tasksStop(),
                destructive = true,
                onConfirm = {
                    confirmStop = false
                    onStop()
                },
                onDismissRequest = { confirmStop = false },
            )
        },
    ) {
        item(key = "summary") { WorkflowSummaryCard(run) }
        page.groups.forEachIndexed { index, group ->
            val key = "phase:$index:${group.title}"
            val expanded = toggled[group.title] ?: group.expanded
            item(key = key) {
                WorkflowGroupHeader(
                    group = group,
                    expanded = expanded,
                    onToggle = { toggled = toggled + (group.title to !expanded) },
                )
            }
            if (expanded) workflowAgentItems(key, page.loaded, group, onOpenAgent)
        }
    }
}

/** 总进度：「7/10 已结束」，右边几个在跑、几个失败，下面进度条、用时和用量。 */
@Composable
private fun WorkflowSummaryCard(run: WorkflowRun) {
    val colors = MiuixTheme.colorScheme
    Card(
        Modifier.fillMaxWidth()
            .padding(horizontal = CardGroupHorizontalPadding)
            .padding(top = 4.dp, bottom = 8.dp),
    ) {
        Column(Modifier.fillMaxWidth().padding(CardRowHorizontalPadding)) {
            Row(Modifier.fillMaxWidth()) {
                Text(
                    text = "${run.ended}/${run.total}",
                    style = MiuixTheme.textStyles.title2.copy(fontFeatureSettings = "tnum"),
                    fontWeight = FontWeight.Bold,
                    color = colors.onBackground,
                    modifier = Modifier.alignByBaseline(),
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    text = Strings.workflowEnded(),
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onBackground,
                    modifier = Modifier.weight(1f).alignByBaseline(),
                )
                val bad = statusTextColor(StatusTone.Error)
                Text(
                    text =
                        buildAnnotatedString {
                            append(run.summary)
                            if (run.summary.isNotEmpty() && run.failures.isNotEmpty()) append(" · ")
                            withStyle(SpanStyle(color = bad)) { append(run.failures) }
                        },
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onBackground,
                    maxLines = 1,
                    modifier = Modifier.alignByBaseline(),
                )
            }
            Spacer(Modifier.height(10.dp))
            WorkflowBar(
                run.ended,
                run.failed,
                run.total,
                Modifier.fillMaxWidth(),
                thickness = 5.dp,
            )
            Spacer(Modifier.height(10.dp))
            WorkflowCost(run)
        }
    }
}

/** 「用时 3 分 46 秒 · 共 715K Token」；还在跑时每秒走字，只重组这一行。 */
@Composable
private fun WorkflowCost(run: WorkflowRun) {
    val elapsed =
        run.startedAt
            .takeIf { it > 0 }
            ?.let {
                val end = if (run.endedAt > 0) run.endedAt else rememberNow()
                Strings.tasksSummaryTook(formatElapsed(end - it))
            }
    Text(
        text = listOfNotNull(elapsed, run.tokens.ifEmpty { null }).joinToString(" · "),
        style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}

/** 一个阶段的标题行：状态图标、名字、进度和用时。有子代理的能展开。 */
@Composable
private fun WorkflowGroupHeader(
    group: WorkflowPageGroup,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val pending = group.mark == WorkflowMark.Pending
    val foldable = !pending || group.agents.isNotEmpty()
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 44.dp)
                .then(
                    if (foldable) {
                        Modifier.clickable(
                            role = Role.Button,
                            onClickLabel =
                                if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                            onClick = onToggle,
                        )
                    } else {
                        Modifier.semantics(mergeDescendants = true) {}
                    },
                )
                .padding(horizontal = CardGroupHorizontalPadding + CardRowHorizontalPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        WorkflowMarkIcon(group.mark)
        Spacer(Modifier.width(12.dp))
        Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = group.title,
                style = MiuixTheme.textStyles.body1,
                fontWeight = FontWeight.SemiBold,
                color = if (pending) colors.onSurfaceVariantSummary else colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                text =
                    listOf(group.progress, group.elapsed)
                        .filter { it.isNotEmpty() }
                        .joinToString(" · "),
                style = MiuixTheme.textStyles.body2.copy(fontFeatureSettings = "tnum"),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                softWrap = false,
            )
        }
        if (foldable) Chevron(expanded)
    }
}

private fun LazyListScope.workflowAgentItems(
    key: String,
    loaded: Boolean,
    group: WorkflowPageGroup,
    onOpenAgent: (String) -> Unit,
) {
    cardListGroup(key = "$key:agents") {
        if (group.agents.isEmpty()) {
            if (!loaded) item(key = "loading") { LoadingRow(Strings.workflowLoading()) }
            return@cardListGroup
        }
        items(
            group.agents,
            key = { index, agent -> agent.id.ifEmpty { "queued:$index" } },
        ) { index, agent ->
            if (index > 0) {
                HorizontalDivider(
                    Modifier.padding(start = AgentTextStart, end = CardRowHorizontalPadding),
                )
            }
            WorkflowAgentRow(
                agent,
                onOpen = agent.id.takeIf { it.isNotEmpty() }?.let { id -> { onOpenAgent(id) } },
            )
        }
    }
}

private val AgentTextStart = CardRowHorizontalPadding + 16.dp + 12.dp

/** 一个子代理：状态图标、它的标签、正在做的或结果、模型用时用量，行尾是状态词。还没开始的点不开。 */
@Composable
private fun WorkflowAgentRow(agent: WorkflowAgent, onOpen: (() -> Unit)?) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .then(
                    if (onOpen != null) Modifier.clickable(role = Role.Button, onClick = onOpen)
                    else Modifier.semantics(mergeDescendants = true) {},
                )
                .padding(horizontal = CardRowHorizontalPadding, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.align(Alignment.Top).height(22.dp), contentAlignment = Alignment.Center) {
            WorkflowMarkIcon(agent.mark)
        }
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(
                text = agent.label,
                style = MiuixTheme.textStyles.body1,
                color = if (onOpen == null) colors.onSurfaceVariantSummary else colors.onBackground,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (agent.detail.isNotEmpty()) {
                Text(
                    text = agent.detail,
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onBackground,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (agent.meta.isNotEmpty()) {
                Text(
                    text = agent.meta,
                    style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        Text(
            text = agent.status,
            style = MiuixTheme.textStyles.body2,
            color = statusTextColor(agent.mark.textTone),
            maxLines = 1,
            softWrap = false,
        )
        // 点不开的也留出箭头的位置，各行状态词对齐
        if (onOpen != null) RowArrow() else Spacer(Modifier.width(18.dp))
    }
}
