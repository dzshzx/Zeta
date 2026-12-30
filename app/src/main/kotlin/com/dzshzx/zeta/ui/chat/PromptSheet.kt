package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.EnterExitState
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PeerHoldRequest
import com.dzshzx.zeta.core.PermissionOption
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionAnswer
import com.dzshzx.zeta.core.QuestionDrafts
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.delegatedWorktreeTarget
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AgentAvatar
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.disabledOnTonalFill
import com.dzshzx.zeta.ui.components.foldEnter
import com.dzshzx.zeta.ui.components.foldExit
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripStatusLines
import com.dzshzx.zeta.ui.components.miuix.DialogOptionExtras
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.disabledButton
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * CLI 等用户回应时从底部弹出，和终端版的几个对话框一一对应（选项和交回去的应答见 core/Prompts.kt）： 工具确认、计划审批、AskUserQuestion，以及 MCP
 * 服务器的表单（[ElicitationSheet]）。一次只弹一个，答完弹下一个。提供 [onMinimize] 时支持点右上角向下钮、暗幕或返回键收起到聊天底栏以便翻看对话，
 * 且保留已填写草稿，绝不替用户拒绝或跳过。要放在 Miuix 的 Scaffold 里（聊天页的内容里），对话框才显示得出来。
 */
@Composable
fun PromptSheet(
    prompt: UserPrompt?,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    onElicit: ElicitAnswer,
    harness: String = Harnesses.DEFAULT,
    minimized: Boolean = false,
    onMinimize: (() -> Unit)? = null,
    onReplyPeerHold: (PeerHoldRequest, PermissionReply) -> Unit = { _, _ -> },
    questionDrafts: QuestionDrafts? = null,
    queueIndex: Int = 0,
    queueCount: Int = 1,
) {
    val current = rememberRetained(prompt) ?: return
    val visible = prompt != null && prompt.requestId == current.requestId && !minimized
    // 队列连续切换 requestId 时武装 250ms（0x 下保底 150ms）防误点窗口，期间仅禁用允许主操作（P2-04）。
    val switchGuardActive =
        rememberApprovalSwitchGuard(activeRequestId = prompt?.requestId, active = visible)
    val allowEnabled = !switchGuardActive
    when (current) {
        is ElicitationRequest ->
            ElicitationSheet(
                visible = visible,
                request = current,
                onElicit = onElicit,
                onMinimize = onMinimize,
                allowEnabled = allowEnabled,
                queueIndex = queueIndex,
                queueCount = queueCount,
            )
        is PeerHoldRequest ->
            PeerHoldSheet(
                visible = visible,
                request = current,
                onReply = onReplyPeerHold,
                onMinimize = onMinimize,
                allowEnabled = allowEnabled,
                queueIndex = queueIndex,
                queueCount = queueCount,
            )
        is PermissionRequest ->
            when {
                current.questions.isNotEmpty() ->
                    QuestionSheet(
                        visible = visible,
                        request = current,
                        onReply = onReply,
                        harness = harness,
                        onMinimize = onMinimize,
                        drafts = questionDrafts,
                        allowEnabled = allowEnabled,
                        queueIndex = queueIndex,
                        queueCount = queueCount,
                    )
                current.isPlan ->
                    PlanSheet(
                        visible = visible,
                        request = current,
                        onReply = onReply,
                        onMinimize = onMinimize,
                        allowEnabled = allowEnabled,
                        queueIndex = queueIndex,
                        queueCount = queueCount,
                    )
                else ->
                    ToolSheet(
                        visible = visible,
                        request = current,
                        onReply = onReply,
                        agent = current.agentLabelSaid(),
                        harness = harness,
                        onMinimize = onMinimize,
                        allowEnabled = allowEnabled,
                        queueIndex = queueIndex,
                        queueCount = queueCount,
                    )
            }
    }
}

@Composable
internal fun <T : UserPrompt> PromptCardSheet(
    visible: Boolean,
    prompt: T,
    onMinimize: (() -> Unit)?,
    queueIndex: Int = 0,
    queueCount: Int = 1,
    bottomBar: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.(T) -> Unit,
) {
    val headerBottom: (@Composable () -> Unit)? =
        if (queueCount > 1) {
            { PromptQueueBadge(queueIndex = queueIndex, queueCount = queueCount) }
        } else {
            null
        }
    PageBottomSheet(
        show = visible,
        onDismissRequest = onMinimize ?: {},
        title = pendingPromptTitle(prompt),
        endAction = onMinimize?.let { { PromptMinimizeAction(it) } },
        headerBottomContent = headerBottom,
        allowDismiss = onMinimize != null,
        showDragHandle = false,
        liveTitle = true,
        bottomBar = bottomBar,
    ) {
        AnimatedContent(
            targetState = prompt,
            contentKey = { it.requestId },
            transitionSpec = {
                (fadeIn(ZetaMotion.effectsTweenFast()) togetherWith
                        fadeOut(ZetaMotion.effectsTweenFast()))
                    .using(SizeTransform(clip = false))
            },
            label = "prompt-switch",
        ) { target ->
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Md),
            ) {
                if (target.isDelegated) {
                    DelegatedPromptScopeNotice(target)
                }
                content(target)
            }
        }
    }
}

