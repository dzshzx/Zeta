package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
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
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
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
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.PanelRowDivider
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.LinearProgressIndicator
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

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

@Composable
fun KeepQuotaCurrent(quota: QuotaService) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(quota, lifecycle) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                delay(QUOTA_REREAD_MS)
                quota.reread()
            }
        }
    }
}

@Composable
fun KeepWatchedQuotasCurrent() {
    val bridge = LocalHubBridge.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(bridge, lifecycle) {
        if (bridge == null) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                delay(QUOTA_REREAD_MS)
                bridge.accounts.rereadQuota()
            }
        }
    }
}

private const val QUOTA_REREAD_MS = 60_000L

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
                Text(
                    text = credit.action,
                    modifier = Modifier.clickable(role = Role.Button) { confirming = true },
                    style = MiuixTheme.textStyles.body2,
                    color = MiuixTheme.colorScheme.primary,
                )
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
            val clamped = if (fraction.isFinite()) fraction.toFloat().coerceIn(0f, 1f) else 0f
            LinearProgressIndicator(
                progress = { clamped },
                modifier =
                    Modifier.semantics {
                        progressBarRangeInfo = ProgressBarRangeInfo(clamped, 0f..1f)
                    },
                colors =
                    ProgressIndicatorDefaults.progressIndicatorColors(
                        foregroundColor = statusColor(severityTone(severity), colors.primary),
                        backgroundColor =
                            colors.onBackground.copy(alpha = if (colors.isDark) 0.12f else 0.07f),
                    ),
                height = 6.dp,
            )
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

@Composable
private fun ReloginLink(
    accountsStore: AccountsStore,
    backend: String,
    harness: String,
    onRelogin: () -> Unit,
) {
    val accounts = accountsStore.accounts(backend, harness)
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
        Text(
            text = Strings.settingsAccountsRelogin(),
            modifier = Modifier.clickable(role = Role.Button) { accounts.prepareLogin(onRelogin) },
            style = MiuixTheme.textStyles.footnote1,
            color = MiuixTheme.colorScheme.primary,
        )
    }
    accounts.problem?.let { SmallNote(it, error = true) }
}
