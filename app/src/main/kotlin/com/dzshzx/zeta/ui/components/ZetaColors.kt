package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import kotlin.math.abs
import top.yukonga.miuix.kmp.theme.Colors

/** 当前配色是不是深色：Miuix 自己也按页面底色的亮度判断（MiuixTheme 里的 isDark）。 */
val Colors.isDark: Boolean
    get() = surface.luminance() < 0.5f

/** 成功色（照 Eta 的 StatusSuccess）：Miuix 的配色里没有这一槽。出错直接用 Miuix 的 `error`。 */
val Colors.success: Color
    get() = SuccessGreen

private val SuccessGreen = Color(0xFF34A853)

// 半透明的中性底：盖在任何底色上都只压暗（深色下提亮）一点，用于输入栏里的小块、代码块、引用条这类浅浅的填充。
// Miuix 的配色里只有实色的容器色，这几档按正文色的透明度给。

/** 浅的一档（8%）：侧栏卡片提亮、细描边和行内代码的底。 */
val Colors.fill8: Color
    get() = onBackground.copy(alpha = 0.08f)

/**
 * 控件与占位用的半透明中性底（照 Miuix 玻璃按钮的 tonal 比例：浅色 15/255 ≈ 6%、深色 36/255 ≈ 14%）：
 * 叠在纯黑页、卡片或玻璃面板上都自动拉开一档，不会贴色也不会在深色纯黑底上隐身。
 */
val Colors.tonalFill: Color
    get() = onBackground.copy(alpha = if (isDark) TonalDarkAlpha else TonalLightAlpha)

private const val TonalDarkAlpha = 36f / 255f
private const val TonalLightAlpha = 15f / 255f

/** 置灰中性底（[tonalFill]）上的禁用前景色：去蓝退回中性灰后统一用 40% 正文色，深浅色对比度均约 2.8–3.0:1，既能看清字又一眼分出不可点。 */
val Colors.disabledOnTonalFill: Color
    get() = onBackground.copy(alpha = DisabledTonalAlpha)

/** 输入框占位提示色：深浅色均维持约 3.6–3.9:1 对比度，比正文柔和但在浅灰/深灰玻璃底或页面框底上仍能一眼读清。 */
val Colors.fieldPlaceholder: Color
    get() =
        onBackground.copy(
            alpha = if (isDark) FieldPlaceholderDarkAlpha else FieldPlaceholderLightAlpha,
        )

/** 危险按钮禁用时的红字：深浅色保持相近对比度，弱于可用态同时仍可清晰辨认。 */
val Colors.disabledDestructiveText: Color
    get() =
        statusTextColor(StatusTone.Error, this)
            .copy(
                alpha = if (isDark) DisabledDestructiveDarkAlpha else DisabledDestructiveLightAlpha,
            )

private const val DisabledTonalAlpha = 0.40f
private const val FieldPlaceholderLightAlpha = 0.48f
private const val FieldPlaceholderDarkAlpha = 0.55f
private const val DisabledDestructiveDarkAlpha = 0.52f
private const val DisabledDestructiveLightAlpha = 0.50f

/** 深的一档（16%），代码块的描边、分隔。 */
val Colors.fill16: Color
    get() = onBackground.copy(alpha = 0.16f)

/** 文字选中、查找命中的高亮：主题色的淡底。 */
val Colors.textHighlight: Color
    get() = primary.copy(alpha = 0.3f)

/**
 * [color]（状态色、强调色）铺成淡底：[alpha] 是主题色在这里取的比例，别的颜色按自己的明暗换算成同样的轻重，一排不同颜色的淡底和页面拉开的程度一样。
 * 各色同一个比例时，偏亮的警告橙在深色下比蓝、紫、青、红的淡底都亮，浅色下又比它们淡。
 */
fun Colors.tintFill(color: Color, alpha: Float): Color {
    val page = if (isDark) 0f else 1f
    val reference = abs(luma(primary) - page)
    val own = abs(luma(color) - page).coerceAtLeast(MinLumaGap)
    return color.copy(alpha = (alpha * reference / own).coerceIn(0f, 1f))
}

/** 颜色的明暗（0 到 1）：sRGB 编码值按 Rec.601 加权。淡底也是在 sRGB 编码值上按比例和页面混合，所以混出来的明暗和比例成正比。 */
private fun luma(color: Color): Float =
    0.299f * color.red + 0.587f * color.green + 0.114f * color.blue

/** 和页面明暗几乎一样的颜色（深色下的近黑、浅色下的近白）铺不出看得见的淡底，换算时按这个差算，比例不至于大到失控。 */
private const val MinLumaGap = 0.05f

// 几种强调色：文件类型、提示条、公式等要和主题蓝区分时用。Miuix 的配色里没有这些槽。
val Colors.accentBlue: Color
    get() = Color(0xFF3482FF)

val Colors.accentCyan: Color
    get() = Color(0xFF00A6C8)

val Colors.accentPurple: Color
    get() = Color(0xFF8C5CF5)

/** 用户消息的气泡：浅淡的蓝灰，和回答的白底分开。Miuix 没有对应的槽（聊天气泡是 Zeta 自己画的）。 */
val Colors.userBubble: Color
    get() = if (isDark) Color(0xFF202634) else Color(0xFFEEF2FA)

/** 文件改动里新增行的字：浅色下就是成功的字色（[statusTextColor]），深色下比 [success] 亮一点，铺在绿色淡底上也读得清。 */
val Colors.diffAdded: Color
    get() = if (isDark) Color(0xFF5BC27A) else statusTextColor(StatusTone.Success, this)

/** 模拟点按、滑动的指示色（照 Eta 偏科技感的蓝）：盖在别的应用上、由原生 View 画，不随 Zeta 的主题变。 */
val GestureIndicatorColor = Color(0xFF2879FB)