@Composable
internal fun DelegatedPromptScopeNotice(prompt: UserPrompt) {
    val badge =
        if (prompt.isDelegatedWrite) Strings.promptDelegatedWriteBadge()
        else Strings.promptDelegatedReadOnlyBadge()
    val target =
        delegatedWorktreeTarget(
            branch = prompt.delegatedWorktreeBranch,
            path = prompt.delegatedWorktreePath,
        )
    val summary = target.takeIf { it.isNotEmpty() }?.let { Strings.promptDelegatedWorktree(it) }
    NoticeBlock(
        text = badge,
        tone = if (prompt.isDelegatedWrite) StatusTone.Warning else StatusTone.Neutral,
        summary = summary,
        permission = prompt.isDelegatedWrite,
    )
}

@Composable
private fun PromptQueueBadge(queueIndex: Int, queueCount: Int) {
    val colors = MiuixTheme.colorScheme
    val accent = statusColor(StatusTone.AwaitingUser)
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.Start,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier =
                Modifier.clip(CircleShape)
                    .background(colors.tintFill(accent, if (colors.isDark) 0.18f else 0.12f))
                    .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xs),
        ) {
            Text(
                text = Strings.promptQueueBadge(queueIndex + 1, queueCount),
                style = MiuixTheme.textStyles.footnote1,
                fontWeight = ZetaFontWeight.Label,
                color = statusTextColor(StatusTone.AwaitingUser),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

private val PromptMinimizeSize = ZetaControlSize.Md

@Composable
private fun PromptMinimizeAction(onMinimize: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            Modifier.size(PromptMinimizeSize)
                .clip(CircleShape)
                .background(colors.tonalFill, CircleShape)
                .clickable(role = Role.Button, onClick = onMinimize),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = ZetaIcons.ChevronDown,
            contentDescription = Strings.promptMinimize(),
            modifier = Modifier.size(ZetaIconSize.Lg),
            tint = colors.onSurfaceVariantActions,
        )
    }
}

@Composable
fun PendingPromptBar(
    prompt: UserPrompt,
    onExpand: () -> Unit,
    modifier: Modifier = Modifier,
    queueIndex: Int = 0,
    queueCount: Int = 1,
    guardActive: Boolean = false,
    onQuickDeny: (() -> Unit)? = null,
    onQuickAllow: (() -> Unit)? = null,
) {
    val highRisk = remember(prompt) { detectHighRiskPrompt(prompt) }
    val tone = if (highRisk != null) StatusTone.Error else StatusTone.AwaitingUser
    val baseStatus =
        if (prompt is PermissionRequest && prompt.asyncQuestion)
            Strings.composerPendingQuestions(prompt.questions.size)
        else pendingPromptTitle(prompt)
    val statusText =
        if (queueCount > 1) "$baseStatus · ${Strings.promptQueueBadge(queueIndex + 1, queueCount)}"
        else baseStatus
    ChatStrip(
        modifier = modifier,
        onClick = onExpand,
        onClickLabel = Strings.promptExpand(),
        headerModifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
    ) {
        ChatStripStatusLines(
            tone = tone,
            status = statusText,
            detail = AnnotatedString(pendingPromptDetail(prompt)),
            modifier = Modifier.weight(1f).padding(vertical = ZetaSpacing.Xs),
            breathing = true,
        )
        AnimatedContent(
            targetState = onQuickDeny != null && onQuickAllow != null,
            transitionSpec = {
                (fadeIn(ZetaMotion.EffectsFast) togetherWith fadeOut(ZetaMotion.EffectsFast)).using(
                    SizeTransform(clip = false),
                )
            },
            label = "pending-prompt-actions",
        ) { showQuickActions ->
            if (showQuickActions && onQuickDeny != null && onQuickAllow != null) {
                // 严格遵循左拒右允（T-11）：拒绝在左且永远立即可点，允许在右并受切项防误点守卫保护。
                Row(
                    horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PinnedApprovalActionPill(
                        label = Strings.composerDeny(),
                        role = ButtonRole.Normal,
                        enabled = true,
                        onClick = onQuickDeny,
                    )
                    PinnedApprovalActionPill(
                        label = Strings.composerAllow(),
                        role = if (highRisk != null) ButtonRole.Destructive else ButtonRole.Primary,
                        enabled = !guardActive,
                        onClick = onQuickAllow,
                    )
                }
            } else {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(
                        imageVector = ZetaIcons.ChevronUp,
                        contentDescription = null,
                        modifier = Modifier.size(ZetaIconSize.Lg),
                        tint = MiuixTheme.colorScheme.onSurfaceVariantActions,
                    )
                    Spacer(Modifier.width(IconButtonSize.Small.inset))
                }
            }
        }
    }
}

