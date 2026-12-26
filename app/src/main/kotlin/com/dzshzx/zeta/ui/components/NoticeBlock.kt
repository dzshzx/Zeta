package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleShape
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.squircle.squircleBackground
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 提示块的表面：[accent] 的极淡底色加一圈同色细边。页面上的 [NoticeBlock] 和聊天里的 Markdown 提示块共用， 颜色只出现在底色、细边和图标上，正文用默认字色。
 * 底和边按 [tintFill] 换算，出错的红和警告的橙轻重一样。深色下淡底叠在分组卡的深灰上：纯黑的页面上直接铺半透明色会比旁边的卡片还暗，像个窟窿。
 */
@Composable
fun Modifier.noticeSurface(accent: Color, cornerRadius: Dp, clip: Boolean = false): Modifier {
    val colors = MiuixTheme.colorScheme
    val isDark = colors.isDark
    val tint = colors.tintFill(accent, if (isDark) 0.10f else 0.055f)
    val bg = if (isDark) tint.compositeOver(cardSurfaceColor()) else tint
    val bgMod =
        if (clip) clip(rememberSquircleShape(cornerRadius)).background(bg)
        else squircleBackground(color = bg, cornerRadius = cornerRadius)
    return bgMod.squircleBorder(
        width = ZetaStroke.Hairline,
        color = colors.tintFill(accent, 0.20f),
        cornerRadius = cornerRadius,
    )
}

/**
 * 提示块：页面上一句要留意的话（告警、出错、功能用不了）。[tone] 决定图标和底色，正文始终用默认字色，保证读得清；[summary] 是下面小一号的补充说明
 * （后果、怎么处理）。[onClick] 不为空时整块可点，行尾带箭头。中性和停用没有要强调的颜色，底用普通的分组卡。分组卡片里的一行用 NoticeRow。 [permission]
 * 表示这是缺权限、安全类的提醒（没授通知使用权、没开无障碍），图标换成盾牌，见 [noticeIcon]。
 */
@Composable
fun NoticeBlock(
    text: String,
    tone: StatusTone,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    summary: String? = null,
    permission: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val plain = tone == StatusTone.Neutral || tone == StatusTone.Disabled
    val live =
        tone == StatusTone.Error || tone == StatusTone.Warning || tone == StatusTone.AwaitingUser
    val bodyStyle = MiuixTheme.textStyles.body2.copy(lineHeightStyle = EditorialLineHeightStyle)
    FirstLineAlignedRow(
        firstLineStyle = bodyStyle,
        leading = {
            Icon(
                imageVector = noticeIcon(tone, permission),
                contentDescription = null,
                modifier = Modifier.size(ZetaIconSize.Lg),
                tint = statusColor(tone),
            )
        },
        trailing = if (onClick != null) ({ Row { RowArrow() } }) else null,
        supporting = if (summary != null) ({ SmallNote(summary) }) else null,
        leadingGap = ZetaSpacing.Md,
        supportingGap = ZetaSpacing.Xxs,
        trailingAlignment = FirstLineTrailingAlignment.CenterVertically,
        modifier =
            modifier
                .fillMaxWidth()
                .then(
                    if (plain) Modifier.cardSurface()
                    else
                        Modifier.noticeSurface(
                            statusColor(tone),
                            CardDefaults.CornerRadius,
                            clip = onClick != null,
                        ),
                )
                .then(
                    if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick)
                    else Modifier,
                )
                .padding(CardRowPadding),
    ) {
        SelectableText(
            text = text,
            style = bodyStyle,
            color = colors.onSurface,
            modifier =
                Modifier.fillMaxWidth()
                    .then(
                        if (live) Modifier.semantics { liveRegion = LiveRegionMode.Polite }
                        else Modifier,
                    ),
        )
    }
}

@Composable
fun ListNotice(
    text: String,
    tone: StatusTone,
    summary: String? = null,
    onClick: (() -> Unit)? = null,
    permission: Boolean = false,
) {
    NoticeBlock(
        text = text,
        tone = tone,
        modifier = Modifier.padding(horizontal = ZetaSpacing.Md).padding(bottom = ZetaSpacing.Md),
        onClick = onClick,
        summary = summary,
        permission = permission,
    )
}

fun noticeIcon(tone: StatusTone, permission: Boolean = false): ImageVector =
    when {
        permission -> ZetaIcons.ShieldAlert
        tone == StatusTone.Error -> MiuixSymbolIcons.Error2
        tone == StatusTone.Warning || tone == StatusTone.AwaitingUser -> MiuixSymbolIcons.Error1
        else -> MiuixSymbolIcons.Info
    }
