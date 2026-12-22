package com.dzshzx.zeta.ui.layout

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.coerceAtLeast
import androidx.compose.ui.unit.dp
import androidx.window.layout.FoldingFeature
import androidx.window.layout.WindowInfoTracker

/** 系统原始密度，不随「界面缩放」变；由 ZetaTheme 提供，没提供时按当前 LocalDensity 算。 */
val LocalPlatformDensity: ProvidableCompositionLocal<Density?> = staticCompositionLocalOf { null }

/** 三维自适应窗口布局上下文（宽档 × 高档 × 折叠铰链姿态）；由 ZetaTheme 提供，测试可直接覆写。 */
val LocalWindowLayout: ProvidableCompositionLocal<ZetaWindowLayout?> = compositionLocalOf { null }

private val WideScreenMinWidth = 600.dp
private val ExpandedScreenMinWidth = 840.dp
private val CompactScreenMaxHeight = 480.dp
private val ExpandedScreenMinHeight = 900.dp

private val WideContentMaxWidth = 800.dp

enum class WidthClass {
    Compact,
    Medium,
    Expanded,
}

enum class HeightClass {
    Compact,
    Medium,
    Expanded,
}

sealed interface FoldPosture {
    data object Flat : FoldPosture

    /** 纵向铰链半折/展开分屏姿态：左栏贴齐物理铰链左缘。 */
    @Immutable data class BookPosture(val hingeBoundsPx: IntRect) : FoldPosture

    /** 横向铰链半折悬停姿态。 */
    @Immutable data class TabletopPosture(val hingeBoundsPx: IntRect) : FoldPosture
}

@Immutable
data class ZetaWindowLayout(
    val widthDp: Dp,
    val heightDp: Dp,
    val widthClass: WidthClass,
    val heightClass: HeightClass,
    val posture: FoldPosture = FoldPosture.Flat,
) {
    val isWide: Boolean
        get() = widthClass != WidthClass.Compact

    /** 手机横屏 / 半屏分屏紧凑高度（`<480dp`）：启用紧凑单行策略彻底防输入栏与消息区坍塌（P0-10）。 */
    val isLandscapeCompact: Boolean
        get() = heightClass == HeightClass.Compact

    /** 真平板 / 展开折叠屏双栏（宽 `>=840dp` 且高 `>=480dp`）：启用常驻可折左侧会话栏。 */
    val supportsPermanentSidePane: Boolean
        get() = widthClass == WidthClass.Expanded && heightClass != HeightClass.Compact
}

fun classifyWidth(widthDp: Dp): WidthClass =
    when {
        widthDp < WideScreenMinWidth -> WidthClass.Compact
        widthDp < ExpandedScreenMinWidth -> WidthClass.Medium
        else -> WidthClass.Expanded
    }

fun classifyHeight(heightDp: Dp): HeightClass =
    when {
        heightDp < CompactScreenMaxHeight -> HeightClass.Compact
        heightDp < ExpandedScreenMinHeight -> HeightClass.Medium
        else -> HeightClass.Expanded
    }

fun classifyFoldPosture(
    isVerticalHinge: Boolean,
    isSeparating: Boolean,
    isHalfOpened: Boolean,
    boundsPx: IntRect,
): FoldPosture {
    if (!isSeparating && !isHalfOpened) return FoldPosture.Flat
    return if (isVerticalHinge) FoldPosture.BookPosture(boundsPx)
    else FoldPosture.TabletopPosture(boundsPx)
}

internal fun classifyFoldPosture(features: List<FoldingFeature>): FoldPosture {
    val active =
        features.firstOrNull {
            it.isSeparating || it.state == FoldingFeature.State.HALF_OPENED
        } ?: return FoldPosture.Flat
    val b = active.bounds
    return classifyFoldPosture(
        isVerticalHinge = active.orientation == FoldingFeature.Orientation.VERTICAL,
        isSeparating = active.isSeparating,
        isHalfOpened = active.state == FoldingFeature.State.HALF_OPENED,
        boundsPx = IntRect(b.left, b.top, b.right, b.bottom),
    )
}