@Composable
private fun PinnedApprovalActionPill(
    label: String,
    role: ButtonRole,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val bg =
        when {
            !enabled -> colors.tonalFill
            role == ButtonRole.Primary -> colors.primary
            role == ButtonRole.Destructive ->
                colors.tintFill(statusColor(StatusTone.Error), if (colors.isDark) 0.24f else 0.14f)
            else -> colors.tonalFill
        }
    val fg =
        when {
            !enabled -> colors.disabledOnTonalFill
            role == ButtonRole.Primary -> colors.onPrimary
            role == ButtonRole.Destructive -> statusTextColor(StatusTone.Error)
            else -> colors.onSurface
        }
    Box(
        modifier =
            Modifier.heightIn(min = ZetaControlSize.Sm)
                .clip(CircleShape)
                .background(bg, CircleShape)
                .then(
                    if (enabled) Modifier.clickable(role = Role.Button, onClick = onClick)
                    else Modifier.disabledButton(active = false),
                )
                .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xs),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.Selected,
            color = fg,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

private fun pendingPromptTitle(prompt: UserPrompt): String =
    when (prompt) {
        is ElicitationRequest ->
            if (prompt.url != null) Strings.chatElicitUrl(prompt.server)
            else Strings.chatElicitForm(prompt.server)
        is PeerHoldRequest -> Strings.promptPeerHoldTitle()
        is PermissionRequest ->
            when {
                prompt.questions.isNotEmpty() -> Strings.composerQuestionTitle()
                prompt.isPlan -> Strings.composerPlanTitle()
                else -> Strings.composerAllowTitle()
            }
    }

private fun pendingPromptDetail(prompt: UserPrompt): String =
    when (prompt) {
        is ElicitationRequest -> prompt.message.ifBlank { Strings.promptMinimizedHint() }
        is PeerHoldRequest ->
            prompt.peerPreview.ifBlank { Strings.chatFromSession(prompt.peerFrom) }
        is PermissionRequest ->
            when {
                prompt.questions.isNotEmpty() ->
                    prompt.questions.first().question.ifBlank { Strings.promptMinimizedHint() }
                prompt.isPlan -> Strings.promptMinimizedHint()
                else -> prompt.titleSaid().ifBlank { Strings.promptMinimizedHint() }
            }
    }

@Composable
private fun PeerHoldSheet(
    visible: Boolean,
    request: PeerHoldRequest,
    onReply: (PeerHoldRequest, PermissionReply) -> Unit,
    onMinimize: (() -> Unit)? = null,
    allowEnabled: Boolean = true,
    queueIndex: Int = 0,
    queueCount: Int = 1,
) {
    var always by remember(request.requestId) { mutableStateOf(false) }
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        queueIndex = queueIndex,
        queueCount = queueCount,
        bottomBar = {
            val actions = buildList {
                add(
                    ButtonBarAction(
                        Strings.promptPeerHoldDrop(),
                        onClick = { onReply(request, PermissionReply.Deny("")) },
                    ),
                )
                if (request.peerCanDeliver) {
                    add(
                        ButtonBarAction(
                            Strings.promptPeerHoldDeliver(),
                            enabled = allowEnabled,
                            role = ButtonRole.Primary,
                            onClick = {
                                val r =
                                    if (always && request.peerCanAlways) PermissionReply.AllowAlways
                                    else PermissionReply.Allow
                                onReply(request, r)
                            },
                        ),
                    )
                }
            }
            ButtonBar(*actions.toTypedArray())
        },
    ) { target ->
        val targetSummary =
            listOfNotNull(
                    peerSenderTitle(target.peerFrom, target.peerHarness),
                    Strings.promptPeerHoldCause(target.peerCause),
                    Strings.promptPeerHoldTruncated().takeIf { target.peerTruncated },
                )
                .joinToString("\n")
        val interactive = target.requestId == request.requestId
        DialogSummaryText(targetSummary)
        if (target.peerPreview.isNotBlank()) MonoBlock(target.peerPreview)
        if (target.peerCanAlways) {
            SheetSectionCard {
                DialogOptionRow(
                    title = Strings.promptPeerHoldAlways(),
                    checked = interactive && always,
                    onCheckedChange = { if (interactive) always = it },
                    kind = DialogOptionKind.Checkbox,
                )
            }
        }
    }
}

