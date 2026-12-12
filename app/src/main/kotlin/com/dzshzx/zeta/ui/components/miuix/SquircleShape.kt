package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.shape.CornerBasedShape
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.toRect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.DrawStyle
import androidx.compose.ui.graphics.drawscope.Fill
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.squircle.addSquircleRect
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.squircle.squircleClip
import top.yukonga.miuix.kmp.squircle.squircleSurface

/**
 * 超椭圆（HyperOS 连续曲率）形状，支持四角等半径与四角独立半径（遵循布局方向 RTL 翻转）。 Miuix
 * 只给了修饰符（`squircleSurface`、`squircleClip`）和路径（`Path.addSquircleRect`）， 需要 [Shape]
 * 的场景（裁切、背景、描边、投影、悬浮窗纯 CPU 路径）统一用这个。
 */
@Immutable
class SquircleShape(
    private val topStart: Dp,
    private val topEnd: Dp,
    private val bottomEnd: Dp,
    private val bottomStart: Dp,
) : Shape {
    constructor(radius: Dp) : this(radius, radius, radius, radius)

    override fun createOutline(
        size: Size,
        layoutDirection: LayoutDirection,
        density: Density,
    ): Outline {
        val rtl = layoutDirection == LayoutDirection.Rtl
        val tl = with(density) { (if (rtl) topEnd else topStart).toPx() }
        val tr = with(density) { (if (rtl) topStart else topEnd).toPx() }
        val br = with(density) { (if (rtl) bottomStart else bottomEnd).toPx() }
        val bl = with(density) { (if (rtl) bottomEnd else bottomStart).toPx() }
        return squircleOutline(size, tl, tr, br, bl)
    }

    override fun equals(other: Any?): Boolean =
        other is SquircleShape &&
            other.topStart == topStart &&
            other.topEnd == topEnd &&
            other.bottomEnd == bottomEnd &&
            other.bottomStart == bottomStart

    override fun hashCode(): Int {
        var result = topStart.hashCode()
        result = 31 * result + topEnd.hashCode()
        result = 31 * result + bottomEnd.hashCode()
        result = 31 * result + bottomStart.hashCode()
        return result
    }
}

@Immutable
class AbsoluteSquircleShape(
    private val topLeft: Dp,
    private val topRight: Dp,
    private val bottomRight: Dp,
    private val bottomLeft: Dp,
) : Shape {
    override fun createOutline(
        size: Size,
        layoutDirection: LayoutDirection,
        density: Density,
    ): Outline =
        with(density) {
            squircleOutline(
                size = size,
                topLeft = topLeft.toPx(),
                topRight = topRight.toPx(),
                bottomRight = bottomRight.toPx(),
                bottomLeft = bottomLeft.toPx(),
            )
        }

    override fun equals(other: Any?): Boolean =
        other is AbsoluteSquircleShape &&
            other.topLeft == topLeft &&
            other.topRight == topRight &&
            other.bottomRight == bottomRight &&
            other.bottomLeft == bottomLeft

    override fun hashCode(): Int {
        var result = topLeft.hashCode()
        result = 31 * result + topRight.hashCode()
        result = 31 * result + bottomRight.hashCode()
        result = 31 * result + bottomLeft.hashCode()
        return result
    }
}

private fun squircleOutline(
    size: Size,
    topLeft: Float,
    topRight: Float,
    bottomRight: Float,
    bottomLeft: Float,
): Outline {
    if (size.width <= 0f || size.height <= 0f) return Outline.Rectangle(size.toRect())
    val limit = minOf(size.width, size.height) / 2f
    val tl = topLeft.coerceIn(0f, limit)
    val tr = topRight.coerceIn(0f, limit)
    val br = bottomRight.coerceIn(0f, limit)
    val bl = bottomLeft.coerceIn(0f, limit)
    if (tl == 0f && tr == 0f && br == 0f && bl == 0f) {
        return Outline.Rectangle(size.toRect())
    }
    return Outline.Generic(
        Path().apply {
            addSquircleRect(
                width = size.width,
                height = size.height,
                topLeft = tl,
                topRight = tr,
                bottomRight = br,
                bottomLeft = bl,
            )
        },
    )
}

