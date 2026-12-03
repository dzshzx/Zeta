package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 提示块的表面：[accent] 的极淡底色加一圈同色细边。页面上的 [NoticeBlock] 和聊天里的 Markdown 提示块共用， 颜色只出现在底色、细边和图标上，正文用默认字色。
 * 底和边按 [tintFill] 换算，出错的红和警告的橙轻重一样。深色下淡底叠在分组卡的深灰上：纯黑的页面上直接铺半透明色会比旁边的卡片还暗，像个窟窿。
 */
@Composable
fun Modifier.noticeSurface(accent: Color, isDark: Boolean, cornerRadius: Dp): Modifier {
    val colors = MiuixTheme.colorScheme
    val tint = colors.tintFill(accent, if (isDark) 0.10f else 0.055f)
    return squircleSurface(
            color = if (isDark) tint.compositeOver(cardSurfaceColor()) else tint,
            cornerRadius = cornerRadius,
        )
        .squircleBorder(
            width = 0.5.dp,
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
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .then(
                    if (plain) Modifier.cardSurface()
                    else
                        Modifier.noticeSurface(
                            statusColor(tone),
                            colors.isDark,
                            CardDefaults.CornerRadius,
                        ),
                )
                .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
                .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = noticeIcon(tone, permission),
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = statusColor(tone),
        )
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(text = text, style = MiuixTheme.textStyles.body2, color = colors.onSurface)
            if (summary != null) {
                Text(
                    text = summary,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                )
            }
        }
        if (onClick != null) {
            Spacer(Modifier.width(8.dp))
            Icon(
                imageVector = MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(16.dp),
                tint = colors.onSurfaceVariantActions,
            )
        }
    }
}

/** 放在页面列表里的提示块：左右和分组卡片对齐，下面留出和下一组的间距。页面上单独一句告警或出错（保存没成、这一步失败的原因、功能用不了）都用它， 不用带颜色的说明文字。 */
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
        modifier = Modifier.padding(horizontal = 12.dp).padding(bottom = 12.dp),
        onClick = onClick,
        summary = summary,
        permission = permission,
    )
}

/**
 * 各种语气的提示用的图标：提示块和分组卡片里的提示行共用。出错是圆圈里的感叹号，和「提示」的圆圈 i 同一套线条；盾牌形的图标
 * 只表示权限、安全（[permission]，不论语气都是它，颜色仍跟语气），超时、读不出、连不上这类普通出错用了它会被读成安全问题。
 */
fun noticeIcon(tone: StatusTone, permission: Boolean = false): ImageVector =
    when {
        permission -> ZetaIcons.ShieldAlert
        tone == StatusTone.Error -> MiuixSymbolIcons.Error2
        tone == StatusTone.Warning || tone == StatusTone.AwaitingUser -> ZetaIcons.Warning
        else -> MiuixSymbolIcons.Info
    }