private fun denyHintFor(harness: String): String =
    Strings.composerDenyHint(Harnesses.shortTitle(harness))

private fun denyAndTellFor(harness: String): String =
    Strings.composerDenyAndTell(Harnesses.shortTitle(harness))

private fun questionClarifyFor(harness: String): String =
    Strings.composerQuestionClarify(Harnesses.shortTitle(harness))

private val PlanBlockMaxHeight = 260.dp

@Composable
private fun ToolSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    agent: String?,
    harness: String = Harnesses.DEFAULT,
    onMinimize: (() -> Unit)? = null,
    allowEnabled: Boolean = true,
    queueIndex: Int = 0,
    queueCount: Int = 1,
) {
    val detailData = rememberPromptDetailData(request, load = visible)
    val detail = detailData?.text.orEmpty()
    val highRisk = remember(request, detail) { detectHighRiskPrompt(request, detail) }
    val dynamicOptions = request.options
    val orderedInlineOptions =
        remember(dynamicOptions) { orderInlineApprovalOptions(dynamicOptions) }
    val useInlineOptionBar =
        dynamicOptions.isNotEmpty() &&
            dynamicOptions.size <= 2 &&
            dynamicOptions.all { it.description.isBlank() }
    var remember by remember(request.requestId) { mutableStateOf(false) }
    var feedback by remember(request.requestId) { mutableStateOf("") }
    val bottomBar: (@Composable () -> Unit)? =
        when {
            useInlineOptionBar -> ({
                    ButtonBar(
                        *orderedInlineOptions
                            .map { opt ->
                                val allowSide = isAllowApprovalOption(opt)
                                val baseRole = permissionOptionRole(opt, orderedInlineOptions)
                                val role =
                                    if (highRisk != null) {
                                        if (allowSide) ButtonRole.Destructive else ButtonRole.Normal
                                    } else {
                                        baseRole
                                    }
                                ButtonBarAction(
                                    text = opt.name,
                                    enabled = !allowSide || allowEnabled,
                                    role = role,
                                    onClick = {
                                        onReply(request, dynamicOptionReply(opt, feedback))
                                    },
                                )
                            }
                            .toTypedArray(),
                    )
                })
            dynamicOptions.isNotEmpty() -> null
            else -> ({
                    ButtonBar(
                        ButtonBarAction(
                            if (feedback.isBlank()) Strings.composerDeny()
                            else denyAndTellFor(harness),
                            onClick = { onReply(request, PermissionReply.Deny(feedback)) },
                        ),
                        ButtonBarAction(
                            Strings.composerAllow(),
                            enabled = allowEnabled,
                            role =
                                if (highRisk != null) ButtonRole.Destructive
                                else ButtonRole.Primary,
                            onClick = {
                                onReply(
                                    request,
                                    if (remember) PermissionReply.AllowAlways
                                    else PermissionReply.Allow,
                                )
                            },
                        ),
                    )
                })
        }
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        queueIndex = queueIndex,
        queueCount = queueCount,
        bottomBar = bottomBar,
    ) { target ->
        val interactive = target.requestId == request.requestId
        val targetDetailData =
            if (interactive) detailData else rememberPromptDetailData(target, load = false)
        val targetDetail = targetDetailData?.text.orEmpty()
        val targetDiff =
            remember(target, targetDetailData) { extractPromptDiff(target, targetDetailData?.diff) }
        val targetHighRisk =
            remember(target, targetDetail) { detectHighRiskPrompt(target, targetDetail) }
        val targetAgent = if (interactive) agent else target.agentLabelSaid()
        val targetSummary =
            if (targetDiff != null) target.titleSaid().trim().ifEmpty { null }
            else deduplicateToolSummary(target.titleSaid(), targetDetail)
        val targetLocations =
            remember(target.locations) {
                target.locations.joinToString("\n", transform = ::formatToolLocation)
            }
        val targetOptions = target.options
        val targetInlineOptions =
            targetOptions.isNotEmpty() &&
                targetOptions.size <= 2 &&
                targetOptions.all { it.description.isBlank() }
        val targetHasReject = targetOptions.any { it.isReject }
        val targetAlways = target.suggestionLinesSaid()
        if (targetHighRisk != null) {
            NoticeBlock(
                text = Strings.promptHighRiskWarning(targetHighRisk),
                tone = StatusTone.Error,
                permission = true,
            )
        }
        if (targetAgent != null) {
            PromptSourceAgentRow(
                agentId = target.agentId.ifBlank { targetAgent },
                label = targetAgent,
            )
        }
        if (targetSummary != null) DialogSummaryText(targetSummary)
        if (targetLocations.isNotEmpty()) MonoBlock(targetLocations)
        if (targetDiff != null) {
            DiffPreviewEmbed(diff = targetDiff, maxLines = 24)
        } else if (targetDetail.isNotBlank()) {
            MonoBlock(targetDetail)
        }
        target.reason?.takeIf { it.isNotBlank() }?.let { DialogSummaryText(it) }
        if (targetOptions.isNotEmpty()) {
            if (!targetInlineOptions) {
                PermissionOptionsCard(
                    options = targetOptions,
                    allowEnabled = interactive && allowEnabled,
                    onSelect = { opt ->
                        if (interactive) onReply(target, dynamicOptionReply(opt, feedback))
                    },
                )
            }
            if (targetHasReject && interactive) {
                SheetTextField(feedback, { feedback = it }, denyHintFor(harness))
            }
        } else {
            if (targetAlways.isNotEmpty()) {
                SheetSectionCard {
                    DialogOptionRow(
                        title = Strings.composerDontAskAgain(),
                        summary = targetAlways.joinToString("\n"),
                        checked = interactive && remember,
                        onCheckedChange = { if (interactive) remember = it },
                        kind = DialogOptionKind.Checkbox,
                    )
                }
            }
            if (interactive) {
                SheetTextField(feedback, { feedback = it }, denyHintFor(harness))
            }
        }
    }
}

