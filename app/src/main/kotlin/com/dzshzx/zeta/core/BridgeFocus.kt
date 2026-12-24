package com.dzshzx.zeta.core

import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneTools

/**
 * 顶部状态胶囊眼里的一个外部客户端（经 [com.dzshzx.zeta.phone.PhoneBridge] 用手机工具的工作站上的 CLI）。
 *
 * 外部客户端没有“一轮”：工作站上一次调用连一次，调用之间是那边模型在想。所以有工具调用在处理时显示，最后一个调用结束后再停留 [LINGER_MS]
 * （调用之间的空档里胶囊不一闪一闪），之后收起；暂停、接管着时一直显示（不然下一个调用卡在闸门前，用户看不到）。
 * 状态取自这个客户端的手机工具和调用的起止，主线程上可观察。随客户端第一次连上时在主线程上建好（同 [ConversationFocus]）。
 *
 * 它不碰手机工具的“一轮结束”（[PhoneTools.onTurnEnded] 会复位闸门）：同一个客户端随时还会再来调用。
 */
@Stable
internal class BridgeFocus(
    val key: String,
    phone: PhoneTools,
    private val main: Handler = Handler(Looper.getMainLooper()),
) : PhoneFocus(phone) {
    private var calls by mutableIntStateOf(0)

    private var lingering by mutableStateOf(false)

    private var releasedThisCycle = false

    internal var clock: () -> Long = System::currentTimeMillis

    /** 最近一个调用开始的时间（墙上时钟），和对话一起在用手机时据此挑最近的那个。 */
    var usedAt by mutableLongStateOf(0L)
        private set

    /** 这个客户端已经退出，还有调用在处理：最后一个结束就收掉（PhoneHost）。只在主线程上读写。 */
    var closed = false

    private val endLinger = Runnable { if (calls == 0) lingering = false }

    /** 胶囊要不要显示它：暂停/接管态始终可见以保证有恢复入口；其余仅在持有存活后台虚拟屏且当前未在主屏操作时显示。 */
    val shown: Boolean
        get() =
            phone.paused ||
                phone.userControlling ||
                ((calls > 0 || lingering) && phone.agentDisplayAlive && !phone.actingOnMain)

    /**
     * 一个工具调用开始了。在主线程上调用。 仅 [PhoneCallKind.GUI_ENGAGING] 与 [PhoneCallKind.RELEASE_GUI] 参与胶囊状态驱动； 非
     * GUI 工具（shell/device_info/find_apps 等）绝不抢占浮窗，也绝不刷写 [usedAt]。
     */
    fun callStarted(callKind: PhoneCallKind = PhoneCallKind.GUI_ENGAGING) {
        if (callKind == PhoneCallKind.NON_GUI) return
        if (callKind != PhoneCallKind.RELEASE_GUI) releasedThisCycle = false
        calls++
        usedAt = clock()
    }

    /**
     * 一个工具调用结束了：最后一个结束时若本周期刚调用过 `release_gui` 则直接收起、不重启停留； 否则开始停留，停留期间又有调用就接着显示，重新计时。 在主线程上调用。返回
     * true 表示正常进入停留（调用方应安排后台屏闲置休眠）。
     */
    fun callEnded(callKind: PhoneCallKind = PhoneCallKind.GUI_ENGAGING): Boolean {
        if (callKind == PhoneCallKind.NON_GUI) return false
        if (calls > 0) calls--
        if (calls > 0) return false
        if (releasedThisCycle) {
            releasedThisCycle = false
            main.removeCallbacks(endLinger)
            lingering = false
            return false
        }
        lingering = true
        main.removeCallbacks(endLinger)
        main.postDelayed(endLinger, TestTimer.BridgeLinger.ms(LINGER_MS))
        return true
    }

    override val title: String
        get() = Strings.coreBridgeTitle()

    override val phase: OverlayPhase
        get() =
            OverlayPhase.of(
                finishing = false,
                controlling = phone.userControlling,
                paused = phone.paused,
            )

    /** 调用进行中说正在做的那一步（[PhoneTools.currentCall]，和对话的说法一样），调用之间说在等下一步。 */
    override val step: String
        get() =
            when {
                phone.userControlling -> Strings.coreStepYouControl()
                phone.paused -> Strings.coreStepPaused()
                calls > 0 -> phone.currentCall?.text ?: Strings.coreBridgeOperatingPhone()
                else -> Strings.coreBridgeWaitingNext()
            }

    /** 第二行：是谁在操作，有后台屏幕时带上它上面的应用（“电脑在操作 · 设置”）。 */
    override val thought: String
        get() =
            appName?.let { Strings.coreBridgeTitleWithApp(Strings.coreBridgeTitle(), it) }
                ?: Strings.coreBridgeTitle()

    override val appName: String?
        get() = phone.agentDisplayApp?.takeIf { screen != null && it.isNotBlank() }

    /** 外部客户端不在 Zeta 里：没有对话可补充一句话、可打开，胶囊上不放这两样。 */
    override val inZeta: Boolean
        get() = false

    /** `release_gui` 主动释放 GUI：立即终止 30 秒停留并收起外部胶囊（不影响挂起的暂停/接管闸门逻辑）。在主线程上调用。 */
    fun releaseGui() {
        releasedThisCycle = true
        main.removeCallbacks(endLinger)
        lingering = false
    }

    /** 停止：在闸门前等着的调用作废返回，暂停、接管解除，胶囊随即收起（正在处理的调用照常做完）；客户端再来调用时再显示。 */
    override fun stop() {
        phone.cancelWaiting(STOPPED)
        main.removeCallbacks(endLinger)
        lingering = false
    }

    override fun supplement(text: String) = Unit

    override fun openInZeta() = Unit

    companion object {
        /** 最后一个调用结束后胶囊再停留多久：工作站上模型想下一步通常要十几秒。 */
        const val LINGER_MS = 30_000L

        /** 用户在胶囊上点了停止时交给外部客户端的原因。 */
        const val STOPPED = "用户在手机上点了停止，这次手机操作没有执行：先别再操作手机，问用户要不要继续"
    }
}
