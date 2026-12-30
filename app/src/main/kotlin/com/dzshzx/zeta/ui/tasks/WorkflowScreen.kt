package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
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
import com.dzshzx.zeta.ui.chat.SubagentOverlay
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WatchWhileStarted
import com.dzshzx.zeta.ui.components.WorkflowBar
import com.dzshzx.zeta.ui.components.WorkflowMarkIcon
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.UnavailablePage
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.textTone
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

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
        UnavailablePage(Strings.workflowTitle(), Strings.chatChatClosed(), onBack)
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
    val watchError = whileStarted { conversation.workflowPageErrorFor(runId) }
    val page = live ?: conversation.workflows.firstOrNull { it.id == runId }?.let(::workflowPageOf)
    if (page == null) {
        UnavailablePage(Strings.workflowTitle(), Strings.workflowGone(), onBack)
        return
    }
    WorkflowPageView(
        page = page,
        onBack = onBack,
        watchError = watchError,
        onRetry = { conversation.watchWorkflow(runId, true) },
        canStop = conversation.isProcessAlive,
        onStop = { conversation.stopTask(runId) },
        onOpenAgent = { openedAgent = it },
    )
    SubagentOverlay(
        conversationKey,
        openedAgent,
        onBack = { openedAgent = null },
        onOpenConversation,
    )
}

internal fun workflowPageOf(run: WorkflowRun): WorkflowPage =
    WorkflowPage(
        run = run,
        groups =
            run.phases.map { phase ->
                WorkflowPageGroup(
                    key = phase.key,
                    title = phase.title,
                    mark = phase.mark,
                    progress = phase.progress,
                    expanded = phase.expanded,
                )
            },
    )

@Composable
internal fun WorkflowPageView(
    page: WorkflowPage,
    onBack: () -> Unit,
    watchError: String? = null,
    onRetry: (() -> Unit)? = null,
    canStop: Boolean = true,
    onStop: () -> Unit = {},
    onOpenAgent: (String) -> Unit = {},
) {
    val run = page.run
    var confirmStop by rememberSaveable { mutableStateOf(false) }
    var toggled by rememberSaveable(run.id) { mutableStateOf(emptyMap<String, Boolean>()) }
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
        watchErrorNoticeItem(
            key = "workflow-watch-error",
            watchError = watchError,
            text = Strings::workflowWatchFailed,
            onRetry = onRetry,
        )
        val loadingAgents = !page.loaded && watchError.isNullOrBlank()
        page.groups.forEach { group ->
            val key = "phase:${group.key}"
            val expanded = toggled[group.key] ?: group.expanded
            item(key = key) {
                WorkflowGroupHeader(
                    group = group,
                    expanded = expanded,
                    onToggle = { toggled = toggled + (group.key to !expanded) },
                )
            }
            if (expanded) workflowAgentItems(key, loadingAgents, group, onOpenAgent)
        }
    }
}

@Composable
private fun WorkflowSummaryCard(run: WorkflowRun) {
    val colors = MiuixTheme.colorScheme
    ZetaCard(
        Modifier.fillMaxWidth()
            .padding(horizontal = CardGroupHorizontalPadding)
            .padding(top = ZetaSpacing.Xs, bottom = ZetaSpacing.Sm),
    ) {
        Column(Modifier.fillMaxWidth().padding(CardRowHorizontalPadding)) {
            Row(Modifier.fillMaxWidth()) {
                Text(
                    text = "${run.ended}/${run.total}",
                    style = MiuixTheme.textStyles.title2.copy(fontFeatureSettings = "tnum"),
                    fontWeight = ZetaFontWeight.Metric,
                    color = colors.onBackground,
                    modifier = Modifier.alignByBaseline(),
                )
                Spacer(Modifier.width(ZetaSpacing.Sm))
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
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.alignByBaseline(),
                )
            }
            Spacer(Modifier.height(ZetaSpacing.SmPlus))
            WorkflowBar(
                run.ended,
                run.failed,
                run.total,
                Modifier.fillMaxWidth(),
                thickness = 5.dp,
            )
            Spacer(Modifier.height(ZetaSpacing.SmPlus))
            WorkflowCost(run)
        }
    }
}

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
        Spacer(Modifier.width(ZetaSpacing.Md))
        Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = group.title,
                style = MiuixTheme.textStyles.body1,
                fontWeight = ZetaFontWeight.SectionTitle,
                color = if (pending) colors.onSurfaceVariantSummary else colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false).semantics { heading() },
            )
            Spacer(Modifier.width(ZetaSpacing.Sm))
            Text(
                text =
                    listOf(group.progress, group.elapsed)
                        .filter { it.isNotEmpty() }
                        .joinToString(" · "),
                style = MiuixTheme.textStyles.body2.copy(fontFeatureSettings = "tnum"),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (foldable) Chevron(expanded)
    }
}

private fun LazyListScope.workflowAgentItems(
    key: String,
    loading: Boolean,
    group: WorkflowPageGroup,
    onOpenAgent: (String) -> Unit,
) {
    cardListGroup(key = "$key:agents") {
        if (group.agents.isEmpty()) {
            if (loading) item(key = "loading") { LoadingRow(Strings.workflowLoading()) }
            return@cardListGroup
        }
        items(
            group.agents,
            key = { index, agent -> agent.id.ifEmpty { "queued:$index" } },
            contentType = { _, _ -> "workflow_agent" },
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

@Composable
private fun WorkflowAgentRow(agent: WorkflowAgent, onOpen: (() -> Unit)?) {
    val colors = MiuixTheme.colorScheme
    val pending = agent.mark == WorkflowMark.Pending
    val labelStyle = MiuixTheme.textStyles.body1.copy(lineHeightStyle = EditorialLineHeightStyle)
    BoardMemberRow(
        onOpen,
        leading = {
            WorkflowMarkIcon(
                agent.mark,
                modifier =
                    if (!pending && agent.status.isNotBlank()) {
                        Modifier.semantics { contentDescription = agent.status }
                    } else {
                        Modifier
                    },
            )
        },
        status =
            if (pending && agent.status.isNotBlank()) {
                {
                    Text(
                        text = agent.status,
                        style = MiuixTheme.textStyles.body2,
                        color = statusTextColor(agent.mark.textTone),
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            } else null,
        firstLineStyle = labelStyle,
        supporting =
            if (agent.detail.isNotEmpty() || agent.meta.isNotEmpty()) {
                {
                    Column {
                        if (agent.detail.isNotEmpty()) {
                            Text(
                                text = agent.detail,
                                style = MiuixTheme.textStyles.body2,
                                color = colors.onSurfaceVariantSummary,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (agent.meta.isNotEmpty()) {
                            Text(
                                text = agent.meta,
                                style =
                                    MiuixTheme.textStyles.footnote1.copy(
                                        fontFeatureSettings = "tnum",
                                    ),
                                color = colors.onSurfaceVariantSummary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            } else {
                null
            },
    ) {
        Text(
            text = agent.label,
            style = labelStyle,
            fontWeight = ZetaFontWeight.ItemTitle,
            color = if (onOpen == null) colors.onSurfaceVariantSummary else colors.onBackground,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
