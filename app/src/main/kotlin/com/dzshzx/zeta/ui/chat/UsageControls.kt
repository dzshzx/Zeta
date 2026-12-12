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
import androidx.compose.runtime.key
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
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.contextNotes
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.filterEffortLevels
import com.dzshzx.zeta.core.totalsNotes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.UsageBar
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.statusColor
import java.util.concurrent.ConcurrentHashMap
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
 *
 * [ultracode] 不为 null 时菜单末尾另有一组 Ultracode 开关（同 Claude Code 终端把它放在思考强度里）：只有闪电图标和名字，不打勾，
 * 开着是实心闪电、关着是虚线闪电；开着时按钮上的表盘压在一道描边大闪电上。模型不支持思考强度时菜单里只有这一组。
 *
 * [speed] 有可选的档位时（Codex）菜单末尾另有一组速度档；比标准快时按钮同样压上闪电。
 *
 * 菜单每一档前面都有图标（思考强度是对应格数的刻度表，速度档是虚线、实心、一道叠半道的闪电），选中的不打勾，图标和文字用主题色。
 */
@Composable
fun EffortChip(
    effort: String?,
    applied: String?,
    enabled: Boolean = true,
    allowed: List<String>,
    onChange: (String?) -> Unit,
    ultracode: Boolean? = null,
    onUltracode: (Boolean) -> Unit = {},
    speed: ComposerSpeed = ComposerSpeed(),
    onSpeed: (String) -> Unit = {},
) {
    val lang = UiLanguage.current
    val shownLevels = remember(allowed, lang) { filterEffortLevels(allowed) }
    if (shownLevels.isEmpty() && ultracode == null && speed.choices.isEmpty()) return
    val choose by rememberUpdatedState(onChange)
    val toggleUltracode by rememberUpdatedState(onUltracode)
    val chooseSpeed by rememberUpdatedState(onSpeed)
    val defaultText =
        if (effort == null && applied != null)
            Strings.composerEffortDefaultApplied(effortLabel(applied).orEmpty())
        else Strings.composerEffortDefault()
    val entries =
        remember(defaultText, effort, shownLevels, ultracode, speed, lang) {
            effortMenuEntries(
                defaultText,
                effort,
                shownLevels,
                ultracode,
                { toggleUltracode(it) },
                speed,
                { chooseSpeed(it) },
            ) {
                choose(it)
            }
        }
    // 第几档，从 1 数；不知道是哪档时为 0
    val active = effort ?: applied
    val level = shownLevels.indexOfFirst { it.first == active } + 1
    val ultracodeOn = ultracode == true
    val faster = speed.fasterLabel
    val bolt = ultracodeOn || faster != null
    val gauge =
        remember(level, shownLevels.size, bolt) { effortGauge(level, shownLevels.size, bolt) }
    val levelText = effortLabel(effort) ?: defaultText
    BarMenuButton(
        description =
            when {
                ultracodeOn -> Strings.composerEffortDescriptionUltracode(levelText)
                faster != null -> Strings.composerEffortDescriptionSpeed(levelText, faster)
                else -> Strings.composerEffortDescription(levelText)
            },
        entries = entries,
        enabled = enabled,
    ) {
        Icon(imageVector = gauge, contentDescription = null)
    }
}

