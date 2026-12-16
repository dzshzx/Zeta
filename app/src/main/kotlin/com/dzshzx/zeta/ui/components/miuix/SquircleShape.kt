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
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.toRect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.DrawStyle
import androidx.compose.ui.graphics.drawscope.Fill
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.squircle.squircleClip
import top.yukonga.miuix.kmp.squircle.squircleSurface

/**
 * 硬件解析圆角形状，支持四角等半径与四角独立半径（遵循布局方向 RTL 翻转）。统一输出 [Outline.Rounded]，走 GPU 原生圆角裁切与 `CircularRRectOp`，避免
 * `Outline.Generic(Path)` 在滚动和动画期间每帧触发 CPU 软件蒙版光栅化与纹理上传。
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
        return roundedOutline(size, tl, tr, br, bl)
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
            roundedOutline(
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

private fun roundedOutline(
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
    return Outline.Rounded(
        RoundRect(
            rect = size.toRect(),
            topLeft = CornerRadius(tl),
            topRight = CornerRadius(tr),
            bottomRight = CornerRadius(br),
            bottomLeft = CornerRadius(bl),
        ),
    )
}

/** 圆角表面填充：`LocalSquircleEnabled` 关闭时走硬件解析圆角，与 Miuix `Card` 回退路径一致。 */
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
    @Suppress("UNUSED_PARAMETER") path: Path? = null,
) {
    if (size.width <= 0f || size.height <= 0f) return
    val r = cornerRadius.coerceIn(0f, minOf(size.width, size.height) / 2f)
    drawRoundRect(
        color = color,
        topLeft = topLeft,
        size = size,
        cornerRadius = CornerRadius(r),
        alpha = alpha,
        style = style,
    )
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
        val rtl = layoutDirection == LayoutDirection.Rtl
        val tl = if (rtl) topEnd else topStart
        val tr = if (rtl) topStart else topEnd
        val br = if (rtl) bottomStart else bottomEnd
        val bl = if (rtl) bottomEnd else bottomStart
        return roundedOutline(size, tl, tr, br, bl)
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
