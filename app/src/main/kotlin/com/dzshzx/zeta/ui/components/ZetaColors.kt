package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import kotlin.math.abs
import top.yukonga.miuix.kmp.theme.Colors

val Colors.isDark: Boolean
    get() = surface.luminance() < 0.5f

/** 成功色：Miuix 的配色里没有这一槽。出错直接用 Miuix 的 `error`。 */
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
    get() = onBackground.copy(alpha = ZetaAlpha.Disabled)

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

/** 代码语法高亮色板（随深浅色主题切换）：关键词、字符串、注释、数字、类型、函数、注解与代码行跳转标亮底色。 */
val Colors.syntaxKeyword: Color
    get() = if (isDark) Color(0xFFC792EA) else Color(0xFF8E24AA)

val Colors.syntaxString: Color
    get() = if (isDark) Color(0xFF98C379) else Color(0xFF2E7D32)

val Colors.syntaxComment: Color
    get() = if (isDark) Color(0xFF7F8999) else Color(0xFF6B7280)

val Colors.syntaxNumber: Color
    get() = if (isDark) Color(0xFFE5A164) else Color(0xFFC25E00)

val Colors.syntaxType: Color
    get() = if (isDark) Color(0xFF61AFEF) else Color(0xFF0B63CE)

val Colors.syntaxFunction: Color
    get() = if (isDark) Color(0xFF56B6C2) else Color(0xFF00796B)

val Colors.syntaxAnnotation: Color
    get() = if (isDark) Color(0xFFE5C07B) else Color(0xFF9A6700)

val Colors.codeLineHighlight: Color
    get() = tintFill(primary, if (isDark) 0.22f else 0.14f)

val Colors.codeLineHighlightBar: Color
    get() = primary.copy(alpha = if (isDark) 0.85f else 0.75f)

/**
 * HyperOS 4.0 轻量半透明陶瓷表面色板（94%–98% 校准高透光 + 定向顶部高光描边；零实时模糊采样，守住 120Hz 滚动帧率）。 二级叠层菜单保持 100%
 * 不透明以防双层叠透；底部面板与对话框锁定浅色霜白 98% (#F2F3F5) / 深色曜石黑 96% (#1C1C1E)， 内卡浅色 95% 白 / 深色 #2C2C2E。
 */
val Colors.solidCapsuleFill: Color
    get() = if (isDark) Color(0xF0242426) else Color(0xF5FFFFFF)

val Colors.solidSearchCapsuleFill: Color
    get() = if (isDark) Color(0xF0363638) else Color(0xF5ECEEEF)

val Colors.solidFloatPanelFill: Color
    get() = if (isDark) Color(0xF0242426) else Color(0xF5FFFFFF)

val Colors.solidSecondaryPopupFill: Color
    get() = if (isDark) Color(0xFF2C2C2E) else Color(0xFFFFFFFF)

val Colors.solidPanelFill: Color
    get() = if (isDark) Color(0xF51C1C1E) else Color(0xFAF2F3F5)

val Colors.solidPanelCardFill: Color
    get() = if (isDark) Color(0xFF2C2C2E) else Color(0xF2FFFFFF)

val Colors.solidStroke: Color
    get() = onSurface.copy(alpha = if (isDark) 0.16f else 0.10f)

val Colors.solidPanelStroke: Color
    get() = onSurface.copy(alpha = if (isDark) 0.18f else 0.10f)

/** 定向描边渐变起止色：深色用顶部受光白高光（22% → 6%）在 OLED 黑底拉开陶瓷边；浅色用克制冷灰细边（8% → 15%）防白边融进 #F7F7F7 底色。 */
val Colors.specularRimTop: Color
    get() = if (isDark) Color(0x38FFFFFF) else Color(0x14000000)

val Colors.specularRimBottom: Color
    get() = if (isDark) Color(0x0FFFFFFF) else Color(0x26000000)

/** 浮层表面 2%–4% 纵向陶瓷光泽微渐变起止色。 */
val Colors.surfaceSheenTop: Color
    get() = if (isDark) Color(0xF22C2C2E) else Color(0xFAFFFFFF)

val Colors.surfaceSheenBottom: Color
    get() = if (isDark) Color(0xF0242426) else Color(0xF2F7F8FA)

/** 全屏看图、虚拟屏与媒体预览的纯黑遮罩底色及其浅色前景（统一收口裸 Color.Black / Color.White）。 */
val Colors.mediaScrim: Color
    get() = Color.Black

val Colors.onMediaScrim: Color
    get() = Color.White

val Colors.onMediaScrimSecondary: Color
    get() = Color.White.copy(alpha = 0.78f)

/** 数字助理唤醒边缘流光与语音声波的专属光谱色（集中登记在此，避免业务文件分散硬编码色值）。 */
internal object AssistantGlowColors {
    val Sky = Color(0xFF60A5FA)
    val Violet = Color(0xFFA78BFA)
    val Rose = Color(0xFFF472B6)
    val Amber = Color(0xFFFBBF24)
    val Cream = Color(0xFFFFF3DC)
    val PowerKeyInner = Color(0xFF93C5FD)
    val PowerKeyMid = Color(0xFFC4B5FD)
    val StreakHeadCenter = Color(0xFFFFF8EB)
    val FieldBlue = Color(0xFF4F8BFF)
    val FieldPink = Color(0xFFFF7AC6)
    val FieldPeach = Color(0xFFFFE4B5)
}