internal fun effortMenuEntries(
    defaultText: String,
    effort: String?,
    shownLevels: List<Pair<String, String>>,
    ultracode: Boolean? = null,
    onUltracode: (Boolean) -> Unit = {},
    speed: ComposerSpeed = ComposerSpeed(),
    onSpeed: (String) -> Unit = {},
    onPick: (String?) -> Unit,
): List<MenuEntry> {
    // 第几档的刻度表，从 1 数；「默认」和当前模型不支持的档位不知道是第几档，刻度全暗
    fun choice(value: String?, label: String, level: Int = 0) =
        MenuItem(
            text = label,
            icon = effortGauge(level, shownLevels.size),
            selected = value == effort,
            check = false,
            onClick = { onPick(value) },
        )
    val items = buildList {
        add(choice(null, defaultText))
        shownLevels.forEachIndexed { index, (value, label) -> add(choice(value, label, index + 1)) }
        if (effort != null && shownLevels.none { it.first == effort }) {
            add(choice(effort, effortLabel(effort) ?: effort))
        }
    }
    val levels = MenuEntry(items = items)
    val extra = buildList {
        if (speed.choices.isNotEmpty()) add(speedGroup(speed, onSpeed))
        if (ultracode != null) add(ultracodeGroup(ultracode, onUltracode))
    }
    // 模型不支持思考强度、只为 Ultracode 或速度档露出来时不列档位（选过的照列，好退回默认）
    val showLevels = shownLevels.isNotEmpty() || effort != null || extra.isEmpty()
    return if (showLevels) listOf(levels) + extra else extra
}

private fun speedGroup(speed: ComposerSpeed, onSpeed: (String) -> Unit): MenuEntry =
    MenuEntry(
        items =
            speed.choices.map { (value, label) ->
                MenuItem(
                    text = label,
                    icon = speedIcon(value),
                    selected = value == speed.active,
                    check = false,
                    onClick = { onSpeed(value) },
                )
            },
    )

private fun speedIcon(value: String): ImageVector =
    when (value) {
        ComposerSpeed.STANDARD -> ZetaIcons.UltracodeOff
        ComposerSpeed.ULTRAFAST -> ZetaIcons.BoltDouble
        else -> ZetaIcons.UltracodeOn
    }

private fun ultracodeGroup(on: Boolean, onToggle: (Boolean) -> Unit): MenuEntry {
    val toggle =
        MenuItem(
            text = ULTRACODE,
            icon = if (on) ZetaIcons.UltracodeOn else ZetaIcons.UltracodeOff,
            stateDescription =
                if (on) Strings.composerUltracodeOn() else Strings.composerUltracodeOff(),
            onClick = { onToggle(!on) },
        )
    return MenuEntry(items = listOf(toggle))
}

/** Claude Code 的产品名，各语言都不翻译。 */
private const val ULTRACODE = "Ultracode"

private val EffortGaugeCache = ConcurrentHashMap<Long, ImageVector>()

/** 思考强度的刻度表（按格数、档位与 Ultracode 缓存）：[steps] 格刻度，亮 [level] 格（0 是不知道档位），[ultracode] 时压在闪电上。 */
fun effortGauge(level: Int, steps: Int, ultracode: Boolean = false): ImageVector {
    val count = steps.coerceAtLeast(1)
    val clamped = level.coerceIn(0, count)
    val key = (count.toLong() shl 32) or (clamped.toLong() shl 1) or (if (ultracode) 1L else 0L)
    return EffortGaugeCache.computeIfAbsent(key) { ZetaIcons.gauge(clamped, count, ultracode) }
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
fun UsageButton(usage: UsageView, onClick: () -> Unit) {
    val percent = usage.fraction?.let { (it * 100).toInt() }
    BarButton(
        description =
            percent?.let { Strings.composerContextUsagePercent(it) }
                ?: usage.context
                    .takeIf { usage.contextKnown && it.isNotEmpty() }
                    ?.let { Strings.composerContextUsageTokens(it) }
                ?: Strings.composerContextUsage(),
        onClick = onClick,
    ) {
        ContextRing(usage.fraction)
    }
}

/**
 * 上下文圆环：Miuix 的定量圆环，画在底栏图标位（[IconButtonSize.Medium.icon]）正中，外径按 [ZetaIcons.ROUND_OUTER]
 * 折算，和思考强度的刻度表一样大、一样和按钮同心； 前景取底栏统一单色（[LocalContentColor]），轨道用半透明字色；[fraction] 不知道时只画轨道。
 */
@Composable
private fun ContextRing(fraction: Float?) {
    val colors = MiuixTheme.colorScheme
    val ink = LocalContentColor.current
    Box(Modifier.size(IconButtonSize.Medium.icon), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(
            progress = fraction ?: 0f,
            colors =
                ProgressIndicatorDefaults.progressIndicatorColors(
                    foregroundColor = if (fraction == null) Color.Transparent else ink,
                    backgroundColor =
                        colors.onBackground.copy(alpha = if (colors.isDark) 0.16f else 0.12f),
                ),
            strokeWidth = RING_STROKE,
            size = IconButtonSize.Medium.icon * ZetaIcons.ROUND_OUTER / 24f,
        )
    }
}

/** 用量统计：订阅额度（[quota]）、上下文占用、本对话累计、各轮明细，底部是一键压缩。 */
@Composable
fun UsageDialog(
    visible: Boolean,
    usage: UsageView,
    canCompact: Boolean,
    onCompact: () -> Unit,
    onDismissRequest: () -> Unit,
    quota: (@Composable () -> Unit)? = null,
) {
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismissRequest,
        title = Strings.composerUsageTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.composerCompact(),
                    // 还没有上下文的数（一轮都没答完）时没有可压缩的
                    enabled = canCompact && usage.contextKnown,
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
            ContextSection(usage)
        }
        if (usage.showTotals) {
            GlassSectionCard(insideMargin = UsageCardPadding) { TotalsSection(usage) }
        }
        if (usage.turns.isNotEmpty()) {
            GlassSectionCard(insideMargin = UsageCardPadding) { TurnsSection(usage) }
        }
    }
}

