package com.dzshzx.zeta.core

import android.app.Application
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.MainActivity
import com.dzshzx.zeta.ui.chat.titleSaid
import kotlin.concurrent.thread

/** 当最近完成的 `run_gui_task` 处于 `status: needs_user` 时，为胶囊提供轻量快捷续跑能力（不改动 `phone/Overlay.kt` 公共接口）。 */
internal interface NeedsUserQuickResume {
    val needsUserResume: Boolean

    fun resumeAfterNeedsUser()
}

/**
 * 顶部状态胶囊眼里的一个对话（[OverlayFocus]）：状态全取自对话和它的手机工具，自己不另存，所以都可观察。
 * 每个对话一个，随对话在主线程上建好（不能等到组合里才建：快照里新建的状态在别处读会出错）。
 */
@Stable
internal class ConversationFocus(
    private val context: Application,
    private val settings: Settings,
    private val conversations: ConversationStore,
    private val alerts: TurnAlerts,
    private val hasRoot: () -> Boolean,
    val conversation: Conversation,
    phone: PhoneTools,
) : PhoneFocus(phone), NeedsUserQuickResume {
    private val finishing: String?
        get() = alerts.finishingText(this)

    override val title: String
        get() = conversation.title

    override val phase: OverlayPhase
        get() =
            OverlayPhase.of(
                finishing = finishing != null,
                controlling = phone.userControlling,
                paused = phone.paused,
            )

    private val stepState = derivedStateOf { currentStep() }
    private val thoughtState = derivedStateOf { currentThought() }
    private val needsUserLatestState = derivedStateOf {
        findLatestRunGuiTaskNeedsUser(conversation.messageRows)
    }
    private val needsUserResumeState = derivedStateOf {
        needsUserLatestState.value &&
            (!conversation.busy || finishing != null || phone.paused || phone.userControlling)
    }

    override val step: String
        get() = stepState.value.text

    /** [step] 和它的类别（超级岛大岛左边据此写一个词）。 */
    val stepInfo: Step
        get() = stepState.value

    override val thought: String
        get() = thoughtState.value

    internal val latestRunGuiTaskNeedsUser: Boolean
        get() = needsUserLatestState.value

    override val needsUserResume: Boolean
        get() = needsUserResumeState.value

    override fun resumeAfterNeedsUser() {
        conversation.send(Strings.overlayNeedsUserContinueMessage())
        if (conversation.busy && (phone.paused || phone.userControlling)) {
            phone.cancelWaiting(PhoneTools.SUPPLEMENTED)
        }
    }

    /** 和聊天页的停止键一样；闸门（暂停、接管）在 interrupt 里一并放开，一轮已经结束时也放开。 */
    override fun stop() = conversation.interrupt()

    /** 回答进行中发出的消息由 CLI 排队，在下一个工具调用的间隙并进这一轮；已经结束就另起一轮。 */
    override fun supplement(text: String) {
        conversation.send(text)
        // 暂停或接管着的话，手机工具调用卡在闸门前，等不到下一个间隙：让它作废返回，补充随即交给代理。
        // 先发消息再放开：两者走同一条有序的通道，CLI 先排上这句话、再收到工具结果
        if (conversation.busy && (phone.paused || phone.userControlling))
            phone.cancelWaiting(PhoneTools.SUPPLEMENTED)
    }

    /**
     * 有 MIUI 的“后台弹出界面”权限（或 Zeta 本来就在前台）就直接用 PendingIntent；确定没有就直接经 root 打开，
     * 不先试一次、等它被悄悄拦下；读不到这项权限时才先试 PendingIntent，等一会儿还没到前台再经 root。 没有 root 时只剩 PendingIntent 一条路；查
     * root 要起 su，可能等用户授权，放在后台线程上。
     */
    override fun openInZeta() {
        val key = conversation.openKey
        val display = settings.phoneDisplay
        val route = OpenRoute.choose(conversations.foreground, BackgroundStart.allowed(context))
        if (route != OpenRoute.Root) MainActivity.openConversation(context, key, display)
        if (route == OpenRoute.PendingIntent) return
        thread(name = "zeta-open", isDaemon = true) {
            if (route == OpenRoute.PendingIntentThenRoot) {
                Thread.sleep(OPEN_FALLBACK_MS)
                if (conversations.foreground) return@thread
            }
            if (hasRoot()) MainActivity.openConversationAsRoot(context, key, display)
            else if (route == OpenRoute.Root) MainActivity.openConversation(context, key, display)
        }
    }

    private fun currentStep(): Step {
        finishing?.let {
            return Step(it, StepKind.FINISHED)
        }
        if (phone.userControlling) return Step(Strings.coreStepYouControl(), StepKind.CONTROLLING)
        if (phone.paused) return Step(Strings.coreStepPaused(), StepKind.PAUSED)
        conversation.pending?.let {
            return AlertNotice.waitingStep(it)
        }
        conversation.status?.let {
            return Step(it, StepKind.STATUS)
        }
        return when (val last = conversation.messageRows.lastOrNull()) {
            is AnswerItem ->
                if (last.streaming) Step(Strings.coreStepAnswering(), StepKind.ANSWERING)
                else thinking()
            is WorkItem -> {
                val running = last.steps.filter { it.running }
                val call = phone.currentCall
                val active =
                    call?.let { c ->
                        running.lastOrNull { it is ToolStep && isCurrent(it, c) }
                            ?: running.lastOrNull {
                                it is ToolStep && it.look.phoneTool == RUN_GUI_TASK
                            }
                    } ?: running.lastOrNull()
                if (active is ToolStep) toolStep(active) else thinking()
            }
            else -> thinking()
        }
    }

    private fun toolStep(step: ToolStep): Step {
        val phoneTool = step.look.phoneTool
        if (phoneTool == RUN_GUI_TASK) {
            val call = phone.currentCall
            return Step(
                formatRunGuiTaskStep(
                    hint = step.look.hint,
                    callText = call?.text,
                    fallbackTitle = step.titleSaid(),
                ),
                StepKind.PHONE,
            )
        }
        if (phoneTool.isNotEmpty()) {
            val call = phone.currentCall
            if (call != null && isCurrent(step, call)) return Step(call.text, StepKind.PHONE)
            return Step(
                phone.describeCall(phoneTool, step.look.phoneInput(step.input)),
                StepKind.PHONE,
            )
        }
        return Step(step.titleSaid(), StepKind.TOOL)
    }

    private fun isCurrent(step: ToolStep, call: PhoneTools.CallInfo): Boolean =
        call.toolUseId?.let { it == step.id } ?: (step.look.phoneTool == call.tool)

    private fun currentThought(): String {
        if (
            finishing != null ||
                phone.userControlling ||
                phone.paused ||
                conversation.pending != null
        )
            return ""
        return conversation.activeThinkingPreview
    }

    private companion object {
        fun thinking() = Step(Strings.coreStepThinking(), StepKind.THINKING)

        const val RUN_GUI_TASK = "run_gui_task"
        const val OPEN_FALLBACK_MS = 400L
    }
}

