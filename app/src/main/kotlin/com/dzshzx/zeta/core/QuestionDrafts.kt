package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** 一个问题的作答：选中的选项标签，加上自己写的（TUI 的“Type something”）和备注。 */
internal class QuestionAnswer {
    var skipped by mutableStateOf(false)
    var chosen by mutableStateOf<Set<String>>(emptySet())
    var other by mutableStateOf("")
    var otherOn by mutableStateOf(false)
    var notes by mutableStateOf("")

    /** 点了选项 [label]：单选题换成它（不再自己写），多选题加上或去掉它。 */
    fun pick(label: String, multi: Boolean) {
        skipped = false
        if (!multi) {
            chosen = setOf(label)
            otherOn = false
        } else if (label in chosen) chosen -= label else chosen += label
    }

    /** 点了「自己写」：单选题选上它并清掉选中的选项，多选题勾上或去掉它。 */
    fun pickOther(multi: Boolean) {
        skipped = false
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

// 按题目编号保存，收起、切换会话和中途插入的权限确认都不影响正在输入的答案。
class QuestionDrafts {
    private val entries = linkedMapOf<String, Pair<String, QuestionAnswer>>()

    internal fun of(question: Question): QuestionAnswer =
        entries
            .getOrPut(question.answerKey) {
                question.question to QuestionAnswer().apply { otherOn = question.options.isEmpty() }
            }
            .second

    private val sending = mutableSetOf<String>()
    internal var revision by mutableStateOf(0)
        private set

    internal fun submit(request: PermissionRequest, send: ((Boolean) -> Unit) -> Unit) {
        val keys = request.questions.map { it.answerKey }
        if (keys.any { it in sending }) return
        val submitted = keys.associateWith { entries[it]?.second?.other }
        sending.addAll(keys)
        send { success ->
            sending.removeAll(keys.toSet())
            if (success) {
                for ((key, text) in submitted) {
                    if (entries[key]?.second?.other == text) entries.remove(key)
                }
            }
            revision++
        }
    }

    internal fun recover(prompts: List<UserPrompt>): String {
        val active =
            prompts
                .filterIsInstance<PermissionRequest>()
                .filter { it.asyncQuestion }
                .flatMap { it.questions }
                .mapTo(mutableSetOf()) { it.answerKey }
        return (entries.keys - active - sending)
            .mapNotNull { key ->
                val (title, a) = entries.remove(key) ?: return@mapNotNull null
                if (a.skipped || a.other.isBlank()) null
                else "> " + title.replace("\n", "\n> ") + "\n\n" + a.other
            }
            .joinToString("\n\n")
    }
}
