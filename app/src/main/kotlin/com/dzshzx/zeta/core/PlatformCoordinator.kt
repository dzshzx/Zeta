package com.dzshzx.zeta.core

import android.app.Application
import android.graphics.Rect
import android.net.Uri
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.phone.OverlayRuntimeState
import com.dzshzx.zeta.phone.PhoneTools
import java.io.File
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/**
 * Android 平台协调模块：集中管理手机工具与虚拟屏宿主、超级岛/胶囊通知与定时任务。
 *
 * 与纯中枢状态（[DeviceSettingsStore]、[ConversationStore]）分离，使设置与协议单元测试无需挂载整套 Android 平台依赖。
 */
class PlatformCoordinator
internal constructor(
    val context: Application,
    val settings: Settings,
    private val deviceSettingsProvider: () -> DeviceSettingsStore,
    private val conversationsProvider: () -> ConversationStore,
    private val sessionListProvider: () -> SessionList,
    private val bridgeProvider: () -> HubBridge?,
    internal val schedules: ScheduleStore = ScheduleStore(),
    internal val notifyRules: NotifyRuleStore = NotifyRuleStore(),
    turnEventsOverride: TurnEvents? = null,
    phoneRegistryOverride: PhoneRegistry? = null,
    focusCoordinator: FocusCoordinator = FocusCoordinator(),
    private val phoneKeepAliveProvider: () -> Boolean = { false },
) {
    /** 应用私有目录：输入草稿图片、诊断日志存放处。 */
    val filesDir: File
        get() = context.filesDir

    /** 手机工具与后台虚拟屏宿主。 */
    internal val phoneHost: PhoneHost =
        PhoneHost(context, settings, conversationsProvider, bridgeProvider)

    /** 会话级手机工具登记入口（真机为 [phoneHost]，测试可注入假 [PhoneRegistry]）。 */
    internal val phoneRegistry: PhoneRegistry = phoneRegistryOverride ?: phoneHost

    /** 悬浮胶囊与无障碍服务共享的唯一运行期状态流（只读对外暴露，经下方显式方法单向更新）。 */
    private val _overlayState = MutableStateFlow(OverlayRuntimeState())
    val overlayState: StateFlow<OverlayRuntimeState> = _overlayState.asStateFlow()

    /** 胶囊、结果卡片与唯一保活/超级岛焦点协调器适配器。 */
    val alerts: TurnAlerts =
        TurnAlerts(
            app = context,
            settings = settings,
            conversationsProvider = conversationsProvider,
            phoneHostProvider = { phoneHost },
            bridgeProvider = bridgeProvider,
            coordinator = focusCoordinator,
            scheduleNameProvider = ::unattendedName,
            phoneKeepAliveProvider = phoneKeepAliveProvider,
            overlayState = overlayState,
        )

    fun updateCapsuleBounds(bounds: Rect?) {
        mutateOverlayState { it.copy(capsuleBounds = bounds) }
    }

    fun updateCapsuleDocked(docked: Boolean) {
        mutateOverlayState { it.copy(capsuleDocked = docked) }
    }

    fun clearCapsuleWindow() {
        mutateOverlayState { it.copy(capsuleBounds = null, capsuleDocked = false) }
    }

    fun updateMainImeTop(imeTopPx: Int?) {
        _overlayState.update { it.copy(imeTopPx = imeTopPx) }
    }

    fun setGestureYielded(yielded: Boolean) {
        _overlayState.update { it.copy(gestureYielded = yielded) }
    }

    fun setSystemPromptOnMain(active: Boolean) {
        _overlayState.update { it.copy(systemPromptOnMain = active) }
    }

    fun setResultCardVisible(visible: Boolean) {
        _overlayState.update { it.copy(resultCardVisible = visible) }
    }

    /** 上报应用内全屏虚拟屏查看器（`AgentDisplayViewer`）的显隐状态，自动抑制悬浮胶囊叠层与重复采帧。 */
    fun setViewingVirtualDisplay(phone: PhoneTools, viewing: Boolean) {
        alerts.setViewingVirtualDisplay(phone, viewing)
    }

    private inline fun mutateOverlayState(transform: (OverlayRuntimeState) -> OverlayRuntimeState) {
        var visibilityChanged = false
        _overlayState.update { prev ->
            val next = transform(prev)
            visibilityChanged = prev.capsuleVisible != next.capsuleVisible
            next
        }
        if (visibilityChanged) alerts.activityChanged()
    }

    internal val turnEvents: TurnEvents = turnEventsOverride ?: alerts

    /** 定时任务与通知触发的后台运行协调器。 */
    val scheduleRunner: ScheduleRunner by lazy {
        ScheduleRunner(
            app = context,
            deviceSettings = deviceSettingsProvider(),
            conversations = conversationsProvider(),
            sessionList = sessionListProvider(),
            schedules = schedules,
            notifyRules = notifyRules,
            showedResultCard = alerts::showedResultCard,
            bridgeProvider = bridgeProvider,
        )
    }

    internal val bridgeFoci: List<BridgeFocus>
        get() = phoneHost.bridgeFoci

    internal fun createOverlayFocus(
        conversations: ConversationStore,
        conversation: Conversation,
        phone: PhoneTools,
    ): ConversationFocus =
        ConversationFocus(
            context = context,
            settings = settings,
            conversations = conversations,
            alerts = alerts,
            hasRoot = { RootExec.hasRoot() },
            conversation = conversation,
            phone = phone,
        )

    /** 弹一句不用回应的提示。 */
    fun toast(text: String, long: Boolean = false) = context.showToast(text, long)

    /** 外面送进来的一个文件地址 [uri]（分享来的 content://）。 */
    fun sharedFile(uri: String): PickedFile = UriFile(context, Uri.parse(uri))

    /** 起了对话 [conversation]、还在跑的定时任务或通知触发规则叫什么；不是后台运行起的为 null。 */
    fun unattendedName(conversation: Conversation): String? = scheduleRunner.taskName(conversation)

    fun startServices() {
        scheduleRunner.onAppStart()
        phoneHost.start()
    }
}
