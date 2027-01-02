package com.dzshzx.zeta.core

import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneTools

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

/** 胶囊视觉呈现退避模式（与控制权归属解耦）。 */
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
