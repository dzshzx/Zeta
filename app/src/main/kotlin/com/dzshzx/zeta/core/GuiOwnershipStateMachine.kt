package com.dzshzx.zeta.core

import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneTools

/** GUI 浮窗控制权的归属主体：应用内会话或经桥接接入的外部 MCP 客户端。 */
sealed interface GuiOwner {
    data class ConversationOwner(val key: String) : GuiOwner

    data class ExternalBridgeOwner(val focusKey: String) : GuiOwner
}

/**
 * GUI 控制权优先级等级：严格满足 `USER_CONTROLLING > PAUSED > RUNNING`。 高优先级任务（用户手动接管或暂停中）绝不能被低优先级运行中的另一会话抢占浮窗。
 */
enum class GuiControlMode(val priority: Int) {
    RUNNING(1),
    PAUSED(2),
    USER_CONTROLLING(3);

    val held: Boolean
        get() = this == PAUSED || this == USER_CONTROLLING

    companion object {
        fun from(phase: OverlayPhase): GuiControlMode =
            when (phase) {
                OverlayPhase.CONTROLLING -> USER_CONTROLLING
                OverlayPhase.PAUSED -> PAUSED
                OverlayPhase.RUNNING,
                OverlayPhase.FINISHED -> RUNNING
            }
    }
}

/** 手机 MCP `tools/call` 归类：用于隔绝非 GUI 工具（shell/device_info/find_apps 等）对 GUI 控制权的劫持。 */
enum class PhoneCallKind {
    GUI_ENGAGING,
    RELEASE_GUI,
    NON_GUI;

    companion object {
        const val TOOL_RELEASE_GUI = "release_gui"

        fun classify(toolName: String?): PhoneCallKind =
            when {
                toolName == TOOL_RELEASE_GUI -> RELEASE_GUI
                PhoneTools.isGuiEngagingTool(toolName) -> GUI_ENGAGING
                else -> NON_GUI
            }
    }
}

/** 参与 GUI 控制权竞争的单个候选条目。 */
data class GuiCandidate<T>(
    val value: T,
    val owner: GuiOwner,
    val mode: GuiControlMode,
    val lastGuiActivityAtMs: Long,
    val hasAwakeVirtualDisplay: Boolean = false,
    val hasAnyVirtualDisplay: Boolean = false,
)

/** GUI 浮窗控制权显式状态（与视觉呈现退避解耦）。 */
sealed interface GuiOwnershipState {
    data object Idle : GuiOwnershipState

    data class Owned(
        val owner: GuiOwner,
        val mode: GuiControlMode,
        val acquiredAtMs: Long,
        val lastGuiActivityAtMs: Long,
        val hasAwakeVirtualDisplay: Boolean,
        val hasAnyVirtualDisplay: Boolean,
    ) : GuiOwnershipState

    data class FinishingLinger(
        val owner: GuiOwner,
        val text: String,
        val startedAtMs: Long,
        val settled: Boolean = false,
    ) : GuiOwnershipState
}

/** 驱动 [GuiOwnershipStateMachine] 的显式事件。 */
sealed interface GuiOwnershipEvent {
    data class GuiToolStarted(
        val owner: GuiOwner,
        val toolName: String,
        val nowMs: Long,
        val hasAwakeVirtualDisplay: Boolean = false,
        val hasAnyVirtualDisplay: Boolean = false,
    ) : GuiOwnershipEvent

    /** 纯文本 / 非 GUI 工具（shell、device_info、find_apps 等）：绝不获取所有权、绝不覆盖当前 GUI 控制权。 */
    data class NonGuiToolCalled(
        val owner: GuiOwner,
        val toolName: String,
        val nowMs: Long,
    ) : GuiOwnershipEvent

    data class ModeChanged(
        val owner: GuiOwner,
        val mode: GuiControlMode,
        val nowMs: Long,
    ) : GuiOwnershipEvent

    data class VirtualDisplayChanged(
        val owner: GuiOwner,
        val hasAnyVirtualDisplay: Boolean,
        val hasAwakeVirtualDisplay: Boolean,
    ) : GuiOwnershipEvent

    data class GuiReleased(val owner: GuiOwner, val nowMs: Long) : GuiOwnershipEvent

    data class TurnEnding(val owner: GuiOwner, val text: String, val nowMs: Long) :
        GuiOwnershipEvent

    data class TurnSettled(val owner: GuiOwner) : GuiOwnershipEvent

