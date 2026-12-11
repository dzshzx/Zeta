package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PeerHoldRequest
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripStatusLines
import com.dzshzx.zeta.ui.components.miuix.ClearGlass
import com.dzshzx.zeta.ui.components.miuix.DialogOptionExtras
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * Claude Code 等用户回应时从底部弹出，和终端版的几个对话框一一对应（选项和交回去的应答见 core/Prompts.kt）： 工具确认、计划审批、AskUserQuestion，以及
 * MCP 服务器的表单（[ElicitationSheet]）。一次只弹一个，答完弹下一个。提供 [onMinimize] 时支持点右上角向下钮、暗幕或返回键收起到聊天底栏以便翻看对话，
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
) {
    // 关闭动画或临时收起期间保留当前请求及其填写草稿
    val current = rememberRetained(prompt) ?: return
    val visible = prompt != null && prompt.requestId == current.requestId && !minimized
    when (current) {
        is ElicitationRequest -> ElicitationSheet(visible, current, onElicit, onMinimize)
        is PeerHoldRequest -> PeerHoldSheet(visible, current, onReplyPeerHold, onMinimize)
        is PermissionRequest ->
            when {
                current.questions.isNotEmpty() ->
                    QuestionSheet(visible, current, onReply, harness, onMinimize)
                current.isPlan -> PlanSheet(visible, current, onReply, onMinimize)
                else ->
                    ToolSheet(
                        visible,
                        current,
                        onReply,
                        current.agentLabelSaid(),
                        harness,
                        onMinimize,
                    )
            }
    }
}

/** 待回应弹层统一外壳：共用无拖拽条悬浮卡片、右上角向下收起圆钮与按请求类型派生的标题，绝不替用户拒绝。 */
@Composable
internal fun PromptCardSheet(
    visible: Boolean,
    prompt: UserPrompt,
    onMinimize: (() -> Unit)?,
    bottomBar: @Composable () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    PageBottomSheet(
        show = visible,
        onDismissRequest = onMinimize ?: {},
        title = pendingPromptTitle(prompt),
        endAction = onMinimize?.let { { PromptMinimizeAction(it) } },
        allowDismiss = onMinimize != null,
        showDragHandle = false,
        bottomBar = bottomBar,
        content = content,
    )
}

private val PromptMinimizeSize = 34.dp

/** 待回应弹层右上角的轻量向下收起圆钮：视觉权重退居标题之后，收起卡片查看对话正文，不触发拒绝或清空草稿。 */
@Composable
private fun PromptMinimizeAction(onMinimize: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    IconActionButton(
        icon = ZetaIcons.ChevronDown,
        contentDescription = Strings.promptMinimize(),
        glass = false,
        backgroundColor = colors.tonalFill,
        tint = colors.onSurfaceVariantActions,
        minWidth = PromptMinimizeSize,
        minHeight = PromptMinimizeSize,
        cornerRadius = PromptMinimizeSize / 2,
        iconModifier = Modifier.size(18.dp),
        onClick = onMinimize,
    )
}

/** 待回应弹层收起后占位在原聊天输入框位置的玻璃悬浮条：等待回应期间输入框不可发消息，点整条立刻还原卡片并保留草稿。 */
@Composable
fun PendingPromptBar(
    prompt: UserPrompt,
    onExpand: () -> Unit,
    modifier: Modifier = Modifier,
) {
    ChatStrip(
        modifier = modifier,
        onClick = onExpand,
        onClickLabel = Strings.promptExpand(),
    ) {
        ChatStripStatusLines(
            tone = StatusTone.AwaitingUser,
            status = pendingPromptTitle(prompt),
            detail = AnnotatedString(pendingPromptDetail(prompt)),
            modifier = Modifier.weight(1f).padding(vertical = 3.dp),
            breathing = true,
        )
        Icon(
            imageVector = ZetaIcons.ChevronUp,
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = MiuixTheme.colorScheme.onSurfaceVariantActions,
        )
        Spacer(Modifier.width(IconButtonSize.Small.inset))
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
) {
    var always by remember(request.requestId) { mutableStateOf(false) }
    val from =
        request.peerHarness
            ?.takeIf { it.isNotBlank() }
            ?.let {
                Strings.chatFromSessionWithHarness(Harnesses.shortTitle(it), request.peerFrom)
            } ?: Strings.chatFromSession(request.peerFrom)
    val summary =
        listOfNotNull(
                from,
                Strings.promptPeerHoldCause(request.peerCause),
                Strings.promptPeerHoldTruncated().takeIf { request.peerTruncated },
            )
            .joinToString("\n")
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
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
    ) {
        DialogSummaryText(summary)
        if (request.peerPreview.isNotBlank()) MonoBlock(request.peerPreview)
        if (request.peerCanAlways) {
            GlassSectionCard {
                DialogOptionRow(
                    title = Strings.promptPeerHoldAlways(),
                    checked = always,
                    onCheckedChange = { always = it },
                    kind = DialogOptionKind.Checkbox,
                )
            }
        }
    }
}

