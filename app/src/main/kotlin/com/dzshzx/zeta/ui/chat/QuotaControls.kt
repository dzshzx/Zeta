package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.QuotaService
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.ResetCredit
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.UsageBar
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.delay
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

/**
 * 订阅着的额度全部每分钟重读一次（一次同步全部订阅，见 `HubAccountsOps.rereadQuota`）。一页上列着好几份额度时（设备页的工具列表）用它，不用每份各开一个
 * [KeepQuotaCurrent]。
 */
@Composable
fun KeepWatchedQuotasCurrent() {
    val bridge = LocalHubBridge.current
    LaunchedEffect(bridge) {
        while (true) {
            delay(QUOTA_REREAD_MS)
            bridge?.accounts?.rereadQuota()
        }
    }
}

private const val QUOTA_REREAD_MS = 60_000L

/** 各个额度窗口：名字、已用比例、进度条、什么时候重置；字都是中枢写好的。用量弹窗和设置里的账号页共用。 */
@Composable
fun QuotaWindows(
    quota: QuotaView,
    onReset: ((String) -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (quota.blocked) {
            SmallNote(
                quota.blockedUntil.ifEmpty { null }?.let { Strings.composerQuotaBlockedUntil(it) }
                    ?: Strings.composerQuotaBlocked(),
                error = true,
            )
        }
        quota.windows.forEach {
            QuotaLine(it.label, it.percent, it.used, it.severity, it.reset.ifEmpty { null })
        }
        quota.extra?.let { extra ->
            QuotaLine(
                extra.label,
                extra.amount,
                extra.used,
                QuotaSeverity.Normal,
                extra.detail.ifEmpty { null },
            )
        }
        quota.resetCredit?.let { credit ->
            if (onReset == null) {
                if (credit.label.isNotEmpty()) SmallNote(credit.label)
            } else {
                PanelRowDivider(0.dp, 0.dp)
                ResetCreditRow(credit, onReset)
            }
        }
    }
}

@Composable
private fun ResetCreditRow(credit: ResetCredit, onReset: (String) -> Unit) {
    var confirming by remember(credit.key) { mutableStateOf(false) }
    if (credit.label.isNotEmpty()) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            SmallNote(credit.label, Modifier.weight(1f))
            if (credit.key.isNotEmpty()) {
                LinkText(credit.action, onClick = { confirming = true })
            }
        }
    }
    if (credit.note.isNotEmpty()) SmallNote(credit.note)
    ConfirmDialog(
        show = confirming,
        title = credit.title,
        summary = credit.confirm,
        confirmText = credit.action,
        onConfirm = {
            confirming = false
            onReset(credit.key)
        },
        onDismissRequest = { confirming = false },
    )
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
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(label, value, valueColor = severityColor(severity, colors.onBackground))
        if (fraction != null) {
            Spacer(Modifier.height(5.dp))
            UsageBar(fraction.toFloat(), statusColor(severityTone(severity), colors.primary))
        }
        if (detail != null) {
            Spacer(Modifier.height(3.dp))
            SmallNote(detail)
        }
    }
}

/**
 * 用量弹窗顶上的“订阅额度”：打开时数不够新就去问一次。中枢说不显示额度（还不知道是不是订阅账号）时整节不画。 当前账号登录已失效时给一句「重新登录」：和账号页一样先
 * [com.dzshzx.zeta.core.AccountService.prepareLogin]（收起闲着的对话进程，忙时说原因），准备好了交给 [onRelogin] 打开登录页。
 */
@Composable
fun QuotaDialogSection(
    backend: String,
    visible: Boolean,
    harness: String = Harnesses.DEFAULT,
    onRelogin: (() -> Unit)? = null,
) {
    val accountsStore = LocalAccounts.current
    val quota = accountsStore.quota(backend, harness)
    LaunchedEffect(visible, harness) { if (visible) quota.refresh() }
    if (visible) KeepQuotaCurrent(quota)
    // 在用中转时没有订阅额度，当前账号登录已失效时也没有：只说一句，不显示窗口、套餐和更新时间
    val note = quota.unavailableNote
    if (note != null) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SmallNote(note)
            if (quota.loginEnded && onRelogin != null) {
                ReloginLink(accountsStore, backend, harness, onRelogin)
            }
        }
        Spacer(Modifier.height(UsageSectionGap))
        return
    }
    val view = quota.view ?: return
    UsageSectionHeader(
        Strings.composerQuotaTitle(),
        view.plan.ifEmpty { null },
        valueColor = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
    val showWindows = view.hasVisibleWindows()
    if (showWindows) QuotaWindows(view)
    if (view.footnote.isNotBlank()) {
        SmallNote(view.footnote, if (showWindows) Modifier.padding(top = 8.dp) else Modifier)
    }
    Spacer(Modifier.height(UsageSectionGap))
}

private fun QuotaView.hasVisibleWindows(): Boolean =
    !unavailable && (blocked || windows.isNotEmpty() || extra != null)

/** 登录失效那句下面的「重新登录」：查着时换成「正在检查…」，准备不成（有对话在忙）时报原因。 */
@Composable
private fun ReloginLink(
    accountsStore: AccountsStore,
    backend: String,
    harness: String,
    onRelogin: () -> Unit,
) {
    val accounts = accountsStore.accounts(backend, harness)
    // 关掉弹窗时，上一次没准备成的原因不再挂着（账号页也这样）
    DisposableEffect(accounts) { onDispose { accounts.dismissProblem() } }
    val working = accounts.working
    if (working != null) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            LoadingSpinner(size = 14.dp)
            SmallNote("$working…")
        }
    } else {
        LinkText(
            Strings.settingsAccountsRelogin(),
            onClick = { accounts.prepareLogin(onRelogin) },
            style = MiuixTheme.textStyles.footnote1,
        )
    }
    accounts.problem?.let { SmallNote(it, error = true) }
}
