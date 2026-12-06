package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.ChatUsage
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.TokenCounts
import com.dzshzx.zeta.core.TurnUsage
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatCost
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.formatExactTokens
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.UsageBar
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 思考强度按钮，对应 Eta 输入栏里的“思考 / 深度思考”。Claude Code 的思考由 effort 控制（自适应思考，强度越高想得越多），
 * 所以这里列的是它的档位。按钮上只有一个刻度表（[ZetaIcons.gauge]，格数就是档位数），亮几格是第几档；没指定时画 Claude Code
 * 实际生效的档位，统一单色绘制。档位名在读屏说明、长按提示和点开的单选菜单里。
 */
@Composable
fun EffortChip(
    effort: String?,
    applied: String?,
    enabled: Boolean = true,
    allowed: List<String>? = null,
    onChange: (String?) -> Unit,
) {
    val shownLevels =
        remember(allowed) {
            if (allowed == null) EffortLevels else EffortLevels.filter { it.first in allowed }
        }
    if (shownLevels.isEmpty()) return
    val choose by rememberUpdatedState(onChange)
    val defaultText =
        if (effort == null && applied != null)
            Strings.composerEffortDefaultApplied(effortLabel(applied).orEmpty())
        else Strings.composerEffortDefault()
    val entries =
        remember(defaultText, effort, shownLevels) {
            val items =
                listOf(
                    MenuItem(
                        text = defaultText,
                        selected = effort == null,
                        onClick = { choose(null) },
                    ),
                ) +
                    shownLevels.map { (value, label) ->
                        MenuItem(
                            text = label,
                            selected = value == effort,
                            onClick = { choose(value) },
                        )
                    }
            listOf(MenuEntry(items = items))
        }
    // 第几档，从 1 数；不知道是哪档时为 0
    val level = EffortLevels.indexOfFirst { it.first == (effort ?: applied) } + 1
    BarMenuButton(
        description = Strings.composerEffortDescription(effortLabel(effort) ?: defaultText),
        entries = entries,
        enabled = enabled,
    ) {
        Icon(imageVector = EffortGauges[level], contentDescription = null)
    }
}

/** 思考强度的刻度表，第 i 个亮 i 格（0 是不知道档位）。 */
val EffortGauges: List<ImageVector> by lazy {
    (0..EffortLevels.size).map { ZetaIcons.gauge(it, EffortLevels.size) }
}

/** 上下文用了多少的颜色，三档固定：够用是成功色，快满是警告色，马上要压缩或发不出去了是出错色。供用量弹窗里的进度条使用。 */
@Composable
private fun levelColor(level: ContextLevel): Color =
    statusColor(
        when (level) {
            ContextLevel.Critical -> StatusTone.Error
            ContextLevel.Warning -> StatusTone.Warning
            ContextLevel.Normal -> StatusTone.Success
        },
    )

/** 思考强度后面的用量按钮：单色上下文圆环，百分比在读屏说明和用量弹窗里。点开是用量弹窗（订阅额度、上下文、累计）。 上下文用量还不知道时是空环，照样点得开。 */
@Composable
fun UsageButton(usage: ChatUsage, onClick: () -> Unit) {
    val percent = usage.fraction?.let { (it * 100).toInt() }
    BarButton(
        description =
            percent?.let { Strings.composerContextUsagePercent(it) }
                ?: usage.contextTokens?.let { Strings.composerContextUsageTokens(formatTokens(it)) }
                ?: Strings.composerContextUsage(),
        onClick = onClick,
    ) {
        ContextRing(usage.fraction)
    }
}

/**
 * 上下文圆环：Miuix 的定量圆环，画在底栏图标位（[BarIconSize]）正中，外径按 [ZetaIcons.ROUND_OUTER] 折算，和思考强度的刻度表一样大、一样和按钮同心；
 * 前景取底栏统一单色（[LocalContentColor]），轨道用半透明字色；[fraction] 不知道时只画轨道。
 */
@Composable
private fun ContextRing(fraction: Float?) {
    val colors = MiuixTheme.colorScheme
    val ink = LocalContentColor.current
    Box(Modifier.size(BarIconSize), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(
            progress = fraction ?: 0f,
            colors =
                ProgressIndicatorDefaults.progressIndicatorColors(
                    foregroundColor = if (fraction == null) Color.Transparent else ink,
                    backgroundColor =
                        colors.onBackground.copy(alpha = if (colors.isDark) 0.16f else 0.12f),
                ),
            strokeWidth = RING_STROKE,
            size = BarIconSize * ZetaIcons.ROUND_OUTER / 24f,
        )
    }
}