@Composable
private fun PromptSourceAgentRow(agentId: String, label: String) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        AgentAvatar(agentId, size = ZetaIconSize.Xl)
        Text(
            text = Strings.composerFromSubagent(label),
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.Label,
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

internal fun dynamicOptionReply(
    option: PermissionOption,
    feedback: String,
): PermissionReply =
    if (option.isReject && feedback.isNotBlank()) {
        PermissionReply.Deny(feedback.trim(), option.optionId)
    } else {
        PermissionReply.SelectOption(option.optionId)
    }

private fun permissionOptionRole(
    option: PermissionOption,
    options: List<PermissionOption>,
): ButtonRole =
    when {
        option.isReject -> ButtonRole.Destructive
        option.isAllow && !option.isAlways -> ButtonRole.Primary
        option.isAlways && options.none { it.isAllow && !it.isAlways } -> ButtonRole.Primary
        !option.isReject &&
            options.none { it.isAllow } &&
            option == options.firstOrNull { !it.isReject } -> ButtonRole.Primary
        else -> ButtonRole.Normal
    }

@Composable
private fun PermissionOptionsCard(
    options: List<PermissionOption>,
    allowEnabled: Boolean = true,
    onSelect: (PermissionOption) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    SheetSectionCard {
        options.forEachIndexed { index, opt ->
            if (index > 0) {
                PanelRowDivider(startIndent = ZetaSpacing.Lg, endIndent = ZetaSpacing.Lg)
            }
            val tone =
                when {
                    opt.isReject -> StatusTone.Error
                    opt.isAllow -> StatusTone.Running
                    else -> null
                }
            val rowBg =
                if (opt.isAlways && tone != null) {
                    colors.tintFill(statusColor(tone), if (colors.isDark) 0.14f else 0.08f)
                } else {
                    Color.Transparent
                }
            val icon =
                when {
                    opt.isReject -> MiuixSymbolIcons.Close1
                    opt.isAlways -> MiuixSymbolIcons.SelectAll
                    else -> MiuixSymbolIcons.Ok
                }
            val tint =
                when {
                    opt.isReject -> statusTextColor(StatusTone.Error)
                    opt.isAllow && !opt.isAlways -> colors.primary
                    opt.isAllow && opt.isAlways -> statusTextColor(StatusTone.Running)
                    else -> colors.onSurfaceVariantActions
                }
            val titleColor =
                when {
                    opt.isReject -> statusTextColor(StatusTone.Error)
                    opt.isAllow && !opt.isAlways -> colors.primary
                    else -> colors.onBackground
                }
            val optionEnabled = opt.isReject || allowEnabled
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .heightIn(min = ZetaControlSize.Tall)
                        .background(rowBg)
                        .alpha(if (optionEnabled) 1f else ZetaAlpha.Disabled)
                        .clickable(enabled = optionEnabled, role = Role.Button) { onSelect(opt) }
                        .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Md),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Md),
            ) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(ZetaIconSize.Lg),
                    tint = tint,
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xxs),
                ) {
                    Text(
                        text = opt.name,
                        style = MiuixTheme.textStyles.body2,
                        fontWeight =
                            if (opt.isAlways || opt.isAllow) ZetaFontWeight.ItemTitle
                            else ZetaFontWeight.Body,
                        color = titleColor,
                    )
                    if (opt.description.isNotBlank()) {
                        Text(
                            text = opt.description,
                            style = MiuixTheme.textStyles.footnote1,
                            color = colors.onSurfaceVariantSummary,
                        )
                    }
                }
                Icon(
                    imageVector = MiuixSymbolIcons.ChevronForward,
                    contentDescription = null,
                    modifier = Modifier.size(ZetaIconSize.Md),
                    tint = colors.onSurfaceVariantSummary,
                )
            }
        }
    }
}

