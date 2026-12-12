package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 圆形状态记号表示的状态。每种状态固定一个形状和一种语义颜色（[tone]），在哪一页都画成一样。 除「完成」「失败」是实心圆外，其余都是一圈细环，环里各画一样东西：不靠颜色也分得开。 */
enum class StatusMarkKind(val tone: StatusTone) {
    /** 进行中：在跑、在回答、正在做的这一项。 */
    Running(StatusTone.Running),

    /** 前台停了、后台还有任务在跑：环里两根钟针。 */
    Background(StatusTone.Running),

    /** 停下等用户：等你确认、暂停等你继续。环里一个感叹号。 */
    AwaitingUser(StatusTone.AwaitingUser),

    /** 用户接管：用户正在亲手操作。环中间一个实心点（触点）。 */
    UserControl(StatusTone.UserControl),

    /** 完成、有新结果：实心圆加对勾。 */
    Done(StatusTone.Success),

    /** 失败：实心圆加叉。 */
    Failed(StatusTone.Error),

    /** 没做完就停了：环里一个方块。 */
    Stopped(StatusTone.Neutral),

    /** 没在做事：空闲、等待分配、还没开始。只有一圈环。 */
    Idle(StatusTone.Neutral),
}

/** 状态记号的大小档。调用处只选档，不给数字。 */
enum class StatusMarkSize(val diameter: Dp) {
    /** 跟一两个字的状态词或名字并排，以及悬浮层这类紧凑处。 */
    Compact(12.dp),

    /** 列表行的行首，跟一行正文并排。 */
    Regular(16.dp),
}

/** 笔画按 12 格的设计稿画，各档按直径等比放大，笔画粗细和图形比例在各档都一样。 */
private const val GRID = 12f
private const val STROKE = 1.4f

/** 圆形状态记号：[kind] 定形状和颜色，[size] 定大小，[tint] 只在整页去色、完成不用绿色时才给。纯展示，不加底色。 */
@Composable
fun StatusMark(
    kind: StatusMarkKind,
    size: StatusMarkSize,
    modifier: Modifier = Modifier,
    tint: Color = statusColor(kind.tone),
) {
    val color = tint
    // 换了颜色的实心圆在深色下可能是浅底，里面的笔画跟着页面底色走才看得清
    val glyph =
        if (tint == statusColor(kind.tone)) MiuixTheme.colorScheme.onPrimary
        else MiuixTheme.colorScheme.surface
    // 转动的角度只在图形层变换阶段读：每走一步只改旋转矩阵，不重画画布、不污染父层
    val clock =
        if (kind == StatusMarkKind.Running) rememberIndicatorClock(IndicatorPace.Fast) else null
    val spinModifier =
        if (clock != null) Modifier.graphicsLayer { rotationZ = turn(clock.value, 800) }
        else Modifier
    Canvas(modifier.size(size.diameter).then(spinModifier)) {
        val mark = MarkScope(this, color)
        when (kind) {
            StatusMarkKind.Running -> mark.running()
            StatusMarkKind.Background -> {
                mark.ring()
                mark.bar(0f, -2.8f, 0f, 0f)
                mark.bar(0f, 0f, 2.2f, 0f)
            }
            StatusMarkKind.AwaitingUser -> {
                mark.ring()
                mark.bar(0f, -2.6f, 0f, 0.4f)
                mark.bar(0f, 2.6f, 0f, 2.6f)
            }
            StatusMarkKind.UserControl -> {
                mark.ring()
                drawCircle(color, 2.2f * mark.unit)
            }
            StatusMarkKind.Done -> {
                drawCircle(color)
                mark.bar(-2.5f, 0.1f, -0.8f, 1.8f, glyph)
                mark.bar(-0.8f, 1.8f, 2.6f, -1.6f, glyph)
            }
            StatusMarkKind.Failed -> {
                drawCircle(color)
                mark.bar(-2f, -2f, 2f, 2f, glyph)
                mark.bar(2f, -2f, -2f, 2f, glyph)
            }
            StatusMarkKind.Stopped -> {
                mark.ring()
                mark.square(1.5f)
            }
            StatusMarkKind.Idle -> mark.ring()
        }
    }
}

/** 在一个记号的画布上按 12 格的坐标（原点在圆心）画环和笔画。 */
private class MarkScope(private val draw: DrawScope, private val color: Color) {
    val unit = draw.size.minDimension / GRID
    private val stroke = STROKE * unit
    private val radius = (draw.size.minDimension - stroke) / 2

    fun ring(tint: Color = color) = draw.drawCircle(tint, radius, style = Stroke(stroke))

    fun bar(x1: Float, y1: Float, x2: Float, y2: Float, tint: Color = color) =
        draw.drawLine(
            tint,
            draw.center + Offset(x1 * unit, y1 * unit),
            draw.center + Offset(x2 * unit, y2 * unit),
            stroke,
            StrokeCap.Round,
        )

    /** 圆心处边长 2×[half] 的实心方块。 */
    fun square(half: Float) =
        draw.drawRect(
            color,
            draw.center - Offset(half * unit, half * unit),
            Size(2 * half * unit, 2 * half * unit),
        )

    /**
     * 进行中：整圈里一个绕着圈转的小点，800 毫秒一圈。形状、比例和转速照 Miuix 的 InfiniteProgressIndicator（点的半径等于线宽，
     * 绕行半径是环的半径减两个点的半径），和全应用的转圈是同一个样子。不直接用它：它靠 `rememberInfiniteTransition` 每帧重画，
     * 这个记号在会话列表和悬浮胶囊上一挂就是整轮回答，走 [rememberIndicatorClock] 的低频时钟。
     */
    fun running() {
        ring()
        val dot = stroke
        val orbit = radius - 2 * dot
        draw.drawCircle(color, dot, draw.center + Offset(0f, -orbit))
    }
}
