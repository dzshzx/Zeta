package com.dzshzx.zeta.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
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

/** 浅的一档（8%）：小胶囊、下拉胶囊、输入栏的圆按钮、代码块和行内代码的底。 */
val Colors.fill8: Color
    get() = onBackground.copy(alpha = 0.08f)

/** 深的一档（16%），代码块的描边、分隔。 */
val Colors.fill16: Color
    get() = onBackground.copy(alpha = 0.16f)

/** 文字选中、查找命中的高亮：主题色的淡底。 */
val Colors.textHighlight: Color
    get() = primary.copy(alpha = 0.3f)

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

/** 文件改动里新增行的字：浅色下和成功的字同一档深绿，深色下比 [success] 亮一点，铺在绿色淡底上也读得清。 */
val Colors.diffAdded: Color
    get() = if (isDark) Color(0xFF5BC27A) else Color(0xFF1E8E3E)

/** 模拟点按、滑动的指示色（照 Eta 偏科技感的蓝）：盖在别的应用上、由原生 View 画，不随 Zeta 的主题变。 */
val GestureIndicatorColor = Color(0xFF2879FB)
