package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 状态的语义。各页面先把自己的状态（任务、MCP、额度、会话、悬浮层阶段……）归到其中一种，再用 [statusColor] 取色： 同一种语义在哪一页都是同一个颜色，改一种语义的颜色只改
 * [statusColor] 一处。
 *
 * 「不上色」（用所在位置的默认颜色）不是一种语义：领域映射返回 null，取色时用 [statusColor] 带默认色的那个。
 */
enum class StatusTone {
    Running,
    Success,
    Error,
    Warning,
    AwaitingUser,
    Neutral,
    Disabled,
    UserControl,
}

/**
 * [tone] 画图形用的颜色：圆点、圆环、记号、进度条、描边、淡底色。不在组合里（只拿得到配色对象）时用这个。 写字用
 * [statusTextColor]：大多数语义两者相同，只有在白底上当字看不清的颜色（浅色下的警告和成功）文字另取一个调深的。
 */
fun statusColor(tone: StatusTone, colors: Colors): Color =
    when (tone) {
        StatusTone.Running -> colors.primary
        StatusTone.Success -> colors.success
        StatusTone.Error -> colors.error
        StatusTone.Warning,
        StatusTone.AwaitingUser -> if (colors.isDark) WarningBrightDark else WarningGraphicLight
        StatusTone.Neutral -> colors.onSurfaceVariantActions
        StatusTone.Disabled -> disabledColor(colors)
        StatusTone.UserControl -> colors.accentPurple
    }

fun statusTextColor(tone: StatusTone, colors: Colors): Color =
    when (tone) {
        StatusTone.Warning,
        StatusTone.AwaitingUser -> if (colors.isDark) WarningBrightDark else WarningTextOnLight
        StatusTone.Success -> if (colors.isDark) colors.success else SuccessTextOnLight
        else -> statusColor(tone, colors)
    }

@Composable fun statusColor(tone: StatusTone): Color = statusColor(tone, MiuixTheme.colorScheme)

@Composable
fun statusTextColor(tone: StatusTone): Color = statusTextColor(tone, MiuixTheme.colorScheme)

/** [tone] 画图形用的颜色；[tone] 为 null（这个状态不上色）时用 [plain]。 */
@Composable
fun statusColor(tone: StatusTone?, plain: Color): Color = tone?.let { statusColor(it) } ?: plain

/** [tone] 写字用的颜色；[tone] 为 null（这个状态不上色）时用 [plain]。 */
@Composable
fun statusTextColor(tone: StatusTone?, plain: Color): Color =
    tone?.let { statusTextColor(it) } ?: plain

private fun disabledColor(colors: Colors): Color =
    if (colors.isDark) colors.onSurfaceVariantActions.copy(alpha = 0.25f)
    else colors.disabledOnSecondaryVariant

// 警告色：Miuix 的配色里没有「警告」这一槽。深色图形与字共用亮橙（在深色与 tint 底上 ≥ 4.5:1）；
// 浅色图形用深橙（≥ 3.0:1），文字再压暗为琥珀色（含 tint 底 ≥ 4.5:1）。
private val WarningBrightDark = Color(0xFFFF8A00)
private val WarningGraphicLight = Color(0xFFC86500)
private val WarningTextOnLight = Color(0xFF8C4D00)

private val SuccessTextOnLight = Color(0xFF137333)