/** 连续曲率表面填充：`LocalSquircleEnabled` 开启时走 Miuix 着色器，关闭时（如悬浮窗）回退纯 CPU [SquircleShape] 而非固定圆弧。 */
@Composable
fun Modifier.zetaSquircleSurface(
    color: Color,
    cornerRadius: Dp,
): Modifier =
    if (LocalSquircleEnabled.current) {
        squircleSurface(color, cornerRadius)
    } else {
        val shape = remember(cornerRadius) { SquircleShape(cornerRadius) }
        clip(shape).background(color, shape)
    }

@Composable
fun Modifier.zetaSquircleSurface(
    color: Color,
    topStart: Dp = 0.dp,
    topEnd: Dp = 0.dp,
    bottomStart: Dp = 0.dp,
    bottomEnd: Dp = 0.dp,
): Modifier =
    if (LocalSquircleEnabled.current) {
        squircleSurface(
            color = color,
            topStart = topStart,
            topEnd = topEnd,
            bottomStart = bottomStart,
            bottomEnd = bottomEnd,
        )
    } else {
        val shape =
            remember(topStart, topEnd, bottomEnd, bottomStart) {
                SquircleShape(topStart, topEnd, bottomEnd, bottomStart)
            }
        clip(shape).background(color, shape)
    }

@Composable
fun Modifier.zetaSquircleClip(cornerRadius: Dp): Modifier =
    if (LocalSquircleEnabled.current) {
        squircleClip(cornerRadius)
    } else {
        clip(remember(cornerRadius) { SquircleShape(cornerRadius) })
    }

@Composable
fun Modifier.zetaSquircleBorder(width: Dp, color: Color, cornerRadius: Dp): Modifier =
    if (LocalSquircleEnabled.current) {
        squircleBorder(width, color, cornerRadius)
    } else {
        border(width, color, remember(cornerRadius) { SquircleShape(cornerRadius) })
    }

fun DrawScope.drawSquircleRect(
    color: Color,
    topLeft: Offset = Offset.Zero,
    size: Size = this.size,
    cornerRadius: Float,
    alpha: Float = 1f,
    style: DrawStyle = Fill,
    path: Path? = null,
) {
    if (size.width <= 0f || size.height <= 0f) return
    val drawPath = path?.apply { rewind() } ?: Path()
    val r = cornerRadius.coerceIn(0f, minOf(size.width, size.height) / 2f)
    drawPath.addSquircleRect(size.width, size.height, r)
    translate(topLeft.x, topLeft.y) {
        drawPath(path = drawPath, color = color, alpha = alpha, style = style)
    }
}

@Immutable
class ContinuousRoundedShape(
    topStart: CornerSize,
    topEnd: CornerSize,
    bottomEnd: CornerSize,
    bottomStart: CornerSize,
) : CornerBasedShape(topStart, topEnd, bottomEnd, bottomStart) {
    constructor(radius: Dp) : this(CornerSize(radius))

    constructor(all: CornerSize) : this(all, all, all, all)

    override fun createOutline(
        size: Size,
        topStart: Float,
        topEnd: Float,
        bottomEnd: Float,
        bottomStart: Float,
        layoutDirection: LayoutDirection,
    ): Outline {
        if (topStart + topEnd + bottomEnd + bottomStart == 0f) {
            return Outline.Rectangle(size.toRect())
        }
        val rtl = layoutDirection == LayoutDirection.Rtl
        val tl = if (rtl) topEnd else topStart
        val tr = if (rtl) topStart else topEnd
        val br = if (rtl) bottomStart else bottomEnd
        val bl = if (rtl) bottomEnd else bottomStart
        val path =
            Path().apply { addContinuousRoundedRect(size.width, size.height, tl, tr, br, bl) }
        return Outline.Generic(path)
    }

    override fun copy(
        topStart: CornerSize,
        topEnd: CornerSize,
        bottomEnd: CornerSize,
        bottomStart: CornerSize,
    ): ContinuousRoundedShape = ContinuousRoundedShape(topStart, topEnd, bottomEnd, bottomStart)

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is ContinuousRoundedShape) return false
        return topStart == other.topStart &&
            topEnd == other.topEnd &&
            bottomEnd == other.bottomEnd &&
            bottomStart == other.bottomStart
    }

    override fun hashCode(): Int {
        var result = topStart.hashCode()
        result = 31 * result + topEnd.hashCode()
        result = 31 * result + bottomEnd.hashCode()
        result = 31 * result + bottomStart.hashCode()
        return result
    }
}