fun resolveZetaWindowLayout(
    widthPx: Int,
    heightPx: Int,
    density: Density,
    posture: FoldPosture = FoldPosture.Flat,
): ZetaWindowLayout {
    val widthDp = with(density) { widthPx.coerceAtLeast(0).toDp() }
    val heightDp = with(density) { heightPx.coerceAtLeast(0).toDp() }
    return ZetaWindowLayout(
        widthDp = widthDp,
        heightDp = heightDp,
        widthClass = classifyWidth(widthDp),
        heightClass = classifyHeight(heightDp),
        posture = posture,
    )
}

/** 宽度 [widthPx] 像素的窗口按密度 [density] 换算后够不够宽屏。 */
fun isWideScreen(widthPx: Int, density: Density): Boolean =
    classifyWidth(with(density) { widthPx.toDp() }) != WidthClass.Compact

/**
 * 读取当前窗口三维布局信息：优先读 [LocalWindowLayout]（由 `ZetaTheme` 经 [rememberTrackedWindowLayout] 提供，
 * 或由测试注入），未提供时按 `LocalWindowInfo.containerSize` 与系统密度实时计算。
 */
@Composable
fun rememberWindowLayout(): ZetaWindowLayout {
    LocalWindowLayout.current?.let {
        return it
    }
    val density = LocalPlatformDensity.current ?: LocalDensity.current
    val size = LocalWindowInfo.current.containerSize
    return remember(size, density) {
        resolveZetaWindowLayout(size.width, size.height, density)
    }
}

/**
 * 订阅 `WindowInfoTracker` 折叠铰链特征并结合系统密度计算实时 [ZetaWindowLayout]；非 Activity 或测试环境安全降级为
 * [FoldPosture.Flat]。
 */
@Composable
fun rememberTrackedWindowLayout(platformDensity: Density): ZetaWindowLayout {
    val context = LocalContext.current
    val activity = remember(context) { context.findActivityOrNull() }
    var posture by remember(activity) { mutableStateOf<FoldPosture>(FoldPosture.Flat) }
    LaunchedEffect(activity) {
        if (activity == null) {
            posture = FoldPosture.Flat
            return@LaunchedEffect
        }
        runCatching {
            WindowInfoTracker.getOrCreate(activity).windowLayoutInfo(activity).collect { info ->
                val folds = info.displayFeatures.filterIsInstance<FoldingFeature>()
                posture = classifyFoldPosture(folds)
            }
        }
            .onFailure { posture = FoldPosture.Flat }
    }
    val size = LocalWindowInfo.current.containerSize
    return remember(size, platformDensity, posture) {
        resolveZetaWindowLayout(size.width, size.height, platformDensity, posture)
    }
}

private tailrec fun Context.findActivityOrNull(): Activity? =
    when (this) {
        is Activity -> this
        is ContextWrapper -> baseContext.findActivityOrNull()
        else -> null
    }

/** 当前窗口是不是宽屏。用系统密度换算窗口宽度：界面缩放改了 LocalDensity 后，同一个窗口的判断不跟着翻转（不然调大缩放会让平板突然变成手机排版）。 窗口尺寸变了会重新算。 */
@Composable fun rememberIsWideScreen(): Boolean = rememberWindowLayout().isWide

/** 宽屏上把内容限制在 800dp 宽的居中一栏时，左右各要留多宽。窄屏或可用宽度不到 800dp 时为 0。 */
internal fun wideSidePadding(wide: Boolean, available: Dp): Dp =
    if (wide) ((available - WideContentMaxWidth) / 2).coerceAtLeast(0.dp) else 0.dp

/**
 * 计算宽屏时左右该留的空白 `sidePadding` 并交给 [content]。列表本身仍是全宽，调用方把它加到列表内容的左右内边距上：
 * 两侧空白处也能拖动列表，没有滚不动的死区。[fillMaxHeight] 为 false 时仅撑满宽度，用于底栏等按自身高度排布的槽位。
 */
@Composable
fun WidePageContent(
    modifier: Modifier = Modifier,
    fillMaxHeight: Boolean = true,
    content: @Composable (sidePadding: Dp) -> Unit,
) {
    val wide = rememberIsWideScreen()
    val sized = if (fillMaxHeight) modifier.fillMaxSize() else modifier.fillMaxWidth()
    BoxWithConstraints(sized) { content(wideSidePadding(wide, maxWidth)) }
}
