package com.dzshzx.zeta.ui.components

import android.graphics.Paint
import android.graphics.Rect
import android.graphics.Typeface
import android.os.LocaleList
import androidx.collection.LruCache
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFontFamilyResolver
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontSynthesis
import androidx.compose.ui.text.intl.LocaleList as ComposeLocaleList
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.isSpecified
import kotlin.math.ceil

/**
 * 字体排版的单一共享度量快照（相对基线，单位 px）：
 * - [fontMetricsCenter] = `(ascent + descent) / 2f`：供 [FirstLineAlignedRow]、`MarkdownList` 与
 *   `MarkdownMathViews`（`PlaceholderVerticalAlign.TextCenter` 精确逆运算）唯一共用，与
 *   [EditorialLineHeightStyle] 下的行盒中线数学恒等，绝不混用探针字形墨迹；
 * - [opticalInkCenter] / [inkTop] / [inkBottom]：经真实字形探针（CJK + 西文上下伸）测得的光学墨迹包络，专供
 *   [InlineCodeBackdrop] 锚定与包裹行内代码/底块胶囊。
 */
@Immutable
internal data class TextLineMetricsSnapshot(
    val ascent: Float,
    val descent: Float,
    val fontMetricsCenter: Float,
    val naturalLineHeight: Float,
    val opticalInkCenter: Float,
    val inkTop: Float,
    val inkBottom: Float,
) {
    /** 给定样式在未测量时的回退单行行高（px）：优先用显式 `lineHeight`，否则退回字体自然行高。 */
    fun fallbackLineHeightPx(style: TextStyle, density: Density): Float =
        if (style.lineHeight.isSpecified) {
            with(density) { style.lineHeight.toPx() }.coerceAtLeast(naturalLineHeight)
        } else {
            naturalLineHeight
        }

    /** 与 [EditorialLineHeightStyle]（`Alignment.Center`）严格一致的回退首行基线位置（相对行顶，px）。 */
    fun fallbackBaselinePx(lineHeightPx: Float): Float = lineHeightPx / 2f - fontMetricsCenter

    /** 由实测首行基线换算首行光学中线（相对行顶，px）。 */
    fun opticalCenterFromBaselinePx(baselinePx: Float): Float = baselinePx + fontMetricsCenter
}

private data class TextLineMetricsKey(
    val typeface: Typeface?,
    val sizePxBits: Int,
    val localeTags: String,
)

private val MetricsCache = LruCache<TextLineMetricsKey, TextLineMetricsSnapshot>(64)

private data class OrderedMarkerWidthKey(
    val typeface: Typeface?,
    val sizePxBits: Int,
    val letterSpacingEmBits: Int,
    val fontFeatureSettings: String,
    val localeTags: String,
    val maxDigits: Int,
)

private val OrderedMarkerWidthCache = LruCache<OrderedMarkerWidthKey, Float>(32)

private const val FALLBACK_ASCENT_INK_RATIO = 0.82f
private const val FALLBACK_DESCENT_INK_RATIO = 0.80f
private const val MAX_VALID_GLYPH_HEIGHT_RATIO = 2.2f
private const val LATIN_ENVELOPE_PROBE = "Hgpqy()/"
private const val CJK_PRIMARY_PROBE = "国"
private const val CJK_SECONDARY_PROBE = "中"
private const val LATIN_CAP_PROBE = "H"

/** 按 `(typeface, sizePx, localeTags)` 查/测并缓存字体度量；绝不强引用 `FontFamily.Resolver` 或 `Context`。 */
internal fun measureTextLineMetrics(
    typeface: Typeface?,
    sizePx: Float,
    localeTags: String = "",
): TextLineMetricsSnapshot {
    val safeSizePx = if (sizePx.isFinite() && sizePx > 0f) sizePx else 1f
    val resolvedLocaleTags = localeTags.ifEmpty { LocaleList.getDefault().toLanguageTags() }
    val key = TextLineMetricsKey(typeface, safeSizePx.toRawBits(), resolvedLocaleTags)
    MetricsCache[key]?.let {
        return it
    }
    val paint =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            textSize = safeSizePx
            if (typeface != null) this.typeface = typeface
            if (localeTags.isNotEmpty()) {
                textLocales = LocaleList.forLanguageTags(localeTags)
            }
        }
    val fm = paint.fontMetrics
    val ascent = fm.ascent
    val descent = fm.descent
    val fontMetricsCenter = (ascent + descent) / 2f
    val naturalLineHeight = (descent - ascent).coerceAtLeast(0f)

    val rect = Rect()
    val hasPrimaryCjk =
        probeBounds(paint, CJK_PRIMARY_PROBE, requireSingleGlyph = true, safeSizePx, rect)
    val cjkTop: Float
    val cjkBottom: Float
    val hasCjk: Boolean
    if (hasPrimaryCjk) {
        cjkTop = rect.top.toFloat()
        cjkBottom = rect.bottom.toFloat()
        hasCjk = true
    } else if (
        probeBounds(paint, CJK_SECONDARY_PROBE, requireSingleGlyph = true, safeSizePx, rect)
    ) {
        cjkTop = rect.top.toFloat()
        cjkBottom = rect.bottom.toFloat()
        hasCjk = true
    } else {
        cjkTop = 0f
        cjkBottom = 0f
        hasCjk = false
    }

    val opticalInkCenter =
        when {
            hasCjk -> (cjkTop + cjkBottom) / 2f
            probeBounds(paint, LATIN_CAP_PROBE, requireSingleGlyph = true, safeSizePx, rect) ->
                (rect.top + rect.bottom) / 2f
            else -> fontMetricsCenter
        }

    var inkTop: Float
    var inkBottom: Float
    if (probeBounds(paint, LATIN_ENVELOPE_PROBE, requireSingleGlyph = false, safeSizePx, rect)) {
        inkTop = rect.top.toFloat()
        inkBottom = rect.bottom.toFloat()
    } else {
        inkTop = ascent * FALLBACK_ASCENT_INK_RATIO
        inkBottom = descent * FALLBACK_DESCENT_INK_RATIO
    }
    if (hasCjk) {
        inkTop = minOf(inkTop, cjkTop)
        inkBottom = maxOf(inkBottom, cjkBottom)
    }

    return TextLineMetricsSnapshot(
            ascent = ascent,
            descent = descent,
            fontMetricsCenter = fontMetricsCenter,
            naturalLineHeight = naturalLineHeight,
            opticalInkCenter = opticalInkCenter,
            inkTop = inkTop,
            inkBottom = inkBottom,
        )
        .also { MetricsCache.put(key, it) }
}