private const val ContinuousExtent = 1.528665f
private const val CircleKappa = 0.55228475f
private const val BezierEdgeA = 0.627999f
private const val BezierEdgeB = 0.562582f
private const val BezierJoinX = 0.045792f
private const val BezierJoinY = 0.418666f
private const val BezierMidX = 0.096162f
private const val BezierMidY = 0.260358f

private const val ArcSeg1C1X = 0.8244653f
private const val ArcSeg1C2X = 0.6520175f
private const val ArcSeg1C2Y = 0.04620755f
private const val ArcJoinHigh = 0.5f
private const val ArcJoinLow = 0.1339746f
private const val G2JoinHandleRatio = 1.1f

private fun Path.addContinuousRoundedRect(
    width: Float,
    height: Float,
    topLeft: Float,
    topRight: Float,
    bottomRight: Float,
    bottomLeft: Float,
) {
    val minHalf = minOf(width, height) * 0.5f
    val maxPureR = minHalf / ContinuousExtent
    val tlR = topLeft.coerceIn(0f, minHalf)
    val trR = topRight.coerceIn(0f, minHalf)
    val brR = bottomRight.coerceIn(0f, minHalf)
    val blR = bottomLeft.coerceIn(0f, minHalf)
    val tlT = continuousCornerTile(tlR, minHalf)
    val trT = continuousCornerTile(trR, minHalf)
    val brT = continuousCornerTile(brR, minHalf)
    val blT = continuousCornerTile(blR, minHalf)

    moveTo(tlT, 0f)
    lineTo(width - trT, 0f)
    addContinuousCorner(
        width,
        0f,
        trR,
        trT,
        continuousCornerBlend(trR, maxPureR, minHalf),
        inX = -1f,
        inY = 0f,
        outX = 0f,
        outY = 1f,
    )
    lineTo(width, height - brT)
    addContinuousCorner(
        width,
        height,
        brR,
        brT,
        continuousCornerBlend(brR, maxPureR, minHalf),
        inX = 0f,
        inY = -1f,
        outX = -1f,
        outY = 0f,
    )
    lineTo(blT, height)
    addContinuousCorner(
        0f,
        height,
        blR,
        blT,
        continuousCornerBlend(blR, maxPureR, minHalf),
        inX = 1f,
        inY = 0f,
        outX = 0f,
        outY = -1f,
    )
    lineTo(0f, tlT)
    addContinuousCorner(
        0f,
        0f,
        tlR,
        tlT,
        continuousCornerBlend(tlR, maxPureR, minHalf),
        inX = 0f,
        inY = 1f,
        outX = 1f,
        outY = 0f,
    )
    close()
}

private fun continuousCornerTile(r: Float, minHalf: Float): Float =
    when {
        r <= 0f -> 0f
        r < 0.5f -> r
        else -> minOf(ContinuousExtent * r, minHalf)
    }

private fun continuousCornerBlend(r: Float, maxPureR: Float, minHalf: Float): Float =
    if (r <= maxPureR) 0f else ((r - maxPureR) / (minHalf - maxPureR)).coerceIn(0f, 1f)