private val TURN_PREFIX_REGEX = Regex("""^(.+?\d+/\d+[^·]*)\s*·\s*(.+)$""")

/**
 * 组合 `run_gui_task` 的实时步骤文案：
 * - 无 `hint` 时沿用子步 `callText` 或工具标题；
 * - 处于视觉模型 HTTP 思考阶段时优先展示 `hint`，防止胶囊僵停在上一条动作；
 * - 当 `hint` 携带轮次前缀且有活跃子步时组合为 `"<轮次> · <子步>"`。
 */
internal fun formatRunGuiTaskStep(
    hint: String,
    callText: String?,
    fallbackTitle: String,
): String {
    val cleanHint = hint.trim()
    val cleanCall = callText?.trim().orEmpty()
    if (cleanHint.isEmpty()) return cleanCall.ifEmpty { fallbackTitle }
    if (cleanCall.isEmpty()) return cleanHint
    val sourceThinking = UiLanguage.within(UiLanguage.SOURCE) { Strings.coreStepFastGuiThinking() }
    val localizedThinking = Strings.coreStepFastGuiThinking()
    if (cleanHint.contains(sourceThinking) || cleanHint.contains(localizedThinking)) {
        return cleanHint
    }
    val match = TURN_PREFIX_REGEX.matchEntire(cleanHint)
    if (match != null) {
        val turnPrefix = match.groupValues[1].trim()
        if (turnPrefix.isNotEmpty()) return "$turnPrefix · $cleanCall"
    }
    return cleanHint
}

/** 判断 `run_gui_task` 结果文本的首段状态是否为 `status: needs_user`。 */
internal fun isRunGuiTaskNeedsUser(result: String?): Boolean {
    if (result.isNullOrBlank()) return false
    for (rawLine in result.lineSequence()) {
        val line = rawLine.trim()
        if (line.isEmpty()) continue
        if (line.startsWith("status:")) {
            return line.removePrefix("status:").trim() == "needs_user"
        }
        break
    }
    return false
}

/** 从对话末尾回溯至最近一条用户消息，判断最近已结束的 `run_gui_task` 是否停在 `needs_user`。 */
internal fun findLatestRunGuiTaskNeedsUser(items: List<ChatItem>): Boolean {
    for (item in items.asReversed()) {
        when (item) {
            is UserItem -> return false
            is WorkItem -> {
                val lastGui =
                    item.steps.asReversed().firstOrNull {
                        it is ToolStep && it.look.phoneTool == "run_gui_task" && !it.running
                    } as? ToolStep
                if (lastGui != null) {
                    return lastGui.look.guiNeedsUser || isRunGuiTaskNeedsUser(lastGui.result)
                }
            }
            else -> Unit
        }
    }
    return false
}
