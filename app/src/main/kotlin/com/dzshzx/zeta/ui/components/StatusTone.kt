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
    /** 进行中：在跑、在连、在回答。 */
    Running,

    /** 成功、完成、够用。 */
    Success,

    /** 出错、失败、缺失、严重。 */
    Error,

    /** 警告：快不行了、要留意（额度、上下文快满、需要登录）。 */
    Warning,

    /** 停下等用户：等你确认、暂停等你继续。 */
    AwaitingUser,

    /** 中性：没在做事、等待中、待做。 */
    Neutral,

    /** 停用：已关闭、已终止。 */
    Disabled,

    /** 用户接管：用户正在亲手操作，和运行、暂停、完成都要分得开。 */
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
        StatusTone.AwaitingUser -> WarningBright
        StatusTone.Neutral -> colors.onSurfaceVariantActions
        StatusTone.Disabled -> disabledColor(colors)
        StatusTone.UserControl -> colors.accentPurple
    }

/** [tone] 写字用的颜色：状态文字、设置行右侧的值、标题。 */
fun statusTextColor(tone: StatusTone, colors: Colors): Color =
    when (tone) {
        StatusTone.Warning,
        StatusTone.AwaitingUser -> if (colors.isDark) WarningBright else WarningTextOnLight
        StatusTone.Success -> if (colors.isDark) colors.success else SuccessTextOnLight
        else -> statusColor(tone, colors)
    }

/** [tone] 在当前配色下画图形用的颜色。 */
@Composable fun statusColor(tone: StatusTone): Color = statusColor(tone, MiuixTheme.colorScheme)

/** [tone] 在当前配色下写字用的颜色。 */
@Composable
fun statusTextColor(tone: StatusTone): Color = statusTextColor(tone, MiuixTheme.colorScheme)

/** [tone] 画图形用的颜色；[tone] 为 null（这个状态不上色）时用 [plain]。 */
@Composable
fun statusColor(tone: StatusTone?, plain: Color): Color = tone?.let { statusColor(it) } ?: plain

/** [tone] 写字用的颜色；[tone] 为 null（这个状态不上色）时用 [plain]。 */
@Composable
fun statusTextColor(tone: StatusTone?, plain: Color): Color =
    tone?.let { statusTextColor(it) } ?: plain

/**
 * 停用要比中性（[Colors.onSurfaceVariantActions]，浅色 40% 黑、深色 40% 白）更暗更淡。浅色下 Miuix 的禁用灰 #B2B2B2
 * 正好更淡；深色下它是实色 #707170，比 40% 白还亮，改用 25% 白。
 */
private fun disabledColor(colors: Colors): Color =
    if (colors.isDark) colors.onSurfaceVariantActions.copy(alpha = 0.25f)
    else colors.disabledOnSecondaryVariant

// 警告色：Miuix 的配色里没有「警告」这一槽。图形和深色下的字用亮橙；浅色下亮橙当字在白底上读不清（约 2.4:1），
// 字换成压暗的琥珀色（白底上约 4.9:1）。
private val WarningBright = Color(0xFFFF8A00)
private val WarningTextOnLight = Color(0xFFA36200)

// 成功的绿色当字在白底上只有约 3.1:1，浅色下的字换成压暗的绿（白底上约 4.2:1，和主题蓝、红字相当）。
private val SuccessTextOnLight = Color(0xFF1E8E3E)