/** 用量统计：订阅额度（[quota]）、上下文占用、本对话累计、各轮明细，底部是一键压缩。 */
@Composable
fun UsageDialog(
    visible: Boolean,
    usage: ChatUsage,
    skippedHistory: Int,
    canCompact: Boolean,
    onCompact: () -> Unit,
    onDismissRequest: () -> Unit,
    supportsAutoCompact: Boolean = true,
    modelLabel: () -> String? = { usage.model },
    quota: (@Composable () -> Unit)? = null,
) {
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismissRequest,
        title = Strings.composerUsageTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.composerClose(), onClick = onDismissRequest),
                ButtonBarAction(
                    Strings.composerCompact(),
                    // 还没有上下文的数（一轮都没答完）时没有可压缩的
                    enabled = canCompact && usage.contextTokens != null,
                    role = ButtonRole.Primary,
                    onClick = {
                        onDismissRequest()
                        onCompact()
                    },
                ),
            )
        },
    ) {
        GlassSectionCard(insideMargin = UsageCardPadding) {
            // 额度段自己在下面留出和上下文一段的间距：它什么都不画（不显示额度）时不留空
            quota?.invoke()
            ContextSection(usage, modelLabel(), supportsAutoCompact)
        }
        if (shouldShowTotals(usage, skippedHistory)) {
            GlassSectionCard(insideMargin = UsageCardPadding) {
                TotalsSection(usage, skippedHistory)
            }
        }
        if (usage.turns.isNotEmpty()) {
            GlassSectionCard(insideMargin = UsageCardPadding) { TurnsSection(usage) }
        }
    }
}

/** 本对话累计是否显示：有任意 token、轮次、费用，或存在未读取的更早历史时才展示。 */
internal fun shouldShowTotals(usage: ChatUsage, skippedHistory: Int): Boolean =
    usage.total.total > 0 ||
        usage.turns.isNotEmpty() ||
        usage.totalCost != null ||
        skippedHistory > 0

/** 本对话累计：各类 token 和按 API 标价算的费用，有缺的注明。 */
@Composable
private fun TotalsSection(usage: ChatUsage, skippedHistory: Int) {
    UsageSectionHeader(
        Strings.composerTotals(),
        if (usage.turns.isEmpty()) null else Strings.composerTurnCount(usage.turns.size),
    )
    TotalsLines(usage)
    val notes = totalsNotes(usage, skippedHistory)
    if (notes.isNotEmpty()) SmallNote(notes, Modifier.padding(top = 8.dp))
}

@Composable
private fun TotalsLines(usage: ChatUsage) {
    val total = usage.total
    val showCacheRead = total.cacheRead > 0
    val showCacheWrite = total.cacheWrite > 0
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        StatLine(Strings.composerInput(), "${formatExactTokens(total.input)} tok")
        if (showCacheRead) {
            StatLine(Strings.composerCacheRead(), "${formatExactTokens(total.cacheRead)} tok")
            total.formatCacheHitRate()?.let { StatLine(Strings.composerCacheRate(), it) }
        }
        if (showCacheWrite) {
            StatLine(Strings.composerCacheWrite(), "${formatExactTokens(total.cacheWrite)} tok")
        }
        StatLine(Strings.composerOutput(), "${formatExactTokens(total.output)} tok")
        StatLine(
            Strings.composerCost(),
            usage.totalCost?.let { costLabel(it, usage.costEstimated) } ?: "—",
        )
    }
}

internal fun totalsNotes(usage: ChatUsage, skippedHistory: Int): String = buildList {
    if (usage.costPartial) add(Strings.composerCostPartialNote())
    if (skippedHistory > 0) add(Strings.composerSkippedHistoryNote())
}
    .joinToString(" · ")

/** 各轮明细，新的在上；太长的对话只列最近 50 轮。 */
@Composable
private fun TurnsSection(usage: ChatUsage) {
    val showCacheRead = usage.total.cacheRead > 0
    val showCacheWrite = usage.total.cacheWrite > 0
    UsageSectionHeader(Strings.composerPerTurn(), null)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        usage.turns.withIndex().reversed().take(50).forEach { (index, turn) ->
            TurnRow(index + 1, turn, showCacheRead, showCacheWrite)
        }
    }
}

@Composable
private fun ContextSection(
    usage: ChatUsage,
    modelLabel: String? = usage.model,
    supportsAutoCompact: Boolean = true,
) {
    val tokens = usage.contextTokens
    val window = usage.contextWindow
    val percent = usage.fraction?.let { String.format(java.util.Locale.US, "%.1f%%", it * 100) }
    UsageSectionHeader(
        Strings.composerContext(),
        when {
            tokens == null -> null
            window == null -> "${formatTokens(tokens)} tokens"
            else -> "${formatTokens(tokens)} / ${formatTokens(window)} · $percent"
        },
    )
    val detail = contextNotes(usage, modelLabel, supportsAutoCompact)
    usage.fraction?.let { fraction ->
        val color = levelColor(usage.level)
        UsageBar(fraction, color)
        if (detail.isNotEmpty()) Spacer(Modifier.height(8.dp))
    }
    if (detail.isNotEmpty()) {
        SmallNote(detail.joinToString("\n"))
    }
}

