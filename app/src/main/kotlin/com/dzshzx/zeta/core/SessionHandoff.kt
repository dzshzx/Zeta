package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.wire.HandoffCardWire
import com.dzshzx.zeta.core.hub.wire.HandoffResultWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.OccupantWire
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/**
 * Zeta 之外占着会话的 CLI 进程（终端里的，或另一个包托管的）现在的样子：核心 conv.state 的 occupant（blocked 时核心自己每 3 秒查一次，变了才推）。
 * [status] 是进程登记的忙闲：idle、waiting（在等确认，[waitingFor] 是在等什么）、busy（正在跑一轮）、shell（在跑 ! 命令）；旧版不报时是
 * unknown。 [handsOver]：现在能交给 Zeta（两轮之间），由核心判断。正跑着的一轮在那边的进程里，交接会丢掉它。
 */
@Immutable
data class Occupant(
    val status: String,
    val waitingFor: String? = null,
    val handsOver: Boolean = true,
    /**
     * 是什么应用：terminal（终端里的 CLI）、zeta、zeta-dev（Zeta 正式版、测试版托管的），别的是进程登记的 entrypoint 原样；核心没给时为 null。
     */
    val app: String? = null,
    /**
     * 用户在哪台设备上用它（终端里的是经 SSH 连进来的那台，Zeta 的是最近在那个对话里发消息的那台）：[local] 为真是这台主机本机；不是本机时 [device]
     * 是那台的名字，不知道时为 null。
     */
    val device: String? = null,
    val local: Boolean = false,
    /** 占着会话的进程是哪种工具的（核心给的工具名）。 */
    val harness: String? = null,
) {
    companion object {
        const val IDLE = "idle"
        const val UNKNOWN = "unknown"

        /**
         * conv.state 里的 occupant（`{status, waiting_for, hands_over, app, harness, device,
         * local}`，后四项可省）：`status` 为 null 是没人占着；没有 `status` 的当作还占着、看不出忙闲。
         */
        fun of(o: JsonObject): Occupant? =
            HubWireJson.decode(OccupantWire.serializer(), o, "occupant").toOccupant()
    }
}

internal fun OccupantWire.toOccupant(): Occupant? {
    val resolvedStatus =
        when (val st = status) {
            OptionalField.Absent -> Occupant.UNKNOWN
            is OptionalField.Present -> st.value ?: return null
        }
    return Occupant(
        status = resolvedStatus,
        waitingFor = waitingFor,
        handsOver = handsOver,
        app = app.ifEmpty { null },
        device = device.ifEmpty { null },
        local = local,
        harness = harness.ifEmpty { null },
    )
}

/** 「别处运行」接管卡片（由中枢 `hub/chat.BuildHandoffCard` 统一按界面语言算出）。 */
@Immutable
data class HandoffCard(
    val title: String,
    val summary: String,
    val button: String,
    val enabled: Boolean,
    val place: String = "",
) {
    companion object {
        fun of(o: JsonObject): HandoffCard =
            HubWireJson.decode(HandoffCardWire.serializer(), o, "handoff").toHandoffCard()
    }
}

internal fun HandoffCardWire.toHandoffCard(): HandoffCard =
    HandoffCard(
        title = title,
        summary = summary,
        button = button,
        enabled = enabled,
        place = place,
    )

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
            val wire =
                runCatching { HubWireJson.decode(HandoffResultWire.serializer(), o, "handoff") }
                    .getOrNull() ?: return Failed(Strings.coreHandoffBadReply())
            return when {
                wire.handed -> Handed
                wire.status == STUCK -> Stuck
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

    internal fun applyHubState(handing: Boolean, problem: String?) {
        this.handing = handing
        this.problem = problem
    }
}