    data class LingerExpired(val owner: GuiOwner) : GuiOwnershipEvent

    data class OwnerRemoved(val owner: GuiOwner) : GuiOwnershipEvent
}

/**
 * 独立无耦合的 GUI 控制权状态机（纯 JVM 可测，便于直接接入 `PlatformCoordinator` 单向状态流）：
 * 1. **纯文本隔离**：非 `PhoneTools.ENGAGING` 工具永远无法获取或覆盖 GUI 控制权；
 * 2. **严格优先级**：`USER_CONTROLLING > PAUSED > RUNNING`，同优先级取最新 GUI 活跃时刻；
 * 3. **原子释放**：`GuiReleased` 立即交出控制权并顺位切换至下一活跃候选（零残留停留）；
 * 4. **收尾不压高优**：`FinishingLinger` 绝不压制正在 `USER_CONTROLLING` 或 `PAUSED` 的其他活跃会话。
 */
class GuiOwnershipStateMachine {
    private data class ActiveRecord(
        val owner: GuiOwner,
        val mode: GuiControlMode,
        val acquiredAtMs: Long,
        val lastGuiActivityAtMs: Long,
        val hasAwakeVirtualDisplay: Boolean,
        val hasAnyVirtualDisplay: Boolean,
    )

    private val active = LinkedHashMap<GuiOwner, ActiveRecord>()
    private var linger: GuiOwnershipState.FinishingLinger? = null

    var state: GuiOwnershipState = GuiOwnershipState.Idle
        private set

    fun dispatch(event: GuiOwnershipEvent): GuiOwnershipState {
        when (event) {
            is GuiOwnershipEvent.NonGuiToolCalled -> return state
            is GuiOwnershipEvent.GuiToolStarted -> {
                val kind = PhoneCallKind.classify(event.toolName)
                when (kind) {
                    PhoneCallKind.NON_GUI -> return state
                    PhoneCallKind.RELEASE_GUI -> releaseOwner(event.owner)
                    PhoneCallKind.GUI_ENGAGING -> {
                        if (linger?.owner == event.owner) linger = null
                        val prev = active[event.owner]
                        active[event.owner] =
                            ActiveRecord(
                                owner = event.owner,
                                mode = prev?.mode ?: GuiControlMode.RUNNING,
                                acquiredAtMs = prev?.acquiredAtMs ?: event.nowMs,
                                lastGuiActivityAtMs = event.nowMs,
                                hasAwakeVirtualDisplay = event.hasAwakeVirtualDisplay,
                                hasAnyVirtualDisplay = event.hasAnyVirtualDisplay,
                            )
                    }
                }
            }
            is GuiOwnershipEvent.ModeChanged -> {
                val prev = active[event.owner]
                if (prev != null) {
                    active[event.owner] = prev.copy(mode = event.mode)
                } else if (event.mode.held) {
                    if (linger?.owner == event.owner) linger = null
                    active[event.owner] =
                        ActiveRecord(
                            owner = event.owner,
                            mode = event.mode,
                            acquiredAtMs = event.nowMs,
                            lastGuiActivityAtMs = event.nowMs,
                            hasAwakeVirtualDisplay = false,
                            hasAnyVirtualDisplay = false,
                        )
                }
            }
            is GuiOwnershipEvent.VirtualDisplayChanged -> {
                active[event.owner]?.let { prev ->
                    active[event.owner] =
                        prev.copy(
                            hasAnyVirtualDisplay = event.hasAnyVirtualDisplay,
                            hasAwakeVirtualDisplay = event.hasAwakeVirtualDisplay,
                        )
                }
            }
            is GuiOwnershipEvent.GuiReleased -> releaseOwner(event.owner)
            is GuiOwnershipEvent.TurnEnding -> {
                val wasCurrentOwner = (state as? GuiOwnershipState.Owned)?.owner == event.owner
                active.remove(event.owner)
                if (wasCurrentOwner) {
                    linger =
                        GuiOwnershipState.FinishingLinger(
                            owner = event.owner,
                            text = event.text,
                            startedAtMs = event.nowMs,
                            settled = false,
                        )
                }
            }
            is GuiOwnershipEvent.TurnSettled -> {
                linger
                    ?.takeIf { it.owner == event.owner }
                    ?.let {
                        linger = it.copy(settled = true)
                    }
            }
            is GuiOwnershipEvent.LingerExpired -> {
                if (linger?.owner == event.owner) linger = null
            }
            is GuiOwnershipEvent.OwnerRemoved -> {
                active.remove(event.owner)
                if (linger?.owner == event.owner) linger = null
            }
        }
        state = recomputeState()
        return state
    }

