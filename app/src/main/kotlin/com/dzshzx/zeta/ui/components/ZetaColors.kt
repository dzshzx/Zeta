package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import kotlin.math.abs
import top.yukonga.miuix.kmp.theme.Colors

val Colors.isDark: Boolean
    get() = surface.luminance() < 0.5f

/** 成功色（照 Eta 的 StatusSuccess）：Miuix 的配色里没有这一槽。出错直接用 Miuix 的 `error`。 */
val Colors.success: Color
    get() = SuccessGreen

private val SuccessGreen = Color(0xFF34A853)

// 半透明的中性底：盖在任何底色上都只压暗（深色下提亮）一点，用于输入栏里的小块、代码块、引用条这类浅浅的填充。
// Miuix 的配色里只有实色的容器色，这几档按正文色的透明度给。

val Colors.fill8: Color
    get() = onBackground.copy(alpha = 0.08f)

val Colors.tonalFill: Color
    get() = onBackground.copy(alpha = if (isDark) TonalDarkAlpha else TonalLightAlpha)

private const val TonalDarkAlpha = 36f / 255f
private const val TonalLightAlpha = 15f / 255f

val Colors.disabledOnTonalFill: Color
    get() = onBackground.copy(alpha = DisabledTonalAlpha)

val Colors.fieldPlaceholder: Color
    get() =
        onBackground.copy(
            alpha = if (isDark) FieldPlaceholderDarkAlpha else FieldPlaceholderLightAlpha,
        )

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

val Colors.fill16: Color
    get() = onBackground.copy(alpha = 0.16f)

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

private fun luma(color: Color): Float =
    0.299f * color.red + 0.587f * color.green + 0.114f * color.blue

private const val MinLumaGap = 0.05f

/** 强调紫：重要提示块、用户接管态等要和主题蓝区分时用。Miuix 的配色里没有这一槽。 */
val Colors.accentPurple: Color
    get() = Color(0xFF8C5CF5)

/** 用户消息的气泡：浅淡的蓝灰，和回答的白底分开。Miuix 没有对应的槽（聊天气泡是 Zeta 自己画的）。 */
val Colors.userBubble: Color
    get() = if (isDark) Color(0xFF202634) else Color(0xFFEEF2FA)

/** 文件改动里新增行的字：浅色下就是成功的字色（[statusTextColor]），深色下比 [success] 亮一点，铺在绿色淡底上也读得清。 */
val Colors.diffAdded: Color
    get() = if (isDark) Color(0xFF5BC27A) else statusTextColor(StatusTone.Success, this)

val GestureIndicatorColor = Color(0xFF2879FB)

/** 子代理头像的颜色只区分身份，同一代理在浅色、深色下保持同色相。 */
internal val agentAvatarColors =
    listOf(
        Color(0xFFFFAC4D),
        Color(0xFFF672A7),
        Color(0xFF519AFF),
        Color(0xFFFF666B),
        Color(0xFF4BBDD1),
        Color(0xFF9583BE),
        Color(0xFF59DAB1),
        Color(0xFF8CDB67),
        Color(0xFFFFCF20),
        Color(0xFFAC88FA),
        Color(0xFFC8BAE2),
    )