/** TUI 的工具确认：允许、允许并以后不再问（Claude Code 给了建议时）、拒绝（可以写理由让工具换个做法）。 */
private fun denyHintFor(harness: String): String =
    Strings.composerDenyHint(Harnesses.shortTitle(harness))

private fun denyAndTellFor(harness: String): String =
    Strings.composerDenyAndTell(Harnesses.shortTitle(harness))

private fun questionClarifyFor(harness: String): String =
    Strings.composerQuestionClarify(Harnesses.shortTitle(harness))

/** 计划正文区域的高度上限：长计划在块内滚动，不把底部的审批按钮顶出首屏。 */
private val PlanBlockMaxHeight = 260.dp

@Composable
private fun ToolSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    agent: String?,
    harness: String = Harnesses.DEFAULT,
    onMinimize: (() -> Unit)? = null,
) {
    val detail = rememberPromptDetail(request, load = visible).orEmpty()
    val always = request.suggestionLinesSaid()
    var remember by remember(request.requestId) { mutableStateOf(false) }
    var feedback by remember(request.requestId) { mutableStateOf("") }
    // 居中的说明只放一两句短的（做什么、哪个子代理发起）；要执行的命令排在最前，理由再长也不把它挤出首屏
    val summary =
        listOfNotNull(request.titleSaid(), agent?.let { Strings.composerFromSubagent(it) })
            .joinToString("\n")
            .ifEmpty { null }
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    if (feedback.isBlank()) Strings.composerDeny() else denyAndTellFor(harness),
                    onClick = { onReply(request, PermissionReply.Deny(feedback)) },
                ),
                ButtonBarAction(
                    Strings.composerAllow(),
                    role = ButtonRole.Primary,
                    onClick = {
                        onReply(
                            request,
                            if (remember) PermissionReply.AllowAlways else PermissionReply.Allow,
                        )
                    },
                ),
            )
        },
    ) {
        if (summary != null) DialogSummaryText(summary)
        if (detail.isNotBlank()) MonoBlock(detail)
        request.reason?.takeIf { it.isNotBlank() }?.let { DialogSummaryText(it) }
        if (always.isNotEmpty()) {
            GlassSectionCard {
                DialogOptionRow(
                    title = Strings.composerDontAskAgain(),
                    summary = always.joinToString("\n"),
                    checked = remember,
                    onCheckedChange = { remember = it },
                    kind = DialogOptionKind.Checkbox,
                )
            }
        }
        SheetTextField(feedback, { feedback = it }, denyHintFor(harness))
    }
}