    private fun releaseOwner(owner: GuiOwner) {
        active.remove(owner)
        if (linger?.owner == owner) linger = null
    }

    private fun recomputeState(): GuiOwnershipState {
        val bestActive =
            selectWinner(
                active.values.map {
                    GuiCandidate(
                        value = it,
                        owner = it.owner,
                        mode = it.mode,
                        lastGuiActivityAtMs = it.lastGuiActivityAtMs,
                        hasAwakeVirtualDisplay = it.hasAwakeVirtualDisplay,
                        hasAnyVirtualDisplay = it.hasAnyVirtualDisplay,
                    )
                },
            )
        val pendingLinger = linger
        if (pendingLinger != null && (bestActive == null || !bestActive.mode.held)) {
            return pendingLinger
        }
        if (bestActive != null) {
            return GuiOwnershipState.Owned(
                owner = bestActive.owner,
                mode = bestActive.mode,
                acquiredAtMs = bestActive.acquiredAtMs,
                lastGuiActivityAtMs = bestActive.lastGuiActivityAtMs,
                hasAwakeVirtualDisplay = bestActive.hasAwakeVirtualDisplay,
                hasAnyVirtualDisplay = bestActive.hasAnyVirtualDisplay,
            )
        }
        return GuiOwnershipState.Idle
    }

    companion object {
        /** 候选控制权胜出裁决：`USER_CONTROLLING > PAUSED > RUNNING`，同档取最新活跃时刻。 */
        fun <T> selectWinner(candidates: List<GuiCandidate<T>>): T? =
            candidates
                .maxWithOrNull(
                    compareBy<GuiCandidate<T>> { it.mode.priority }
                        .thenBy { it.lastGuiActivityAtMs },
                )
                ?.value
    }
}

/** 胶囊视觉呈现退避模式（与 [GuiOwnershipState] 所有权严格解耦）。 */
enum class CapsuleVisibility {
    /** 完全自动退避隐藏（聊天页内已有状态通道，绝不遮挡顶栏标题）。 */
    HIDDEN,

    /** 前台非持久化侧边退避（若处于顶中 Home 则零延迟退避至右侧 SideMini，切离 Zeta 前台后平滑回位）。 */
    RETREAT_SIDE_MINI,

    /** 正常显示（Zeta 位于后台）。 */
    NORMAL,
}

/**
 * 胶囊呈现与前台退避纯策略：
 * - 暂停/接管态（[held]）始终可见以提供恢复/停止入口，不因无虚拟屏或 [actingOnMain] 被误隐藏；
 * - 其余仅操作后台虚拟屏时显示主屏胶囊：无存活后台虚拟屏或当前正操作主屏（[actingOnMain]）-> [CapsuleVisibility.HIDDEN]；
 * - Zeta 在前台且正在查看同一会话，且后台虚拟屏已休眠或用户已在聊天内预览该虚拟屏 -> [CapsuleVisibility.HIDDEN]；
 * - Zeta 在前台但胶囊仍需显示（同会话有活跃唤醒态后台虚拟屏，或其他会话/外部桥接正在操作后台虚拟屏）-> [CapsuleVisibility.RETREAT_SIDE_MINI]；
 * - Zeta 在后台（操作后台虚拟屏）-> [CapsuleVisibility.NORMAL]。
 */
object CapsulePresentationPolicy {
    fun resolve(
        zetaForeground: Boolean,
        watchingOwner: Boolean,
        hasAnyVirtualDisplay: Boolean,
        hasAwakeVirtualDisplay: Boolean,
        viewingVirtualDisplayInApp: Boolean = false,
        actingOnMain: Boolean = false,
        held: Boolean = false,
    ): CapsuleVisibility =
        when {
            held ->
                if (!zetaForeground) CapsuleVisibility.NORMAL
                else CapsuleVisibility.RETREAT_SIDE_MINI
            !hasAnyVirtualDisplay || actingOnMain -> CapsuleVisibility.HIDDEN
            !zetaForeground -> CapsuleVisibility.NORMAL
            watchingOwner && (viewingVirtualDisplayInApp || !hasAwakeVirtualDisplay) ->
                CapsuleVisibility.HIDDEN
            else -> CapsuleVisibility.RETREAT_SIDE_MINI
        }
}