@Composable
private fun PlanSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    onMinimize: (() -> Unit)? = null,
    allowEnabled: Boolean = true,
    queueIndex: Int = 0,
    queueCount: Int = 1,
) {
    val inlinePlan = request.renderedPlan.ifBlank { request.input.str("plan").orEmpty() }
    val loadedPlan = rememberPromptDetail(request, load = visible && inlinePlan.isEmpty()).orEmpty()
    val plan = inlinePlan.ifEmpty { loadedPlan }
    var mode by remember(request.requestId) { mutableStateOf("acceptEdits") }
    var feedback by remember(request.requestId) { mutableStateOf("") }
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        queueIndex = queueIndex,
        queueCount = queueCount,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerPlanKeepRefining(),
                    enabled = feedback.isNotBlank(),
                    onClick = { onReply(request, PermissionReply.Deny(feedback)) },
                ),
                ButtonBarAction(
                    Strings.composerApprove(),
                    enabled = allowEnabled,
                    role = ButtonRole.Primary,
                    onClick = { onReply(request, PermissionReply.ApprovePlan(mode)) },
                ),
            )
        },
    ) { target ->
        val interactive = target.requestId == request.requestId
        val targetInlinePlan = target.renderedPlan.ifBlank { target.input.str("plan").orEmpty() }
        val targetPlan = if (interactive) plan else targetInlinePlan
        if (targetPlan.isNotBlank()) {
            LazyStaticMarkdown(
                content = targetPlan,
                tone = MarkdownTone.Thinking,
                modifier = Modifier.fillMaxWidth().heightIn(max = PlanBlockMaxHeight),
                edgeZone = 28.dp,
                fade = true,
            )
        }
        SheetSectionCard {
            DialogOptionRow(
                title = Strings.composerPlanAcceptEdits(),
                checked = !interactive || mode == "acceptEdits",
                onCheckedChange = { if (interactive) mode = "acceptEdits" },
            )
            DialogOptionRow(
                title = Strings.composerPlanAskEach(),
                checked = interactive && mode == "default",
                showDivider = true,
                onCheckedChange = { if (interactive) mode = "default" },
            )
        }
        if (interactive) {
            SheetTextField(feedback, { feedback = it }, Strings.composerPlanFeedbackHint())
        }
    }
}

