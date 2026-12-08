package com.dzshzx.zeta.core

import android.app.Application
import android.net.Uri
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.phone.PhoneTools
import java.io.File

/**
 * Android 平台协调模块：集中管理本机 Debian 环境、手机工具与虚拟屏宿主、超级岛/胶囊通知、定时任务与本机 `zeta-helper` 执行。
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
    private val accountsProvider: () -> AccountsStore,
    private val bridgeProvider: () -> HubBridge?,
    private val onEnvironmentReady: () -> Unit,
    private val deviceNameProvider: () -> String,
    private val ensureLocalHelper: () -> Result<String>,
    turnEventsOverride: TurnEvents? = null,
    phoneRegistryOverride: PhoneRegistry? = null,
    focusCoordinator: FocusCoordinator = FocusCoordinator(),
) {
    /** 应用私有目录：输入草稿图片、诊断日志存放处。 */
    val filesDir: File
        get() = context.filesDir

    /** 这台机器的系统设备名。 */
    val deviceName: String
        get() = deviceNameProvider()

    /** 本机 Linux 环境控制器：检查、安装、维护、SSH、账号登录状态。 */
    val environment: EnvController by lazy {
        EnvController(
            settings = settings,
            deviceSettings = deviceSettingsProvider(),
            conversations = conversationsProvider(),
            accountsStore = accountsProvider(),
            bridgeProvider = bridgeProvider,
            onEnvironmentReady = onEnvironmentReady,
        ) { name ->
            context.assets.open(name).bufferedReader().use { it.readText() }
        }
    }

    /** 手机工具与后台虚拟屏宿主。 */
    internal val phoneHost: PhoneHost = PhoneHost(context, settings, conversationsProvider)

    /** 会话级手机工具登记入口（真机为 [phoneHost]，测试可注入假 [PhoneRegistry]）。 */
    internal val phoneRegistry: PhoneRegistry = phoneRegistryOverride ?: phoneHost

    /** 胶囊、结果卡片与唯一保活/超级岛焦点协调器适配器。 */
    val alerts: TurnAlerts =
        TurnAlerts(
            app = context,
            settings = settings,
            conversationsProvider = conversationsProvider,
            isEnvironmentWorking = { environment.working },
            phoneHostProvider = { phoneHost },
            bridgeProvider = bridgeProvider,
            coordinator = focusCoordinator,
        )

    internal val turnEvents: TurnEvents = turnEventsOverride ?: alerts

    /** 定时任务与通知触发的后台运行协调器。 */
    val scheduleRunner: ScheduleRunner by lazy {
        ScheduleRunner(
            app = context,
            deviceSettings = deviceSettingsProvider(),
            conversations = conversationsProvider(),
            sessionList = sessionListProvider(),
            whenLocalChecked = ::whenLocalChecked,
            showedResultCard = alerts::showedResultCard,
            bridgeProvider = bridgeProvider,
        )
    }

    /** Zeta 之外经 root 连进来用手机工具的客户端（[PhoneHost.bridgeFoci]）。 */
    internal val bridgeFoci: List<BridgeFocus>
        get() = phoneHost.bridgeFoci

    /** 手机本机 Debian 单次执行 `zeta-helper` 子命令的封装。 */
    private val localHelper = LocalHelper(ensureLocalHelper)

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
            hasRoot = { environment.setup != SetupState.NoRoot },
            conversation = conversation,
            phone = phone,
        )

    /** 弹一句不用回应的提示。 */
    fun toast(text: String, long: Boolean = false) = context.showToast(text, long)

    /** 外面送进来的一个文件地址 [uri]（分享来的 content://）。 */
    fun sharedFile(uri: String): PickedFile = UriFile(context, Uri.parse(uri))

    /** 起了对话 [conversation]、还在跑的定时任务或通知触发规则叫什么；不是后台运行起的为 null。 */
    fun unattendedName(conversation: Conversation): String? = scheduleRunner.taskName(conversation)

    /** 手机本机 Debian 单次执行命令的入口；仅对 [Backends.LOCAL] 返回实例。 */
    fun shell(backend: String): LinuxShell? =
        if (backend == Backends.LOCAL) settings.env?.let(::EnvShell) else null

    /** 主机 [backend] 依赖手机本机 Debian 且本进程尚未检查过环境时触发检查并在完成后回调 [action]。在主线程调用。 */
    fun whenLocalChecked(backend: String, action: () -> Unit): Boolean {
        if (environment.checked || !deviceSettingsProvider().needsDebian(backend)) return false
        environment.whenChecked(action)
        return true
    }

    /** 在手机本机 Debian 上单次执行 `zeta-helper` 子命令；阻塞，别在主线程调用。 */
    fun helper(
        subcommand: String,
        arguments: List<String> = emptyList(),
        timeoutMs: Long = 30_000,
        backend: String = Backends.LOCAL,
    ): HelperResult {
        val envShell =
            shell(backend)
                ?: return HelperResult.Failed(deviceSettingsProvider().unavailableReason(backend))
        val result = runCatching {
            localHelper.run(envShell, subcommand, arguments, timeoutMs)
        }
            .getOrNull()
        return HelperResult.of(result)
    }

    /** 检查本机 Debian 环境是否就绪（供 [DeviceSettingsStore.usable] 判定）。 */
    fun isLocalDebianReady(): Boolean = settings.env != null && environment.ready

    /** 检查本机 Debian 环境是否正在安装或维护。 */
    val isEnvironmentWorking: Boolean
        get() = environment.working

    /** 若尚未就绪则启动一次本机环境检查。 */
    fun ensureEnvironmentChecked() {
        environment.takeIf { !it.ready }?.checkSetup()
    }

    /** 本机默认家目录（来自 Debian 环境配置）。 */
    val localHome: String?
        get() = settings.env?.home

    /** 本机环境配置里的默认工作目录。 */
    val localEnvDefaultCwd: String?
        get() = settings.env?.defaultCwd

    /** 启动平台后台能力（定时任务重武装与手机工具宿主）。 */
    fun startServices() {
        scheduleRunner.onAppStart()
        phoneHost.start()
    }
}
