package com.dzshzx.zeta.phone

import android.graphics.Rect
import android.os.SystemClock
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.flow.SharedFlow

/** 胶囊的阶段：运行中（转圈）、暂停（用户点了暂停，代理停下等你，橙色空心环）、 接管（用户在展开画面上自己操作后台屏幕，紫色触点）、刚结束（实心点，稍后收起）。 */
enum class OverlayPhase {
    RUNNING,
    PAUSED,
    CONTROLLING,
    FINISHED;

    /** 代理的手机操作停着、等用户（暂停或接管）：胶囊上是“继续”，展开画面描边。 */
    val held: Boolean
        get() = this == PAUSED || this == CONTROLLING

    companion object {
        /** 结束优先，其次是接管（用户在动手），再是暂停。 */
        fun of(finishing: Boolean, controlling: Boolean, paused: Boolean): OverlayPhase =
            when {
                finishing -> FINISHED
                controlling -> CONTROLLING
                paused -> PAUSED
                else -> RUNNING
            }
    }
}

private val touchMarkSequence = AtomicLong(1L)

/** 为每次触摸分配严格单调递增的序号，供多槽并发手势队列稳定定位。 */
fun nextTouchMarkSequence(): Long = touchMarkSequence.getAndIncrement()

/** 一次触摸，画在缩略画面和展开画面上做光效（点按是水波纹，滑动是流光尾迹，缩略画面外圈呼吸一下）。 坐标按所在屏幕的宽高归一化到 0..1。[byUser]：用户在展开画面上接管时点的。 */
data class TouchMark(
    val onAgentDisplay: Boolean,
    val x: Float,
    val y: Float,
    val endX: Float = x,
    val endY: Float = y,
    val swipe: Boolean = false,
    val longPress: Boolean = false,
    val byUser: Boolean = false,
    val at: Long = SystemClock.uptimeMillis(),
    val sequence: Long = nextTouchMarkSequence(),
    val durationMs: Long = 0L,
    val isScrollAction: Boolean = false,
)

/**
 * 胶囊显示的那个对话（Zeta 之外经外部入口操作手机的客户端也是一个，[inZeta] 为 false）。属性都是 Compose 可观察的状态；
 * 动作可以在主线程上直接调用（耗时的自己另起线程）。
 */
@Stable
interface OverlayFocus {
    /** 对话的标题（还没有时为空）。 */
    val title: String

    /** 是 Zeta 里的对话：能补充一句话（[supplement]）、能在 Zeta 里打开（[openInZeta]）。外部客户端没有这两样，胶囊上不放它们的按钮。 */
    val inZeta: Boolean
        get() = true

    val phase: OverlayPhase
    /** 一句当前步骤，比如“正在思考”“在后台操作计算器”“点按「搜索」”“正在回答”。 */
    val step: String
    /** 标题行下面的一行小字，可以为空：对话是思考尾句（最近一小段可见推理，只在运行中有），外部客户端是谁在操作、在哪个应用。 */
    val thought: String
    /** 这个对话的后台屏幕（醒着或睡着）；没有时为 null。胶囊右侧的缩略画面、展开画面都用它。 */
    val screen: VirtualScreen?
    /** 后台屏幕上当前应用的名字。 */
    val appName: String?
    /** 用户正在展开画面上手动接管（代理的手机操作先等着）。和 [phase] 是 [OverlayPhase.CONTROLLING] 一回事。 */
    val userControlling: Boolean
    /** 代理和用户的每次触摸。 */
    val touches: SharedFlow<TouchMark>

    /** 接管：代理之后的手机操作先挂起，直到 [resumeAuto]。 */
    fun takeOver()

    /** 交还给代理继续。 */
    fun resumeAuto()

    /** 暂停（不接管画面，只让代理的手机操作先等着）。 */
    fun pause()

    fun resume()

    /** 停止这一轮（和聊天页的停止键一样）。 */
    fun stop()

    /** 补充一句话给正在运行的这一轮（代理会在下一个工具调用的间隙读到）。 */
    fun supplement(text: String)

    /** 用户在展开画面上点按 / 滑动，坐标按画面归一化到 0..1，作用在后台屏幕上。 */
    fun userTap(x: Float, y: Float, longPress: Boolean)

    fun userSwipe(startX: Float, startY: Float, endX: Float, endY: Float, durationMs: Int)

    /** 把后台屏幕最上面的应用移到主屏（“全屏”）。放大动画放完再调用。 */
    fun handoffToMain()

    /** 打开 Zeta 的这个对话。 */
    fun openInZeta()
}

/** 悬浮窗口与无障碍服务共用的只读状态快照（由 [com.dzshzx.zeta.core.PlatformCoordinator] 单向 StateFlow 持有与更新）。 */
@Immutable
data class OverlayRuntimeState(
    /** 胶囊此刻在主屏上占的位置（屏幕像素）；没显示（锁屏、息屏退场或放大成全屏动画期间）时为 null。 */
    val capsuleBounds: Rect? = null,
    /** 胶囊停靠在侧边、收成小标记时为 true；TurnAlerts 视同未显示，照常放行超级岛与完成通知。 */
    val capsuleDocked: Boolean = false,
    /** 主屏上输入法键盘的上沿（屏幕像素），未打开时为 null。 */
    val imeTopPx: Int? = null,
    /** 为主屏手势让路：为 true 时胶囊上移淡出、不接收触摸。 */
    val gestureYielded: Boolean = false,
    /** 主屏最上层正展示系统授权/安装弹窗：无障碍浮层（胶囊与结果卡片）须立刻撤窗，避免触发系统防遮挡吞点击。 */
    val systemPromptOnMain: Boolean = false,
    /** 底部结果卡片窗口当前是否挂载在主屏上。 */
    val resultCardVisible: Boolean = false,
) {
    /** 胶囊正文当前可见（非停靠、非退场）：抑制对应对话的超级岛与完成通知。 */
    val capsuleVisible: Boolean
        get() = capsuleBounds != null && !capsuleDocked

    /** 主屏当前是否有任意无障碍浮层挂载（供事件回调快路径判断是否需要核查系统弹窗）。 */
    val anyMainOverlayVisible: Boolean
        get() = capsuleBounds != null || resultCardVisible
}