@Composable
private fun QuestionSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    harness: String = Harnesses.DEFAULT,
    onMinimize: (() -> Unit)? = null,
    drafts: QuestionDrafts?,
    allowEnabled: Boolean = true,
    queueIndex: Int = 0,
    queueCount: Int = 1,
) {
    val questions = request.questions
    val state =
        remember(request.requestId, questions) {
            questions.map {
                if (request.asyncQuestion && drafts != null) drafts.of(it) else QuestionAnswer()
            }
        }
    var activeIndex by remember(request.requestId) { mutableIntStateOf(0) }
    val safeIndex = activeIndex.coerceIn(0, (questions.size - 1).coerceAtLeast(0))
    fun answer(index: Int) = state[index]
    fun answered(index: Int) = answer(index).text(questions[index]).isNotEmpty()
    val complete = questions.indices.all { answered(it) || answer(it).skipped }
    val activeQuestion = questions[safeIndex]
    val activeAnswered = answered(safeIndex)
    val showNext = questions.size > 1 && !complete && safeIndex < questions.lastIndex

    fun answers() =
        questions
            .withIndex()
            .associate { (i, q) -> q.answerKey to if (answer(i).skipped) "" else answer(i).text(q) }
            .filterValues { it.isNotEmpty() }
    fun notes() =
        questions
            .withIndex()
            .associate { (i, q) -> q.question to answer(i).visibleNotes(q) }
            .filterValues { it.isNotBlank() }

    fun submit(skip: Boolean = false) {
        if (skip && request.asyncQuestion) {
            answer(safeIndex).skipped = true
            val next = questions.indices.firstOrNull { !answer(it).skipped && !answered(it) }
            if (next != null) {
                activeIndex = next
                return
            }
        }
        val values = answers()
        onReply(
            request,
            if (values.isEmpty() || skip && !request.asyncQuestion) PermissionReply.Deny(null)
            else PermissionReply.Answer(values, notes()),
        )
    }

    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        queueIndex = queueIndex,
        queueCount = queueCount,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerSkip(),
                    onClick = { submit(skip = true) },
                ),
                if (showNext) {
                    ButtonBarAction(
                        Strings.composerQuestionNext(),
                        enabled = activeAnswered && allowEnabled,
                        role = ButtonRole.Primary,
                        onClick = {
                            val next =
                                questions.indices.firstOrNull {
                                    it > safeIndex && !answered(it) && !answer(it).skipped
                                } ?: (safeIndex + 1)
                            activeIndex = next.coerceAtMost(questions.lastIndex)
                        },
                    )
                } else {
                    ButtonBarAction(
                        Strings.composerOk(),
                        enabled = complete && allowEnabled,
                        role = ButtonRole.Primary,
                        onClick = { submit() },
                    )
                },
            )
        },
    ) { target ->
        val interactive = target.requestId == request.requestId
        val targetQuestion =
            if (interactive) activeQuestion
            else target.questions.firstOrNull() ?: return@PromptCardSheet
        if (interactive && questions.size > 1) {
            QuestionStepBar(
                questions = questions,
                activeIndex = safeIndex,
                isAnswered = ::answered,
                onSelect = { activeIndex = it },
            )
        }
        DialogSectionTitle(
            title = targetQuestion.question,
            annotatedTitle =
                remember(targetQuestion.question) { annotateQuestionText(targetQuestion.question) },
            badge = if (targetQuestion.multiSelect) Strings.composerQuestionMultiHint() else null,
        )
        if (interactive) {
            QuestionOptions(targetQuestion, answer(safeIndex))
            if (!target.noClarify) {
                Text(
                    text = questionClarifyFor(harness),
                    modifier =
                        Modifier.clickable(role = Role.Button) {
                                onReply(request, PermissionReply.Clarify(answers(), notes()))
                            }
                            .padding(vertical = ZetaSpacing.Xxs),
                    style = MiuixTheme.textStyles.footnote1,
                    color = MiuixTheme.colorScheme.primary,
                )
            }
        }
    }
}

@Composable
private fun QuestionStepBar(
    questions: List<Question>,
    activeIndex: Int,
    isAnswered: (Int) -> Boolean,
    onSelect: (Int) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
    ) {
        Row(
            modifier = Modifier.weight(1f).horizontalScrollOnOverflow(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            questions.forEachIndexed { index, question ->
                val label = question.header.ifBlank { Strings.composerQuestionStep(index + 1) }
                QuestionStepChip(
                    label = label,
                    selected = index == activeIndex,
                    done = isAnswered(index),
                    onClick = { onSelect(index) },
                )
            }
        }
        Text(
            text = "${activeIndex + 1} / ${questions.size}",
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.Label,
            color = colors.onSurfaceVariantSummary,
        )
    }
}

@Composable
private fun QuestionStepChip(
    label: String,
    selected: Boolean,
    done: Boolean,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val bg = if (selected) SolidSurface.panelCardColor() else colors.tonalFill
    val borderColor =
        when {
            selected -> colors.onSurface.copy(alpha = if (colors.isDark) 0.22f else 0.16f)
            else -> colors.onSurface.copy(alpha = 0f)
        }
    val textColor =
        when {
            selected -> colors.onBackground
            done -> colors.onBackground
            else -> colors.onSurfaceVariantSummary
        }
    Row(
        modifier =
            Modifier.heightIn(min = ZetaControlSize.Sm)
                .clip(CircleShape)
                .background(bg, CircleShape)
                .then(
                    if (selected) Modifier.border(ZetaStroke.Focus.dp, borderColor, CircleShape)
                    else Modifier,
                )
                .semantics { this.selected = selected }
                .clickable(role = Role.Tab, onClick = onClick)
                .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xs),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
    ) {
        if (done) {
            Icon(
                imageVector = MiuixSymbolIcons.Ok,
                contentDescription = null,
                modifier = Modifier.size(ZetaIconSize.Sm),
                tint = colors.primary,
            )
        }
        Text(
            text = label,
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = if (selected) ZetaFontWeight.Selected else ZetaFontWeight.Body,
            color = textColor,
        )
    }
}

