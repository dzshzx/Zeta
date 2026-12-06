package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject

/**
 * Zeta 之外占着会话的 Claude Code（终端里的，或另一个包托管的）现在的样子：核心 conv.state 的 occupant（docs/core.md「对话」，blocked
 * 时核心自己每 3 秒查一次，变了才推）。 [status] 是 Claude Code 登记的忙闲：idle、waiting（在等确认，[waitingFor]
 * 是在等什么）、busy（正在跑一轮）、shell（在跑 ! 命令）；旧版不报时是 unknown。 [handsOver]：现在能交给
 * Zeta（两轮之间），由核心判断。正跑着的一轮在那边的进程里，交接会丢掉它。
 */
@Immutable
data class Occupant(
    val status: String,
    val waitingFor: String? = null,
    val handsOver: Boolean = true,
    /**
     * 是什么应用：[TERMINAL]（终端里的 Claude Code）、[ZETA]、[ZETA_DEV]（Zeta 正式版、测试版托管的），别的是 Claude Code 登记的
     * entrypoint 原样（比如 claude-vscode）；核心没给时为 null。
     */
    val app: String? = null,
    /**
     * 用户在哪台设备上用它（终端里的是经 SSH 连进来的那台，Zeta 的是最近在那个对话里发消息的那台）：[local] 为真是这台主机本机；不是本机时 [device]
     * 是那台的名字，不知道时为 null。
     */
    val device: String? = null,
    val local: Boolean = false,
    /** 占着会话的进程是哪种工具的（核心给的工具名）；[app] 是 [AGY]（那种工具自己的应用）时照这种工具描述的命令行名说它是什么。 */
    val harness: String? = null,
) {
    companion object {
        const val IDLE = "idle"
        const val WAITING = "waiting"
        const val UNKNOWN = "unknown"
        const val SHELL = "shell"

        const val TERMINAL = "terminal"
        const val ZETA = "zeta"
        const val ZETA_DEV = "zeta-dev"
        /** 工具自己的应用（不是终端里的命令行）占着会话，是哪种工具看 [harness]。 */
        const val AGY = "agy"

        /**
         * conv.state 里的 occupant（`{status, waiting_for, hands_over, app, harness, device,
         * local}`，后四项可省）：`status` 为 null 是没人占着；没有 `status` 的当作还占着、看不出忙闲。
         */
        fun of(o: JsonObject): Occupant? {
            if (o["status"] is JsonNull) return null
            return Occupant(
                o.str("status") ?: UNKNOWN,
                o.str("waiting_for"),
                handsOver = o.bool("hands_over") != false,
                app = o.str("app")?.ifEmpty { null },
                device = o.str("device")?.ifEmpty { null },
                local = o.bool("local") == true,
                harness = o.str("harness")?.ifEmpty { null },
            )
        }
    }
}

/** 「别处运行」接管卡片与结束确认说明（由中枢 `hub/chat.BuildHandoffCard` 统一按界面语言算出）。 */
@Immutable
data class HandoffCard(
    val title: String,
    val summary: String,
    val button: String,
    val enabled: Boolean,
    val place: String = "",
    val endSummary: String = "",
) {
    companion object {
        fun of(o: JsonObject): HandoffCard =
            HandoffCard(
                title = o.str("title").orEmpty(),
                summary = o.str("summary").orEmpty(),
                button = o.str("button").orEmpty(),
                enabled = o.bool("enabled") == true,
                place = o.str("place").orEmpty(),
                endSummary = o.str("end_summary").orEmpty(),
            )
    }
}

/** 一次接过来（核心的 conv.handoff）的结果。 */
sealed interface HandoffResult {
    /** 那边退出了（或本来就没人占着），核心解开了 blocked。 */
    data object Handed : HandoffResult

    /** 那边这时正忙，没动它。 */
    data object Busy : HandoffResult

    /** 发了退出信号，那边过了一会儿还没退。 */
    data object Stuck : HandoffResult

    /** 没做成（连不上等），[reason] 给人看。 */
    data class Failed(val reason: String) : HandoffResult

    companion object {
        /** conv.handoff 的 result（`{handed, status}`）。 */
        fun of(result: JsonElement?): HandoffResult {
            val o = result as? JsonObject ?: return Failed(Strings.coreHandoffBadReply())
            return when {
                o.bool("handed") == true -> Handed
                o.str("status") == STUCK -> Stuck
                else -> Busy
            }
        }

        private const val STUCK = "stuck"
    }
}

/**
 * 对话的会话正被 Zeta 之外的进程占着时，用户点「接管」把会话接过来（经 Go `zeta-hub` `handover`）。 接过来或那边自己退出后核心解开 blocked
 * 并推状态，卡片随之收起；这里只管界面上的进行中与错误提示。
 */
class SessionHandoff(private val onHubHandOver: (() -> Unit)? = null) {
    /** 正在接过来。 */
    var handing by mutableStateOf(false)
        private set

    /** 上一次没接过来的原因，给卡片显示；再点接管、或占用变了（[occupantChanged]）时清掉。 */
    var problem by mutableStateOf<String?>(null)
        private set

    /** 接过来；没成的原因记在 [problem]。 */
    fun handOver() {
        val action = onHubHandOver ?: return
        if (!handing) {
            handing = true
            problem = null
            action()
        }
    }

    /** 占用变了：上次没接成的原因不再作数。 */
    fun occupantChanged() {
        problem = null
    }

    /** 将 `zeta-hub` 推来的接管状态投射到界面。 */
    internal fun applyHubState(handing: Boolean, problem: String?) {
        this.handing = handing
        this.problem = problem
    }
}