private fun Path.addContinuousCorner(
    vx: Float,
    vy: Float,
    r: Float,
    t: Float,
    u: Float,
    inX: Float,
    inY: Float,
    outX: Float,
    outY: Float,
) {
    when {
        r <= 0f -> return
        r < 0.5f -> {
            val h = r * (1f - CircleKappa)
            cubicTo(
                vx + h * inX,
                vy + h * inY,
                vx + h * outX,
                vy + h * outY,
                vx + r * outX,
                vy + r * outY,
            )
        }
        u == 0f -> addPureG2Corner(vx, vy, t, inX, inY, outX, outY)
        else -> addBlendedCorner(vx, vy, t, u, inX, inY, outX, outY)
    }
}

private fun Path.addPureG2Corner(
    vx: Float,
    vy: Float,
    t: Float,
    inX: Float,
    inY: Float,
    outX: Float,
    outY: Float,
) {
    val c1a = t * BezierEdgeA
    val c2a = t * BezierEdgeB
    val jHigh = t * BezierJoinY
    val jLow = t * BezierJoinX
    val mHigh = t * BezierMidY
    val mLow = t * BezierMidX

    cubicTo(
        vx + c1a * inX,
        vy + c1a * inY,
        vx + c2a * inX,
        vy + c2a * inY,
        vx + jHigh * inX + jLow * outX,
        vy + jHigh * inY + jLow * outY,
    )
    cubicTo(
        vx + mHigh * inX + mLow * outX,
        vy + mHigh * inY + mLow * outY,
        vx + mLow * inX + mHigh * outX,
        vy + mLow * inY + mHigh * outY,
        vx + jLow * inX + jHigh * outX,
        vy + jLow * inY + jHigh * outY,
    )
    cubicTo(
        vx + c2a * outX,
        vy + c2a * outY,
        vx + c1a * outX,
        vy + c1a * outY,
        vx + t * outX,
        vy + t * outY,
    )
}

private fun Path.addBlendedCorner(
    vx: Float,
    vy: Float,
    t: Float,
    u: Float,
    inX: Float,
    inY: Float,
    outX: Float,
    outY: Float,
) {
    val c1a = t * lerp(BezierEdgeA, ArcSeg1C1X, u)
    val c2a = t * lerp(BezierEdgeB, ArcSeg1C2X, u)
    val c2b = t * lerp(0f, ArcSeg1C2Y, u)
    val jHigh = t * lerp(BezierJoinY, ArcJoinHigh, u)
    val jLow = t * lerp(BezierJoinX, ArcJoinLow, u)
    val handleRatio = lerp(G2JoinHandleRatio, 1f, u)
    val mHigh = jHigh + handleRatio * (jHigh - c2a)
    val mLow = jLow + handleRatio * (jLow - c2b)

    cubicTo(
        vx + c1a * inX,
        vy + c1a * inY,
        vx + c2a * inX + c2b * outX,
        vy + c2a * inY + c2b * outY,
        vx + jHigh * inX + jLow * outX,
        vy + jHigh * inY + jLow * outY,
    )
    cubicTo(
        vx + mHigh * inX + mLow * outX,
        vy + mHigh * inY + mLow * outY,
        vx + mLow * inX + mHigh * outX,
        vy + mLow * inY + mHigh * outY,
        vx + jLow * inX + jHigh * outX,
        vy + jLow * inY + jHigh * outY,
    )
    cubicTo(
        vx + c2b * inX + c2a * outX,
        vy + c2b * inY + c2a * outY,
        vx + c1a * outX,
        vy + c1a * outY,
        vx + t * outX,
        vy + t * outY,
    )
}

object ZetaCorner {
    val Micro = 4.dp
    val Compact = 6.dp
    val Control = 8.dp
    val Nested = 12.dp
    val Card = 16.dp
    val Surface = 20.dp
    val Panel = 24.dp
    val Sheet = 32.dp
}