@Composable
private fun QuestionOptions(question: Question, answer: QuestionAnswer) {
    SheetSectionCard {
        question.options.forEachIndexed { index, option ->
            QuestionOptionItem(question, option, answer, showDivider = index > 0)
        }
        QuestionOtherRow(question, answer)
    }
}

@Composable
private fun QuestionOptionItem(
    question: Question,
    option: com.dzshzx.zeta.core.QuestionOption,
    answer: QuestionAnswer,
    showDivider: Boolean,
) {
    val multi = question.multiSelect
    val checked = option.label in answer.chosen && (multi || !answer.otherOn)
    val headline = option.displayTitle
    val detail = option.displayDetail.ifBlank { null }
    val annotatedHeadline = remember(headline) { annotateQuestionText(headline) }
    val annotatedDetail = remember(detail) { detail?.let(::annotateQuestionText) }
    DialogOptionRow(
        title = headline,
        summary = detail,
        badge = if (option.recommended) Strings.composerQuestionRecommended() else null,
        annotatedTitle = annotatedHeadline,
        annotatedSummary = annotatedDetail,
        kind = if (multi) DialogOptionKind.Checkbox else DialogOptionKind.Radio,
        checked = checked,
        showDivider = showDivider,
        onCheckedChange = { answer.pick(option.label, multi) },
    )
    AnimatedVisibility(
        visible =
            !multi &&
                checked &&
                (option.preview != null || (question.takesNotes && answer.chosen.isNotEmpty())),
        enter = foldEnter(Alignment.Top),
        exit = foldExit(Alignment.Top),
        label = "question-option-extras",
    ) {
        ChosenExtras(
            question = question,
            preview = option.preview,
            answer = answer,
            bringIntoViewWhen = isExpandedSettled,
        )
    }
}

@Composable
private fun QuestionOtherRow(question: Question, answer: QuestionAnswer) {
    val multi = question.multiSelect
    DialogOptionRow(
        title = Strings.composerQuestionOther(),
        summary = if (answer.otherOn) null else Strings.composerQuestionOtherHint(),
        kind = if (multi) DialogOptionKind.Checkbox else DialogOptionKind.Radio,
        checked = answer.otherOn,
        showDivider = question.options.isNotEmpty(),
        onCheckedChange = { answer.pickOther(multi) },
    )
    AnimatedVisibility(
        visible = answer.otherOn,
        enter = foldEnter(Alignment.Top),
        exit = foldExit(Alignment.Top),
        label = "question-other-extras",
    ) {
        DialogOptionExtras(
            bottomPadding = ZetaSpacing.Md,
            bringIntoViewWhen = isExpandedSettled,
        ) {
            SheetTextField(
                answer.other,
                {
                    answer.skipped = false
                    answer.other = it
                },
                Strings.composerQuestionOtherHint(),
            )
        }
    }
}

private val AnimatedVisibilityScope.isExpandedSettled: Boolean
    get() =
        transition.currentState == EnterExitState.Visible &&
            transition.targetState == EnterExitState.Visible &&
            !transition.isRunning

@Composable
private fun ChosenExtras(
    question: Question,
    preview: String?,
    answer: QuestionAnswer,
    bringIntoViewWhen: Boolean = true,
) {
    val showNotes = question.takesNotes && answer.chosen.isNotEmpty()
    if (preview == null && !showNotes) return
    DialogOptionExtras(
        bottomPadding = ZetaSpacing.Md,
        bringIntoViewWhen = bringIntoViewWhen,
    ) {
        Column(
            verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
        ) {
            if (preview != null) MonoBlock(preview)
            if (showNotes) {
                DialogTextField(
                    value = answer.notes,
                    onValueChange = { answer.notes = it },
                    hint = Strings.composerQuestionNotesHint(),
                    singleLine = false,
                    maxLines = 3,
                )
            }
        }
    }
}

@Composable
private fun SheetTextField(
    value: String,
    onValueChange: (String) -> Unit,
    hint: String,
    modifier: Modifier = Modifier,
) {
    DialogTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier,
        hint = hint,
        singleLine = false,
        maxLines = 4,
    )
}