/** 上下文一节的状态与元信息行：常态实测不显示状态句，仅在非默认或告警状态提示；模型与思考、自动压缩与压缩次数各占一行。 */
internal fun contextNotes(
    usage: ChatUsage,
    modelLabel: String? = usage.model,
    supportsAutoCompact: Boolean = true,
): List<String> = buildList {
    contextStatusNote(usage, supportsAutoCompact)?.let(::add)
    val meta =
        listOfNotNull(
                modelLabel?.takeIf { it.isNotBlank() },
                effortLabel(usage.appliedEffort)?.let { Strings.composerEffortMeta(it) },
            )
            .joinToString(" · ")
    if (meta.isNotEmpty()) add(meta)
    val compactLine = contextCompactLine(usage, supportsAutoCompact)
    if (compactLine.isNotEmpty()) add(compactLine)
}

private fun contextStatusNote(usage: ChatUsage, supportsAutoCompact: Boolean): String? {
    val off = supportsAutoCompact && usage.autoCompact == false
    return when {
        usage.contextTokens == null -> Strings.composerContextEmpty()
        off && usage.level == ContextLevel.Critical -> Strings.composerContextFullNoAuto()
        off -> Strings.composerContextNoAuto()
        usage.level == ContextLevel.Critical -> Strings.composerContextFull()
        usage.contextEstimated -> Strings.composerContextEstimated()
        else -> null
    }
}

private fun contextCompactLine(usage: ChatUsage, supportsAutoCompact: Boolean): String {
    val compactAt = usage.compactAt
    val autoCompact =
        if (supportsAutoCompact && compactAt != null && usage.autoCompact != false) {
            usage.compactFraction?.let {
                Strings.composerCompactAtPercent(formatTokens(compactAt), (it * 100).toInt())
            } ?: Strings.composerCompactAt(formatTokens(compactAt))
        } else {
            null
        }
    val compactions =
        if (usage.compactions > 0) Strings.composerCompactions(usage.compactions) else null
    return listOfNotNull(autoCompact, compactions).joinToString(" · ")
}

/** 用量弹窗里各段之间的距离（额度、上下文、累计、各轮）。 */
internal val UsageSectionGap = 18.dp

/** 用量弹窗里分组卡片的内边距。 */
private val UsageCardPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp)

/** 用量弹窗里一段的标题行：左边标题，右边一个值（默认和标题同色，数字等宽）。 */
@Composable
internal fun UsageSectionHeader(
    title: String,
    value: String?,
    valueColor: Color = MiuixTheme.colorScheme.onBackground,
) {
    val ink = MiuixTheme.colorScheme.onBackground
    Row(
        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = title,
            style =
                MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, fontWeight = FontWeight.Medium),
            color = ink,
            modifier = Modifier.weight(1f),
        )
        if (value != null) {
            Text(
                text = value,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        fontFeatureSettings = "tnum",
                    ),
                color = valueColor,
                maxLines = 1,
            )
        }
    }
}

/** 费用的写法：估出来的前面加 ≈。 */
private fun costLabel(usd: Double, estimated: Boolean): String =
    (if (estimated) "≈" else "") + formatCost(usd)

/** 拼出单轮 token 明细；整轮为 0 时返回空串，按整场对话是否出现过缓存读写决定展示哪些分项。 */
internal fun formatTurnTokens(
    tokens: TokenCounts,
    showCacheRead: Boolean,
    showCacheWrite: Boolean,
): String {
    if (tokens.total <= 0) return ""
    val parts = buildList {
        add(Strings.composerTurnInput(formatTokens(tokens.input)))
        if (showCacheRead) {
            val readText = formatTokens(tokens.cacheRead)
            val rate = tokens.formatCacheHitRate()
            add(
                if (rate != null) Strings.composerTurnCacheReadRate(readText, rate)
                else Strings.composerTurnCacheRead(readText),
            )
        }
        if (showCacheWrite) {
            add(Strings.composerTurnCacheWrite(formatTokens(tokens.cacheWrite)))
        }
        add(Strings.composerTurnOutput(formatTokens(tokens.output)))
    }
    return parts.joinToString(" · ")
}

@Composable
private fun TurnRow(
    number: Int,
    turn: TurnUsage,
    showCacheRead: Boolean,
    showCacheWrite: Boolean,
) {
    val colors = MiuixTheme.colorScheme
    val detail = formatTurnTokens(turn.tokens, showCacheRead, showCacheWrite)
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(
            Strings.composerTurnNumber(number.toString()) +
                (turn.durationMs?.let { " · ${formatElapsed(it)}" } ?: ""),
            turn.costUsd?.let { costLabel(it, turn.costEstimated) } ?: "—",
        )
        if (detail.isNotEmpty()) {
            Text(
                text = detail,
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 11.5.sp,
                        lineHeight = 16.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onSurfaceVariantSummary,
            )
        }
    }
}

/** 上下文圆环的线宽（见 [ContextRing]）。 */
private val RING_STROKE = 1.6.dp