/** TUI 的计划审批：批准后自动接受改动或逐项确认；不批准就写下要改什么，Claude 接着完善计划。 */
@Composable
private fun PlanSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    onMinimize: (() -> Unit)? = null,
) {
    // 计划审批的详情是整份计划；精简推送无内联 plan 时按请求编号按需取
    val inlinePlan = request.input.str("plan").orEmpty()
    val loadedPlan = rememberPromptDetail(request, load = visible && inlinePlan.isEmpty()).orEmpty()
    val plan = inlinePlan.ifEmpty { loadedPlan }
    var mode by remember(request.requestId) { mutableStateOf("acceptEdits") }
    var feedback by remember(request.requestId) { mutableStateOf("") }
    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerPlanKeepRefining(),
                    enabled = feedback.isNotBlank(),
                    onClick = { onReply(request, PermissionReply.Deny(feedback)) },
                ),
                ButtonBarAction(
                    Strings.composerApprove(),
                    role = ButtonRole.Primary,
                    onClick = { onReply(request, PermissionReply.ApprovePlan(mode)) },
                ),
            )
        },
    ) {
        if (plan.isNotBlank()) {
            val scroll = rememberScrollState()
            Box(
                Modifier.fillMaxWidth()
                    .heightIn(max = PlanBlockMaxHeight)
                    .overflowFade(scroll)
                    .verticalScroll(scroll),
            ) {
                StaticMarkdown(
                    content = plan,
                    tone = MarkdownTone.Thinking,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
        GlassSectionCard {
            DialogOptionRow(
                title = Strings.composerPlanAcceptEdits(),
                checked = mode == "acceptEdits",
                onCheckedChange = { mode = "acceptEdits" },
            )
            DialogOptionRow(
                title = Strings.composerPlanAskEach(),
                checked = mode == "default",
                showDivider = true,
                onCheckedChange = { mode = "default" },
            )
        }
        SheetTextField(feedback, { feedback = it }, Strings.composerPlanFeedbackHint())
    }
}

/** 一个问题的作答：选中的选项标签，加上自己写的（TUI 的“Type something”）和备注。 */
private class QuestionAnswer {
    var chosen by mutableStateOf<Set<String>>(emptySet())
    var other by mutableStateOf("")
    var otherOn by mutableStateOf(false)
    var notes by mutableStateOf("")

    /** 点了选项 [label]：单选题换成它（不再自己写），多选题加上或去掉它。 */
    fun pick(label: String, multi: Boolean) {
        if (!multi) {
            chosen = setOf(label)
            otherOn = false
        } else if (label in chosen) chosen -= label else chosen += label
    }

    /** 点了「自己写」：单选题选上它并清掉选中的选项，多选题勾上或去掉它。 */
    fun pickOther(multi: Boolean) {
        otherOn = !multi || !otherOn
        if (!multi) chosen = emptySet()
    }

    /** 交回去的回答：多选题按选项顺序用 ", " 连起来，自己写的排在最后。 */
    fun text(question: Question): String {
        val picked = question.options.map { it.label }.filter { it in chosen }
        val own = other.trim().takeIf { otherOn && it.isNotEmpty() }
        return (picked + listOfNotNull(own)).joinToString(", ")
    }

    /** 交回去的备注：只有带备注的单选题选了选项且未切到「其他」时才提交，草稿本身保留以便误触后切回。 */
    fun visibleNotes(question: Question): String =
        if (!question.multiSelect && question.takesNotes && !otherOn && chosen.isNotEmpty()) notes
        else ""
}

/** TUI 的 AskUserQuestion：多题时单题聚焦配顶部步骤切换，每题选一个或几个，也可以自己写；也可以先不答，和工具聊聊。 */
@Composable
private fun QuestionSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    harness: String = Harnesses.DEFAULT,
    onMinimize: (() -> Unit)? = null,
) {
    val questions = request.questions
    val state = remember(request.requestId) { questions.indices.associateWith { QuestionAnswer() } }
    var activeIndex by remember(request.requestId) { mutableIntStateOf(0) }
    val safeIndex = activeIndex.coerceIn(0, (questions.size - 1).coerceAtLeast(0))
    fun answer(index: Int) = state.getValue(index)
    fun answered(index: Int) = answer(index).text(questions[index]).isNotEmpty()
    val complete = questions.indices.all { answered(it) }
    val activeQuestion = questions[safeIndex]
    val activeAnswered = answered(safeIndex)
    val showNext = questions.size > 1 && !complete && safeIndex < questions.lastIndex

    fun answers() =
        questions
            .withIndex()
            .associate { (i, q) -> q.question to answer(i).text(q) }
            .filterValues { it.isNotEmpty() }
    fun notes() =
        questions
            .withIndex()
            .associate { (i, q) -> q.question to answer(i).visibleNotes(q) }
            .filterValues { it.isNotBlank() }

    PromptCardSheet(
        visible = visible,
        prompt = request,
        onMinimize = onMinimize,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerSkip(),
                    onClick = { onReply(request, PermissionReply.Deny(null)) },
                ),
                if (showNext) {
                    ButtonBarAction(
                        Strings.composerQuestionNext(),
                        enabled = activeAnswered,
                        role = ButtonRole.Primary,
                        onClick = {
                            val next =
                                questions.indices.firstOrNull { it > safeIndex && !answered(it) }
                                    ?: (safeIndex + 1)
                            activeIndex = next.coerceAtMost(questions.lastIndex)
                        },
                    )
                } else {
                    ButtonBarAction(
                        Strings.composerOk(),
                        enabled = complete,
                        role = ButtonRole.Primary,
                        onClick = { onReply(request, PermissionReply.Answer(answers(), notes())) },
                    )
                },
            )
        },
    ) {
        if (questions.size > 1) {
            QuestionStepBar(
                questions = questions,
                activeIndex = safeIndex,
                isAnswered = ::answered,
                onSelect = { activeIndex = it },
            )
        }
        DialogSectionTitle(
            title = activeQuestion.question,
            annotatedTitle =
                remember(activeQuestion.question) { annotateQuestionText(activeQuestion.question) },
            badge = if (activeQuestion.multiSelect) Strings.composerQuestionMultiHint() else null,
        )
        QuestionOptions(activeQuestion, answer(safeIndex))
        if (!request.noClarify) {
            LinkText(
                text = questionClarifyFor(harness),
                onClick = { onReply(request, PermissionReply.Clarify(answers(), notes())) },
                style = MiuixTheme.textStyles.footnote1,
                modifier = Modifier.padding(vertical = 2.dp),
            )
        }
    }
}

