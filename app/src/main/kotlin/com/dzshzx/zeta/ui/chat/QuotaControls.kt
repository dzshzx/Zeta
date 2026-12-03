package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaService
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 额度严重程度的语义：严重是出错，警告是警告，平时不上色。 */
fun severityTone(severity: QuotaSeverity): StatusTone? =
    when (severity) {
        QuotaSeverity.Critical -> StatusTone.Error
        QuotaSeverity.Warning -> StatusTone.Warning
        QuotaSeverity.Normal -> null
    }

/** 额度严重程度写字用的颜色，平时用 [normal]。额度窗口、各台设备页的账号摘要、远端负载的数字共用；画条用 [severityTone] 取图形色。 */
@Composable
fun severityColor(severity: QuotaSeverity, normal: Color): Color =
    statusTextColor(severityTone(severity), normal)

/** 额度里「几分钟后重置」「几分钟前更新」是中枢按读的那一刻写的：显示着额度时每分钟向中枢重读一次，跟上时间。 */
@Composable
fun KeepQuotaCurrent(quota: QuotaService) {
    LaunchedEffect(quota) {
        while (true) {
            delay(QUOTA_REREAD_MS)
            quota.reread()
        }
    }
}

private const val QUOTA_REREAD_MS = 60_000L

/** 各个额度窗口：名字、已用比例、进度条、什么时候重置；字都是中枢写好的。用量弹窗和设置里的账号页共用。 */
@Composable
fun QuotaWindows(quota: QuotaView, modifier: Modifier = Modifier) {
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (quota.blocked) {
            QuotaNote(
                quota.blockedUntil.ifEmpty { null }?.let { Strings.composerQuotaBlockedUntil(it) }
                    ?: Strings.composerQuotaBlocked(),
                color = MiuixTheme.colorScheme.error,
            )
        }
        quota.windows.forEach {
            QuotaLine(it.label, "${it.percent}%", it.used, it.severity, it.reset.ifEmpty { null })
        }
        quota.extra?.let { extra ->
            QuotaLine(
                Strings.composerExtraUsage(),
                extra.amount.ifEmpty { Strings.composerExtraOn() },
                extra.used,
                QuotaSeverity.Normal,
                null,
            )
        }
    }
}

@Composable
private fun QuotaLine(
    label: String,
    value: String,
    fraction: Double?,
    severity: QuotaSeverity,
    detail: String?,
) {
    val colors = MiuixTheme.colorScheme
    val ink = colors.onBackground
    Column(modifier = Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = label,
                style = MiuixTheme.textStyles.footnote1.copy(fontSize = 13.sp, lineHeight = 18.sp),
                color = ink.copy(alpha = 0.88f),
                modifier = Modifier.weight(1f),
            )
            Text(
                text = value,
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
                        fontWeight = FontWeight.Medium,
                        fontFeatureSettings = "tnum",
                    ),
                color = severityColor(severity, ink.copy(alpha = 0.88f)),
            )
        }
        if (fraction != null) {
            Spacer(Modifier.height(5.dp))
            UsageBar(fraction.toFloat(), statusColor(severityTone(severity), colors.primary))
        }
        if (detail != null) {
            Spacer(Modifier.height(3.dp))
            QuotaNote(detail)
        }
    }
}

@Composable
fun QuotaNote(
    text: String,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.sp, lineHeight = 17.sp),
        color =
            if (color == Color.Unspecified) MiuixTheme.colorScheme.onBackgroundVariant else color,
        modifier = modifier,
    )
}

/** 用量弹窗顶上的“订阅额度”：打开时数不够新就去问一次。中枢说不显示额度（还不知道是不是订阅账号）时整节不画。 */
@Composable
fun QuotaDialogSection(
    hub: com.dzshzx.zeta.core.ConversationHub,
    backend: String,
    visible: Boolean,
    harness: String = Harnesses.DEFAULT,
) {
    val quota = hub.quota(backend, harness)
    LaunchedEffect(visible, harness) { if (visible) quota.refresh() }
    if (visible) KeepQuotaCurrent(quota)
    // 在用中转时没有订阅额度，当前账号登录已失效时也没有：只说一句，不显示窗口、套餐和更新时间
    val note = quota.unavailableNote
    if (note != null) {
        QuotaNote(note, Modifier.padding(bottom = 8.dp))
        return
    }
    val view = quota.view ?: return
    Row(
        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = Strings.composerQuotaTitle(),
            style =
                MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, fontWeight = FontWeight.Medium),
            color = MiuixTheme.colorScheme.onBackground,
            modifier = Modifier.weight(1f),
        )
        if (view.plan.isNotEmpty()) {
            Text(
                text = view.plan,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                    ),
                color = MiuixTheme.colorScheme.onBackgroundVariant,
            )
        }
    }
    if (!view.unavailable) QuotaWindows(view)
    QuotaNote(view.footnote, Modifier.padding(top = 8.dp))
}