/** 本对话累计：各类 token 和费用，有缺的注明。 */
@Composable
private fun TotalsSection(usage: UsageView) {
    UsageSectionHeader(
        Strings.composerTotals(),
        if (usage.turnCount == 0) null else Strings.composerTurnCount(usage.turnCount),
    )
    TotalsLines(usage)
    val notes = totalsNotes(usage)
    if (notes.isNotEmpty()) SmallNote(notes, Modifier.padding(top = 8.dp))
}

@Composable
private fun TotalsLines(usage: UsageView) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        StatLine(Strings.composerInput(), usage.input)
        if (usage.showCacheRead) {
            StatLine(Strings.composerCacheRead(), usage.cacheRead)
            if (usage.cacheHitRate.isNotEmpty()) {
                StatLine(Strings.composerCacheRate(), usage.cacheHitRate)
            }
        }
        if (usage.showCacheWrite) {
            StatLine(Strings.composerCacheWrite(), usage.cacheWrite)
        }
        StatLine(Strings.composerOutput(), usage.output)
        StatLine(Strings.composerCost(), usage.cost.ifEmpty { "—" })
    }
}

/** 各轮明细（中枢已按新在前排好并截断到最近 50 轮）。 */
@Composable
private fun TurnsSection(usage: UsageView) {
    UsageSectionHeader(Strings.composerPerTurn(), null)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        for (turn in usage.turns) {
            key(turn.n) { TurnRow(turn) }
        }
    }
}

@Composable
private fun ContextSection(usage: UsageView) {
    UsageSectionHeader(Strings.composerContext(), usage.context.ifEmpty { null })
    val detail = contextNotes(usage)
    usage.fraction?.let { fraction ->
        val color = levelColor(usage.level)
        UsageBar(fraction, color)
        if (detail.isNotEmpty()) Spacer(Modifier.height(8.dp))
    }
    if (detail.isNotEmpty()) {
        SmallNote(detail.joinToString("\n"))
    }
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

@Composable
private fun TurnRow(turn: UsageTurnView) {
    val colors = MiuixTheme.colorScheme
    Column(modifier = Modifier.fillMaxWidth()) {
        StatLine(
            Strings.composerTurnNumber(turn.n.toString()) +
                if (turn.duration.isNotEmpty()) " · ${turn.duration}" else "",
            turn.cost.ifEmpty { "—" },
        )
        if (turn.detail.isNotEmpty()) {
            Text(
                text = turn.detail,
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
