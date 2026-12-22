package com.dzshzx.zeta.phone

import android.view.Display
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/** 后台虚拟屏失联或关闭的原因（写入 `DISPLAY_UNAVAILABLE` 结构化元数据）。 */
enum class DisconnectReason(val wire: String) {
    HELPER_EXITED("helper_exited"),
    USER_CLOSED("user_closed"),
    EVICTED_CAPACITY("evicted_capacity"),
    SESSION_DESTROYED("session_destroyed"),
    DISPLAY_REMOVED("display_removed"),
    RESTORED_LOST("restored_lost"),
}

/**
 * 手机工具的显式画布状态机：取代分散的布尔标志 `onAgentDisplay`。
 *
 * 强不变量：
 * 1. 进入 [BackgroundDisconnected] 后，任何坐标、点击、输入、滚动、等待或未显式切 `display=main` 的 `screen` 调用都必须立即
 *    fail-closed 返回 `DISPLAY_UNAVAILABLE`，绝不静默回落主屏。
 * 2. 任何跨画布切换（`Background ↔ Main` 或新旧世代虚拟屏切换）必须递增 `observationEpoch` 并清空旧观察缓存。
 */
sealed interface CanvasState {
    /** 会话尚未绑定到特定画布。 */
    data object Unbound : CanvasState

    /** 当前画布为主屏（[explicit] 为 true 表示显式切到主屏，如 `display=main` / `show_to_user` / 用户移到主屏）。 */
    data class Main(val explicit: Boolean) : CanvasState

    /** 当前画布锁定至特定世代的后台虚拟屏。 */
    data class Background(val displayId: Int, val generation: Long) : CanvasState

    /** 毒化墓碑态：原后台虚拟屏已断连，阻止一切盲目坐标回落主屏。 */
    data class BackgroundDisconnected(
        val lostDisplayId: Int,
        val lostGeneration: Long,
        val reason: DisconnectReason,
    ) : CanvasState

    /** 当前画布归属后台虚拟屏（含断连墓碑态，确保未显式换屏前不回落主屏）。 */
    val isBackground: Boolean
        get() = this is Background || this is BackgroundDisconnected
}

/** `screen` / `open_app` 的 `display` 参数语义。 */
internal enum class DisplayRequest(val wire: String) {
    AUTO("auto"),
    BACKGROUND("background"),
    MAIN("main");

    companion object {
        fun parse(raw: String?): Checked<DisplayRequest> {
            val normalized = raw?.trim()?.lowercase()
            return when {
                normalized.isNullOrEmpty() || normalized == AUTO.wire -> Checked.ok(AUTO)
                normalized == BACKGROUND.wire -> Checked.ok(BACKGROUND)
                normalized == MAIN.wire -> Checked.ok(MAIN)
                else -> Checked.bad("display 只能是 auto、background 或 main")
            }
        }
    }
}

/** `act()` 与手势注入期钉住的目标画布句柄，用于执行前二次活体校验，消除 TOCTOU 回落窗口。 */
internal data class PinnedTarget(
    val displayId: Int,
    val screen: AgentDisplay?,
    val generation: Long,
    val observationEpoch: Long,
) {
    val isAgentDisplay: Boolean
        get() = screen != null

    fun stillAlive(): Boolean {
        val bound = screen ?: return true
        return bound.alive && bound.displayId == displayId && displayId > 0
    }
}

/** 虚拟屏在操作前或执行中失联时抛出的内部受控异常，统一转成结构化 `DISPLAY_UNAVAILABLE`。 */
internal class DisplayUnavailableException(
    val reason: DisconnectReason,
    val lostDisplayId: Int,
    override val message: String,
) : Exception(message)

/** `screen` 或交互动作的纯画布路由裁决。 */
internal sealed interface CanvasRoute {
    data class UseBackground(
        val displayId: Int,
        val screen: AgentDisplay,
        val switchedCanvas: Boolean,
    ) : CanvasRoute

    data class UseMain(val explicit: Boolean, val switchedCanvas: Boolean) : CanvasRoute

    data class Unavailable(
        val reason: DisconnectReason,
        val lostDisplayId: Int,
        val message: String,
    ) : CanvasRoute
}

/**
 * 手机工具智能画布路由器（纯函数，JVM 单测全覆盖）。
 *
 * - `screen(display=auto)`：
 *     - 处于 [CanvasState.Background] 且屏存活 -> 留在后台屏；若屏已失联 -> 返回 [CanvasRoute.Unavailable]（绝不回落主屏）；
 *     - 处于 [CanvasState.BackgroundDisconnected] -> 直接返回 [CanvasRoute.Unavailable]（绝不回落主屏）；
 *     - 处于 [CanvasState.Unbound] -> 存在存活且唤醒态后台屏时路由至后台屏，否则读主屏；
 *     - 处于 [CanvasState.Main] -> 若为显式主屏则留在主屏；若非显式主屏且调用方显式传 `display=auto` 且存在存活唤醒态后台屏则切至后台屏，否则留在主屏。
 * - 全部交互动作（`tap`/`long_press`/`swipe`/`scroll`/`type_text`/`press_key`/`wait`/`screen_record`）：
 *   绝不隐式切屏；处于 [CanvasState.Background] 但屏已死或处于 [CanvasState.BackgroundDisconnected] 一律返回
 *   [CanvasRoute.Unavailable]。
 */
internal object CanvasRouter {
    const val ERROR_CODE_DISPLAY_UNAVAILABLE = "DISPLAY_UNAVAILABLE"

