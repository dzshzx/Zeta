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

/** [tone] 的颜色。不在组合里（只拿得到配色对象）时用这个。 */
fun statusColor(tone: StatusTone, colors: Colors): Color =
    when (tone) {
        StatusTone.Running -> colors.primary
        StatusTone.Success -> colors.success
        StatusTone.Error -> colors.error
        StatusTone.Warning,
        StatusTone.AwaitingUser -> warningColor(colors)
        StatusTone.Neutral -> colors.onSurfaceVariantActions
        StatusTone.Disabled -> colors.disabledOnSecondaryVariant
        StatusTone.UserControl -> colors.accentPurple
    }

/** [tone] 在当前配色下的颜色。 */
@Composable fun statusColor(tone: StatusTone): Color = statusColor(tone, MiuixTheme.colorScheme)

/** [tone] 的颜色；[tone] 为 null（这个状态不上色）时用 [plain]。 */
@Composable
fun statusColor(tone: StatusTone?, plain: Color): Color = tone?.let { statusColor(it) } ?: plain

/** 警告色。Miuix 的配色里没有「警告」这一槽：深色下用 Eta 的琥珀黄，浅色下黄色在白底上字读不清，换成压暗的琥珀色（白底上约 4.9:1）。 文字、图标、圆环、淡底都用这一个。 */
private fun warningColor(colors: Colors): Color =
    if (colors.isDark) WarningOnDark else WarningOnLight

private val WarningOnDark = Color(0xFFF9AB00)
private val WarningOnLight = Color(0xFFA36200)
