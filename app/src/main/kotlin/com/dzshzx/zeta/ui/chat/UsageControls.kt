package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.ChatUsage
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.EffortLevels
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
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.basic.CircularProgressIndicator
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.ProgressIndicatorDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 思考强度按钮，对应 Eta 输入栏里的“思考 / 深度思考”。Claude Code 的思考由 effort 控制（自适应思考，强度越高想得越多），
 * 所以这里列的是它的档位。按钮上只有一个刻度表（[ZetaIcons.gauge]，格数就是档位数），亮几格是第几档；没指定时画 Claude Code
 * 实际生效的档位，用中性的灰，指定了用主题色。档位名在读屏说明、长按提示和点开的单选菜单里。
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
        colors = barChipColors(if (effort == null) null else MiuixTheme.colorScheme.primary),
    ) {
        Icon(imageVector = EffortGauges[level], contentDescription = null)
    }
}

/** 思考强度的刻度表，第 i 个亮 i 格（0 是不知道档位）。 */
val EffortGauges: List<ImageVector> by lazy {
    (0..EffortLevels.size).map { ZetaIcons.gauge(it, EffortLevels.size) }
}

/** 上下文用了多少的颜色，三档固定：够用是成功色，快满是警告色，马上要压缩或发不出去了是出错色。圆环和用量弹窗里的条共用。 */
@Composable
private fun levelColor(level: ContextLevel): Color =
    statusColor(
        when (level) {
            ContextLevel.Critical -> StatusTone.Error
            ContextLevel.Warning -> StatusTone.Warning
            ContextLevel.Normal -> StatusTone.Success
        },
    )

/**
 * 思考强度后面的用量按钮：上下文圆环，颜色按用了多少分三档（[levelColor]），快满时底色跟着变；百分比在读屏说明和用量弹窗里。点开是用量弹窗（订阅额度、上下文、累计）。
 * 上下文用量还不知道时是空环，照样点得开。
 */
@Composable
fun UsageButton(usage: ChatUsage, onClick: () -> Unit) {
    val level = usage.level
    val color = levelColor(level)
    val percent = usage.fraction?.let { (it * 100).toInt() }
    val loud = level != ContextLevel.Normal && percent != null
    BarButton(
        description =
            percent?.let { Strings.composerContextUsagePercent(it) }
                ?: usage.contextTokens?.let { Strings.composerContextUsageTokens(formatTokens(it)) }
                ?: Strings.composerContextUsage(),
        onClick = onClick,
        colors = barChipColors(if (loud) color else null),
    ) {
        ContextRing(usage.fraction, color)
    }
}

/**
 * 上下文圆环：Miuix 的定量圆环，画在底栏图标位（[BarIconSize]）正中，外径按 [ZetaIcons.ROUND_OUTER] 折算，和思考强度的刻度表一样大、一样和按钮同心；
 * 线宽 [RING_STROKE]，比图标的线（1.7/24，约 1.1dp）略粗，颜色才看得清。[fraction] 不知道时只画轨道。 轨道用半透明的字色，不用 Miuix 默认的
 * secondaryContainer：圆环压在有底色的按钮上，实色轨道在灰底上发白、在深色下看不见， 半透明字色在哪种底色上都比底色深一档。
 */
@Composable
private fun ContextRing(fraction: Float?, color: Color) {
    val colors = MiuixTheme.colorScheme
    Box(Modifier.size(BarIconSize), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(
            progress = fraction ?: 0f,
            colors =
                ProgressIndicatorDefaults.progressIndicatorColors(
                    foregroundColor = if (fraction == null) Color.Transparent else color,
                    backgroundColor =
                        colors.onBackground.copy(alpha = if (colors.isDark) 0.14f else 0.09f),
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
    modelLabel: () -> String? = { usage.model },
    quota: (@Composable () -> Unit)? = null,
) {
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismissRequest,
        title = Strings.composerUsageTitle(),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // 额度段自己在下面留出和上下文一段的间距：它什么都不画（不显示额度）时不留空
            quota?.invoke()
            ContextSection(usage, modelLabel())
            Spacer(Modifier.height(UsageSectionGap))
            TotalsSection(usage, skippedHistory)
            if (usage.turns.isNotEmpty()) TurnsSection(usage)
        }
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
    }
}

/** 本对话累计：各类 token 和按 API 标价算的费用，有缺的注明。 */
@Composable
private fun TotalsSection(usage: ChatUsage, skippedHistory: Int) {
    val total = usage.total
    UsageSectionHeader(
        Strings.composerTotals(),
        if (usage.turns.isEmpty()) null else Strings.composerTurnCount(usage.turns.size),
    )
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        StatLine(Strings.composerInputUncached(), "${formatExactTokens(total.input)} tok")
        StatLine(Strings.composerCacheRead(), "${formatExactTokens(total.cacheRead)} tok")
        StatLine(Strings.composerCacheWrite(), "${formatExactTokens(total.cacheWrite)} tok")
        StatLine(Strings.composerOutput(), "${formatExactTokens(total.output)} tok")
        StatLine(
            Strings.composerCost(),
            usage.totalCost?.let { costLabel(it, usage.costEstimated) } ?: "—",
        )
    }
    val notes = buildList {
        if (usage.costEstimated) add(Strings.composerCostEstimatedNote())
        if (usage.costPartial) add(Strings.composerCostPartialNote())
        if (skippedHistory > 0) add(Strings.composerSkippedHistoryNote())
    }
    if (notes.isNotEmpty())
        SmallNote(notes.joinToString(Strings.composerSentenceGap()), Modifier.padding(top = 8.dp))
}