private fun probeBounds(
    paint: Paint,
    sample: String,
    requireSingleGlyph: Boolean,
    sizePx: Float,
    out: Rect,
): Boolean {
    if (requireSingleGlyph && !paint.hasGlyph(sample)) return false
    paint.getTextBounds(sample, 0, sample.length, out)
    val height = out.height()
    return !out.isEmpty &&
        out.top < 0 &&
        height > 0 &&
        height <= sizePx * MAX_VALID_GLYPH_HEIGHT_RATIO
}

/**
 * 按 `(typeface, sizePx, letterSpacing, fontFeatureSettings, localeTags, maxDigits)`
 * 测量并缓存有序序号槽宽（px）。
 */
internal fun measureOrderedMarkerWidthPx(
    typeface: Typeface?,
    sizePx: Float,
    letterSpacingPx: Float = 0f,
    fontFeatureSettings: String = "",
    localeTags: String = "",
    maxDigits: Int,
): Float {
    val safeSizePx = if (sizePx.isFinite() && sizePx > 0f) sizePx else 1f
    val safeDigits = maxDigits.coerceAtLeast(1)
    val letterSpacingEm =
        if (letterSpacingPx.isFinite() && safeSizePx > 0f) letterSpacingPx / safeSizePx else 0f
    val resolvedLocaleTags = localeTags.ifEmpty { LocaleList.getDefault().toLanguageTags() }
    val key =
        OrderedMarkerWidthKey(
            typeface = typeface,
            sizePxBits = safeSizePx.toRawBits(),
            letterSpacingEmBits = letterSpacingEm.toRawBits(),
            fontFeatureSettings = fontFeatureSettings,
            localeTags = resolvedLocaleTags,
            maxDigits = safeDigits,
        )
    OrderedMarkerWidthCache[key]?.let {
        return it
    }
    val paint =
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            textSize = safeSizePx
            if (typeface != null) this.typeface = typeface
            if (letterSpacingEm != 0f) this.letterSpacing = letterSpacingEm
            if (fontFeatureSettings.isNotEmpty()) this.fontFeatureSettings = fontFeatureSettings
            if (localeTags.isNotEmpty()) {
                textLocales = LocaleList.forLanguageTags(localeTags)
            }
        }
    val sample = "0".repeat(safeDigits) + "."
    return ceil(paint.measureText(sample)).also { OrderedMarkerWidthCache.put(key, it) }
}

/** 读取对当前组合生效的 locale 标签：优先样式显式指定的 [TextStyle.localeList]，否则跟随应用/系统配置语言。 */
@Composable
internal fun rememberEffectiveLocaleTags(style: TextStyle): String {
    val explicit = style.localeList?.toTagsString().orEmpty()
    if (explicit.isNotEmpty()) return explicit
    val configTags = LocalConfiguration.current.locales.toLanguageTags()
    return configTags.ifEmpty { LocaleList.getDefault().toLanguageTags() }
}

/** 解析 [style] 的字体与字号并记忆 [TextLineMetricsSnapshot]（仅随 `typeface`、`textPx` 与生效语言变化，不随颜色/修饰抖动）。 */
@Composable
internal fun rememberTextLineMetrics(style: TextStyle): TextLineMetricsSnapshot {
    val density = LocalDensity.current
    val resolver = LocalFontFamilyResolver.current
    val fallbackSize = ZetaType.Body.fontSize
    val typeface =
        resolver
            .resolve(
                fontFamily = style.fontFamily ?: FontFamily.Default,
                fontWeight = style.fontWeight ?: ZetaFontWeight.Body,
                fontStyle = style.fontStyle ?: FontStyle.Normal,
                fontSynthesis = style.fontSynthesis ?: FontSynthesis.All,
            )
            .value as? Typeface
    val textPx =
        with(density) {
            (if (style.fontSize.isSpecified) style.fontSize else fallbackSize).toPx()
        }
    val localeTags = rememberEffectiveLocaleTags(style)
    return remember(typeface, textPx, localeTags) {
        measureTextLineMetrics(typeface, textPx, localeTags)
    }
}

internal fun ComposeLocaleList.toTagsString(): String = joinToString(",") { it.toLanguageTag() }

/**
 * 按像素给出内联占位尺寸。Compose 把占位的 sp 经同一个 [Density] 的 toPx 换回像素（Android 14 起是非线性的字号换算）， toSp
 * 正是它的逆运算，往返不失真；按 density × fontScale 线性折算反而会在大字号下对不上。
 */
internal fun Density.pxPlaceholder(
    widthPx: Float,
    heightPx: Float,
    align: PlaceholderVerticalAlign,
): Placeholder = Placeholder(widthPx.toSp(), heightPx.toSp(), align)
