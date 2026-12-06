package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogContentPadding
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * Claude Code 等用户回应时从底部弹出，和终端版的几个对话框一一对应（选项和交回去的应答见 core/Prompts.kt）： 工具确认、计划审批、AskUserQuestion，以及
 * MCP 服务器的表单（[ElicitationSheet]）。一次只弹一个，答完弹下一个。 只有明确点按钮才算回应：误触外面或按返回不替用户做决定。要放在 Miuix 的 Scaffold
 * 里（聊天页的内容里），对话框才显示得出来。
 */
@Composable
fun PromptSheet(
    prompt: UserPrompt?,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    onElicit: ElicitAnswer,
    harness: String = Harnesses.DEFAULT,
) {
    // 关闭动画期间仍要显示上一条请求的内容
    val current = rememberRetained(prompt) ?: return
    val visible = prompt != null && prompt.requestId == current.requestId
    when (current) {
        is ElicitationRequest -> ElicitationSheet(visible, current, onElicit)
        is PermissionRequest ->
            when {
                current.questions.isNotEmpty() -> QuestionSheet(visible, current, onReply, harness)
                current.isPlan -> PlanSheet(visible, current, onReply)
                else -> ToolSheet(visible, current, onReply, current.agentLabelSaid(), harness)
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
) {
    val detail = rememberToolDetail(request.toolName, request.input).orEmpty()
    val always = request.suggestionLinesSaid()
    var remember by remember(request.requestId) { mutableStateOf(false) }
    var feedback by remember(request.requestId) { mutableStateOf("") }
    // 居中的说明只放一两句短的（做什么、哪个子代理发起）；要执行的命令排在最前，理由再长也不把它挤出首屏
    val summary =
        listOfNotNull(request.titleSaid(), agent?.let { Strings.composerFromSubagent(it) })
            .joinToString("\n")
            .ifEmpty { null }
    PageBottomSheet(
        show = visible,
        onDismissRequest = {},
        title = Strings.composerAllowTitle(),
        allowDismiss = false,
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
) {
    // 计划审批的详情是整份计划
    val plan = rememberToolDetail(request.toolName, request.input).orEmpty()
    var mode by remember(request.requestId) { mutableStateOf("acceptEdits") }
    var feedback by remember(request.requestId) { mutableStateOf("") }
    PageBottomSheet(
        show = visible,
        onDismissRequest = {},
        title = Strings.composerPlanTitle(),
        allowDismiss = false,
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
                    .overflowFade(scroll, Orientation.Vertical)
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

/** TUI 的 AskUserQuestion：每题选一个或几个，也可以自己写；带预览的单选题显示选中那项的预览、能写备注；也可以先不答，和 Claude 聊聊。 */
@Composable
private fun QuestionSheet(
    visible: Boolean,
    request: PermissionRequest,
    onReply: (PermissionRequest, PermissionReply) -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val state =
        remember(request.requestId) { request.questions.indices.associateWith { QuestionAnswer() } }
    fun answer(index: Int) = state.getValue(index)
    val complete =
        request.questions.indices.all { answer(it).text(request.questions[it]).isNotEmpty() }
    val single = request.questions.singleOrNull()
    fun answers() =
        request.questions
            .withIndex()
            .associate { (i, q) -> q.question to answer(i).text(q) }
            .filterValues { it.isNotEmpty() }
    fun notes() =
        request.questions
            .withIndex()
            .associate { (i, q) -> q.question to answer(i).visibleNotes(q) }
            .filterValues { it.isNotBlank() }
    PageBottomSheet(
        show = visible,
        onDismissRequest = {},
        title = Strings.composerQuestionTitle(),
        allowDismiss = false,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerSkip(),
                    onClick = { onReply(request, PermissionReply.Deny(null)) },
                ),
                ButtonBarAction(
                    Strings.composerOk(),
                    enabled = complete,
                    role = ButtonRole.Primary,
                    onClick = { onReply(request, PermissionReply.Answer(answers(), notes())) },
                ),
            )
        },
    ) {
        single?.question?.let { DialogSummaryText(it) }
        request.questions.forEachIndexed { index, question ->
            if (single == null) {
                DialogSectionTitle(
                    title = question.question,
                    badge =
                        if (question.multiSelect) Strings.chatChoiceMulti()
                        else Strings.chatChoiceSingle(),
                    badgeSecondary = question.multiSelect,
                )
            }
            QuestionOptions(question, answer(index))
        }
        LinkText(
            text = questionClarifyFor(harness),
            onClick = { onReply(request, PermissionReply.Clarify(answers(), notes())) },
            style = MiuixTheme.textStyles.footnote1,
            modifier = Modifier.padding(vertical = 4.dp),
        )
    }
}

/** 一个问题的选项：单选题是圆形单选行，多选题是方形复选行，最后一行是自己写。 */
@Composable
private fun QuestionOptions(question: Question, answer: QuestionAnswer) {
    val multi = question.multiSelect
    GlassSectionCard {
        question.options.forEachIndexed { index, option ->
            val checked = option.label in answer.chosen && (multi || !answer.otherOn)
            DialogOptionRow(
                title = option.label,
                summary = option.description.ifBlank { null },
                kind = if (multi) DialogOptionKind.Checkbox else DialogOptionKind.Radio,
                checked = checked,
                showDivider = index > 0,
                onCheckedChange = { answer.pick(option.label, multi) },
            )
            // 预览和备注紧跟在选中的那一项下面，不排到整组末尾（那样像是「其他」的内容）
            if (!multi && checked) ChosenExtras(question, option.preview, answer)
        }
        DialogOptionRow(
            title = Strings.composerQuestionOther(),
            kind = if (multi) DialogOptionKind.Checkbox else DialogOptionKind.Radio,
            checked = answer.otherOn,
            showDivider = question.options.isNotEmpty(),
            onCheckedChange = { answer.pickOther(multi) },
        )
        if (answer.otherOn) {
            SheetTextField(
                answer.other,
                { answer.other = it },
                Strings.composerQuestionOtherHint(),
                Modifier.padding(horizontal = DialogContentPadding, vertical = 8.dp),
            )
        }
    }
}

/** 单选题选中那项的预览 [preview]（代码、示意），TUI 在选项旁边显示；带预览的单选题可以给选中的写备注。 */
@Composable
private fun ChosenExtras(question: Question, preview: String?, answer: QuestionAnswer) {
    if (preview != null) {
        MonoBlock(preview, Modifier.padding(horizontal = DialogContentPadding, vertical = 4.dp))
    }
    if (question.takesNotes && answer.chosen.isNotEmpty()) {
        DialogTextField(
            value = answer.notes,
            onValueChange = { answer.notes = it },
            modifier = Modifier.padding(horizontal = DialogContentPadding, vertical = 4.dp),
            hint = Strings.composerQuestionNotesHint(),
            singleLine = false,
            maxLines = 3,
        )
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