    fun routeScreen(
        state: CanvasState,
        request: DisplayRequest,
        explicitDisplayArg: Boolean,
        aliveScreen: AgentDisplay?,
    ): CanvasRoute =
        when (request) {
            DisplayRequest.MAIN ->
                CanvasRoute.UseMain(
                    explicit = true,
                    switchedCanvas = state !is CanvasState.Main,
                )
            DisplayRequest.BACKGROUND ->
                if (aliveScreen != null && aliveScreen.alive) {
                    val switched =
                        state !is CanvasState.Background || state.displayId != aliveScreen.displayId
                    CanvasRoute.UseBackground(aliveScreen.displayId, aliveScreen, switched)
                } else {
                    val lostId =
                        when (state) {
                            is CanvasState.BackgroundDisconnected -> state.lostDisplayId
                            is CanvasState.Background -> state.displayId
                            else -> Display.INVALID_DISPLAY
                        }
                    val reason =
                        (state as? CanvasState.BackgroundDisconnected)?.reason
                            ?: DisconnectReason.HELPER_EXITED
                    val message =
                        if (state.isBackground) disconnectedMessage()
                        else "[$ERROR_CODE_DISPLAY_UNAVAILABLE] 现在没有后台屏幕：用 open_app 打开应用时会自动建一块"
                    CanvasRoute.Unavailable(reason, lostId, message)
                }
            DisplayRequest.AUTO ->
                when (state) {
                    is CanvasState.BackgroundDisconnected ->
                        CanvasRoute.Unavailable(
                            reason = state.reason,
                            lostDisplayId = state.lostDisplayId,
                            message = disconnectedMessage(),
                        )
                    is CanvasState.Background ->
                        if (
                            aliveScreen != null &&
                                aliveScreen.alive &&
                                aliveScreen.displayId == state.displayId
                        ) {
                            CanvasRoute.UseBackground(
                                aliveScreen.displayId,
                                aliveScreen,
                                switchedCanvas = false,
                            )
                        } else {
                            CanvasRoute.Unavailable(
                                reason = DisconnectReason.HELPER_EXITED,
                                lostDisplayId = state.displayId,
                                message = disconnectedMessage(),
                            )
                        }
                    CanvasState.Unbound ->
                        if (aliveScreen != null && aliveScreen.alive && !aliveScreen.asleep.value) {
                            CanvasRoute.UseBackground(
                                aliveScreen.displayId,
                                aliveScreen,
                                switchedCanvas = true,
                            )
                        } else {
                            CanvasRoute.UseMain(explicit = false, switchedCanvas = false)
                        }
                    is CanvasState.Main ->
                        if (
                            !state.explicit &&
                                explicitDisplayArg &&
                                aliveScreen != null &&
                                aliveScreen.alive &&
                                !aliveScreen.asleep.value
                        ) {
                            CanvasRoute.UseBackground(
                                aliveScreen.displayId,
                                aliveScreen,
                                switchedCanvas = true,
                            )
                        } else {
                            CanvasRoute.UseMain(explicit = state.explicit, switchedCanvas = false)
                        }
                }
        }

    fun requireForAction(
        state: CanvasState,
        aliveScreen: AgentDisplay?,
    ): CanvasRoute =
        when (state) {
            is CanvasState.BackgroundDisconnected ->
                CanvasRoute.Unavailable(
                    reason = state.reason,
                    lostDisplayId = state.lostDisplayId,
                    message = disconnectedMessage(),
                )
            is CanvasState.Background ->
                if (
                    aliveScreen != null &&
                        aliveScreen.alive &&
                        aliveScreen.displayId == state.displayId
                ) {
                    CanvasRoute.UseBackground(
                        aliveScreen.displayId,
                        aliveScreen,
                        switchedCanvas = false,
                    )
                } else {
                    CanvasRoute.Unavailable(
                        reason = DisconnectReason.HELPER_EXITED,
                        lostDisplayId = state.displayId,
                        message = disconnectedMessage(),
                    )
                }
            CanvasState.Unbound,
            is CanvasState.Main ->
                CanvasRoute.UseMain(
                    explicit = (state as? CanvasState.Main)?.explicit == true,
                    switchedCanvas = false,
                )
        }

    fun disconnectedMessage(): String =
        "[$ERROR_CODE_DISPLAY_UNAVAILABLE] 后台屏幕已经关掉了（用户在 Zeta 里关的，太久没用收掉了，或者同时开着的后台屏幕太多、这块被腾掉了），旧画面与控件编号已全部作废，未回落到主屏。要继续就用 open_app 重新打开应用；要看主屏用 screen 并传 display: main。"

    fun displayUnavailableFailure(
        reason: DisconnectReason,
        lostDisplayId: Int,
        message: String = disconnectedMessage(),
    ): JsonObject {
        val tagged =
            if (message.startsWith("[$ERROR_CODE_DISPLAY_UNAVAILABLE]")) message
            else "[$ERROR_CODE_DISPLAY_UNAVAILABLE] $message"
        return buildJsonObject {
            putJsonArray("content") {
                add(
                    buildJsonObject {
                        put("type", "text")
                        put("text", tagged)
                    },
                )
            }
            put("isError", true)
            putJsonObject("_meta") {
                put("error_code", ERROR_CODE_DISPLAY_UNAVAILABLE)
                put("reason", reason.wire)
                if (lostDisplayId >= 0) put("lost_display_id", lostDisplayId)
                put("stale_observations_cleared", true)
            }
        }
    }
}
