package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.diag.DiagEntries
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitKind
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.diag.HubExitState
import com.dzshzx.zeta.core.diag.HubExits
import com.dzshzx.zeta.core.diag.Redact
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.setup.ConfigEmptyRow
import java.time.ZoneId
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 诊断页上列几条最近的退出。 */
private const val SHOWN_EXITS = 10

/** 诊断页的「zeta-hub 子进程」一组：累计退出次数、连续启动失败次数（跨 Zeta 重启累计）和最近几次退出，点一条看全文。 */
@Composable
internal fun HubExitsGroup(state: HubExitState, onOpen: (HubExit) -> Unit) {
    val zone = ZoneId.systemDefault()
    val footer =
        if (state.since > 0L)
            Strings.diagHubFooterSince(DiagEntries.shortTime(state.since, zone), HubExitLog.KEEP)
        else Strings.diagHubFooter(HubExitLog.KEEP)
    PreferenceGroup(title = Strings.diagHubTitle(), footer = footer) {
        item(key = "hub-exits") {
            ValueRow(Strings.diagHubExits(), Strings.diagHubTimes(state.exits))
        }
        item(key = "hub-failures") {
            ValueRow(Strings.diagHubFailures(), Strings.diagHubTimes(state.failures))
        }
        val recent = state.recent.asReversed().take(SHOWN_EXITS)
        if (recent.isEmpty()) {
            item(key = "hub-none") { ConfigEmptyRow(Strings.diagHubNoExits()) }
        }
        recent.forEach { exit ->
            item(key = "hub-exit-${exit.at}-${exit.pid}") {
                ArrowPreference(
                    title = hubExitCause(exit),
                    summary = hubExitSummary(exit, zone),
                    onClick = { onOpen(exit) },
                )
            }
        }
    }
}

/** 一次退出的全文：时刻、原因、退出码、运行时长、PID 与标准错误末尾（显示前打码）。 */
@Composable
internal fun HubExitPage(exit: HubExit, onBack: () -> Unit) {
    val zone = ZoneId.systemDefault()
    val stderr = remember(exit) { Redact.text(exit.stderr) }
    val parts =
        remember(stderr) { stderr.lines().chunked(STDERR_CHUNK_LINES) { it.joinToString("\n") } }
    MiuixPage(title = Strings.diagHubExitTitle(), onBack = onBack) {
        item(key = "facts") {
            PreferenceGroup {
                item { ValueRow(Strings.diagHubExitTime(), DiagEntries.shortTime(exit.at, zone)) }
                item {
                    BasicComponent(title = Strings.diagHubExitCause(), summary = hubExitCause(exit))
                }
                item {
                    ValueRow(
                        Strings.diagHubExitCode(),
                        exit.exitCode?.toString() ?: Strings.commonUnknown(),
                    )
                }
                item { ValueRow(Strings.diagHubExitUptime(), hubDuration(exit.uptimeMs)) }
                item { ValueRow("PID", exit.pid.toString()) }
                if (!exit.started)
                    item { ValueRow(Strings.diagHubExitPhase(), Strings.diagHubStarting()) }
                if (exit.reason.isNotEmpty()) {
                    item {
                        BasicComponent(
                            title = Strings.diagHubExitReason(),
                            summary = Redact.text(exit.reason),
                        )
                    }
                }
            }
        }
        if (stderr.isBlank()) {
            item(key = "no-stderr") { FooterHint(summary = Strings.diagHubExitNoStderr()) }
        } else {
            item(key = "stderr-title") { FooterHint(summary = Strings.diagHubExitStderr()) }
            itemsIndexed(parts, key = { index, _ -> "s:$index" }) { index, part ->
                CardListSegment(index, parts.size) {
                    SelectionContainer {
                        Text(
                            text = part,
                            style =
                                MiuixTheme.textStyles.footnote1.copy(
                                    fontFamily = MonoFont,
                                    fontSize = 12.sp,
                                    lineHeight = 17.sp,
                                ),
                            color = MiuixTheme.colorScheme.onBackground,
                            modifier =
                                Modifier.fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 6.dp),
                        )
                    }
                }
            }
        }
    }
}

private const val STDERR_CHUNK_LINES = 60

/** 怎么结束的（含退出码或信号），按界面语言。 */
internal fun hubExitCause(exit: HubExit): String {
    val code = exit.exitCode
    return when (exit.kind) {
        HubExitKind.Signal -> {
            val signal = exit.signal ?: 0
            Strings.diagHubKindSignal(signal, HubExits.signalName(signal))
        }
        HubExitKind.GoPanic -> Strings.diagHubKindPanic()
        HubExitKind.Error -> Strings.diagHubKindError(code ?: -1)
        HubExitKind.Clean -> Strings.diagHubKindClean()
        HubExitKind.KilledByZeta -> Strings.diagHubKindZeta()
        HubExitKind.Unknown -> Strings.diagHubKindUnknown()
    }
}

private fun hubExitSummary(exit: HubExit, zone: ZoneId): String =
    listOfNotNull(
            DiagEntries.shortTime(exit.at, zone),
            Strings.diagHubUptime(hubDuration(exit.uptimeMs)),
            Strings.diagHubStarting().takeIf { !exit.started },
            "PID ${exit.pid}",
        )
        .joinToString(" · ")

/** 运行时长，按界面语言。 */
internal fun hubDuration(ms: Long): String {
    val s = ms / 1000
    return when {
        ms < 1000 -> Strings.diagDurationMs(ms.toInt())
        s < 60 -> Strings.diagDurationSeconds(s.toInt())
        s < 3600 -> Strings.diagDurationMinutes((s / 60).toInt(), (s % 60).toInt())
        s < 86400 -> Strings.diagDurationHours((s / 3600).toInt(), (s % 3600 / 60).toInt())
        else -> Strings.diagDurationDays((s / 86400).toInt(), (s % 86400 / 3600).toInt())
    }
}