/** 各轮明细，新的在上；太长的对话只列最近 50 轮。 */
@Composable
private fun TurnsSection(usage: ChatUsage) {
    Spacer(Modifier.height(UsageSectionGap))
    UsageSectionHeader(Strings.composerPerTurn(), null)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        usage.turns.withIndex().reversed().take(50).forEach { (index, turn) ->
            TurnRow(index + 1, turn)
        }
    }
}

@Composable
private fun ContextSection(usage: ChatUsage, modelLabel: String? = usage.model) {
    val colors = MiuixTheme.colorScheme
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
    usage.fraction?.let { fraction ->
        val color = levelColor(usage.level)
        UsageBar(fraction, color)
        Spacer(Modifier.height(8.dp))
    }
    val compactAt = usage.compactAt
    val detail = buildList {
        add(
            when {
                tokens == null -> Strings.composerContextEmpty()
                usage.autoCompact == false && usage.level == ContextLevel.Critical ->
                    Strings.composerContextFullNoAuto()
                usage.autoCompact == false -> Strings.composerContextNoAuto()
                usage.level == ContextLevel.Critical -> Strings.composerContextFull()
                usage.contextEstimated -> Strings.composerContextEstimated()
                else -> Strings.composerContextMeasured()
            },
        )
        if (compactAt != null && usage.autoCompact != false) {
            add(
                usage.compactFraction?.let {
                    Strings.composerCompactAtPercent(formatTokens(compactAt), (it * 100).toInt())
                } ?: Strings.composerCompactAt(formatTokens(compactAt)),
            )
        }
        if (usage.compactions > 0) add(Strings.composerCompactions(usage.compactions))
        val meta =
            listOfNotNull(
                    modelLabel?.let { Strings.composerUsageModel(it) },
                    effortLabel(usage.appliedEffort)?.let { Strings.composerEffortMeta(it) },
                )
                .joinToString(Strings.composerSentenceGap())
        if (meta.isNotEmpty()) add(meta)
    }
    SmallNote(detail.joinToString("\n"))
}

/** 6dp 高的用量条：底槽上按 [fraction] 填一段 [color]，为 0 时只画空槽。上下文和订阅额度共用。 */
@Composable
fun UsageBar(fraction: Float, color: Color) {
    val ink = MiuixTheme.colorScheme.onBackground
    val dark = MiuixTheme.colorScheme.isDark
    val clamped = if (fraction.isFinite()) fraction.coerceIn(0f, 1f) else 0f
    Box(
        Modifier.fillMaxWidth()
            .height(6.dp)
            .clip(RoundedCornerShape(3.dp))
            .background(ink.copy(alpha = if (dark) 0.12f else 0.07f)),
    ) {
        if (clamped > 0f) {
            Box(
                Modifier.fillMaxWidth(clamped)
                    .height(6.dp)
                    .clip(RoundedCornerShape(3.dp))
                    .background(color),
            )
        }
    }
}

/** 用量弹窗里各段之间的距离（额度、上下文、累计、各轮）。 */
internal val UsageSectionGap = 18.dp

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

@Composable
private fun TurnRow(number: Int, turn: TurnUsage) {
    val colors = MiuixTheme.colorScheme
    val t = turn.tokens
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(
            Strings.composerTurnNumber(number.toString()) +
                (turn.durationMs?.let { " · ${formatElapsed(it)}" } ?: ""),
            turn.costUsd?.let { costLabel(it, turn.costEstimated) } ?: "—",
        )
        Text(
            text =
                Strings.composerTurnTokens(
                    formatTokens(t.input),
                    formatTokens(t.cacheRead),
                    formatTokens(t.cacheWrite),
                    formatTokens(t.output),
                ),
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

/** 上下文圆环的线宽（见 [ContextRing]）。 */
private val RING_STROKE = 1.4.dp