/** 多题问答顶部的轻量步骤切换栏：有 header 时直接展示简短主题名，否则显示「第 N 题」；标明当前题与已答状态，点击可随时跳回修改。 */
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
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.weight(1f).horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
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
            fontWeight = FontWeight.Medium,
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
    val bg = if (selected) ClearGlass.panelCardColor() else colors.tonalFill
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
            Modifier.height(30.dp)
                .clip(CircleShape)
                .background(bg, CircleShape)
                .then(if (selected) Modifier.border(1.dp, borderColor, CircleShape) else Modifier)
                .clickable(role = Role.Tab, onClick = onClick)
                .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        if (done) {
            Icon(
                imageVector = MiuixSymbolIcons.Ok,
                contentDescription = null,
                modifier = Modifier.size(13.dp),
                tint = colors.primary,
            )
        }
        Text(
            text = label,
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
            color = textColor,
        )
    }
}

/** 一个问题的选项：单选题是圆形单选行，多选题是方形复选行，最后一行是同卡片内的「其他」。 */
@Composable
private fun QuestionOptions(question: Question, answer: QuestionAnswer) {
    GlassSectionCard {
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
    // 预览和备注紧跟在选中的那一项下面，不排到整组末尾（那样像是「其他」的内容）
    if (!multi && checked) ChosenExtras(question, option.preview, answer)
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
    if (!answer.otherOn) return
    DialogOptionExtras(bottomPadding = 12.dp) {
        SheetTextField(
            answer.other,
            { answer.other = it },
            Strings.composerQuestionOtherHint(),
        )
    }
}

/** 单选题选中那项的预览 [preview]（代码、示意），TUI 在选项旁边显示；带预览的单选题可以给选中的写备注。 */
@Composable
private fun ChosenExtras(question: Question, preview: String?, answer: QuestionAnswer) {
    val showNotes = question.takesNotes && answer.chosen.isNotEmpty()
    if (preview == null && !showNotes) return
    DialogOptionExtras(bottomPadding = 10.dp) {
        androidx.compose.foundation.layout.Column(
            verticalArrangement = Arrangement.spacedBy(8.dp),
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

/** 面板里写一段话的输入框（拒绝或不批准时告诉 Claude 要改什么、「其他」的回答）：可以折行，最多显示四行。 */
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
