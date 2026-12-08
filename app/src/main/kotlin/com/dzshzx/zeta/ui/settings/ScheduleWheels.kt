package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogSummaryText
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.rememberRetained
import java.time.LocalDate
import java.time.LocalTime
import java.time.Month
import java.time.YearMonth
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import top.yukonga.miuix.kmp.basic.NumberPicker
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 选时间、日期、数字的底部面板：面板里并排几列 Miuix 的 NumberPicker 滚轮（WheelColumn），各列平分宽度。

/** 选日期时最远能选到几年以后。 */
private const val DatePickYears = 5L

/** 每次从关闭变为打开时换一个新值，关闭期间保持上一个：对话框里的值按它重新从初始值取，取消后退场动画期间也不跳回去。 */
@Composable
internal fun rememberOpening(visible: Boolean): Any? =
    rememberRetained(remember(visible) { if (visible) Any() else null })

/** 一列滚轮，后面可以跟一个单位（和选中行对齐）。无单位时铺满列宽，带单位时按该列最宽文案随字号实测宽度，让单位紧贴数字居中。 */
@Composable
private fun RowScope.WheelColumn(
    value: Int,
    onValueChange: (Int) -> Unit,
    range: IntRange,
    unit: String? = null,
    wrapAround: Boolean = false,
    label: (Int) -> String = { it.toString() },
) {
    Row(
        modifier = Modifier.weight(1f),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val pickerModifier =
            if (unit == null) Modifier.fillMaxWidth()
            else Modifier.weight(1f, fill = false).width(rememberWheelWidth(range, label))
        NumberPicker(
            value = value,
            onValueChange = onValueChange,
            modifier = pickerModifier,
            range = range,
            label = label,
            wrapAround = wrapAround,
        )
        if (unit != null) {
            Spacer(Modifier.width(2.dp))
            Text(
                unit,
                style = MiuixTheme.textStyles.body2,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
}

/** 按 `NumberPicker` 选中态 `title1` 字号实测该列最宽标签宽度（随字体缩放自适应），外加左右留白，避免截断或把单位推向边缘。 */
@Composable
private fun rememberWheelWidth(range: IntRange, label: (Int) -> String): Dp {
    val measurer = rememberTextMeasurer()
    val style = MiuixTheme.textStyles.title1
    val density = LocalDensity.current
    return remember(range, label, style, density) {
        val sample = listOf(range.first, range.last).map(label).maxByOrNull { it.length }.orEmpty()
        val widestPx = measurer.measure(text = sample, style = style, maxLines = 1).size.width
        with(density) { widestPx.toDp() + 24.dp }.coerceAtLeast(56.dp)
    }
}

/** 放滚轮的底部面板：确认文字是「确定」，滚轮在说明下面并排、竖直居中；关闭嵌套与外层滚动避免与滚轮拖动冲突。 */
@Composable
private fun WheelDialog(
    visible: Boolean,
    title: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    summary: String? = null,
    wheels: @Composable RowScope.() -> Unit,
) {
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismiss,
        title = title,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                ButtonBarAction(Strings.commonOk(), role = ButtonRole.Primary, onClick = onConfirm),
            )
        },
        enableNestedScroll = false,
        scrollable = false,
    ) {
        if (summary != null) DialogSummaryText(summary)
        Row(
            Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            content = wheels,
        )
    }
}

private fun twoDigits(n: Int): String = n.toString().padStart(2, '0')

/** 选时刻：时、分两列，都循环滚动。确认时调用 [onConfirm]，不自己关闭；取消、点外面、按返回调用 [onDismiss]。 */
@Composable
internal fun TimeDialog(
    visible: Boolean,
    initial: LocalTime,
    onConfirm: (LocalTime) -> Unit,
    onDismiss: () -> Unit,
) {
    val opening = rememberOpening(visible)
    var hour by remember(opening) { mutableIntStateOf(initial.hour) }
    var minute by remember(opening) { mutableIntStateOf(initial.minute) }
    WheelDialog(
        visible = visible,
        title = Strings.settingsSchedulePickTime(),
        onConfirm = { onConfirm(LocalTime.of(hour, minute)) },
        onDismiss = onDismiss,
    ) {
        WheelColumn(
            hour,
            { hour = it },
            0..23,
            unit = Strings.settingsScheduleHourUnit(),
            wrapAround = true,
            label = ::twoDigits,
        )
        WheelColumn(
            minute,
            { minute = it },
            0..59,
            unit = Strings.settingsScheduleMinuteUnit(),
            wrapAround = true,
            label = ::twoDigits,
        )
    }
}

/** 选间隔小时数：一列 1–168。 */
@Composable
internal fun HoursDialog(
    visible: Boolean,
    initial: Int,
    onConfirm: (Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val range = 1..ScheduleRule.MAX_INTERVAL_HOURS
    val opening = rememberOpening(visible)
    var hours by remember(opening) { mutableIntStateOf(initial.coerceIn(range)) }
    WheelDialog(
        visible = visible,
        title = Strings.settingsSchedulePickHours(),
        onConfirm = { onConfirm(hours) },
        onDismiss = onDismiss,
    ) {
        WheelColumn(hours, { hours = it }, range, unit = Strings.settingsScheduleHoursUnit())
    }
}

/** 选日期能选的范围：今天到 5 年后的今天（含两端）。 */
internal class DateWindow(val first: LocalDate) {
    val last: LocalDate = first.plusYears(DatePickYears)

    fun clamp(date: LocalDate): LocalDate = date.coerceIn(first, last)

    fun months(year: Int): IntRange =
        (if (year == first.year) first.monthValue else 1)..(if (year == last.year) last.monthValue
            else 12)

    fun days(year: Int, month: Int): IntRange {
        val ym = YearMonth.of(year, month)
        val start = if (ym == YearMonth.from(first)) first.dayOfMonth else 1
        val end = if (ym == YearMonth.from(last)) last.dayOfMonth else ym.lengthOfMonth()
        return start..end
    }

    /** 把 [date] 换到 [year] 年 [month] 月：日超过那个月的天数时取月末，再限制到范围内离它最近的一天。 */
    fun move(date: LocalDate, year: Int, month: Int): LocalDate {
        val ym = YearMonth.of(year, month)
        return clamp(ym.atDay(date.dayOfMonth.coerceAtMost(ym.lengthOfMonth())))
    }
}

/** 选日期：年、月、日三列，说明是当前选中的日期，滚动时跟着变。 */
@Composable
internal fun DateDialog(
    visible: Boolean,
    initial: LocalDate,
    today: LocalDate,
    onConfirm: (LocalDate) -> Unit,
    onDismiss: () -> Unit,
) {
    val opening = rememberOpening(visible)
    // 范围只在打开那一刻定下：开着时跨过午夜，已经滚好的日期不被重置
    val window = remember(opening) { DateWindow(today) }
    var date by remember(opening) { mutableStateOf(window.clamp(initial)) }
    val language = UiLanguage.current
    val locale = remember(language) { Locale.forLanguageTag(language) }
    WheelDialog(
        visible = visible,
        title = Strings.settingsSchedulePickDate(),
        summary = scheduleDateText(date, today),
        onConfirm = { onConfirm(date) },
        onDismiss = onDismiss,
    ) {
        WheelColumn(
            date.year,
            { date = window.move(date, it, date.monthValue) },
            window.first.year..window.last.year,
        )
        WheelColumn(
            date.monthValue,
            { date = window.move(date, date.year, it) },
            window.months(date.year),
            label = { Month.of(it).getDisplayName(TextStyle.SHORT, locale) },
        )
        WheelColumn(
            date.dayOfMonth,
            { date = window.clamp(date.withDayOfMonth(it)) },
            window.days(date.year, date.monthValue),
        )
    }
}

private val dateFormatters = ConcurrentHashMap<Pair<String, String>, DateTimeFormatter>()

/** 日期的写法：今年的不写年份，后面接星期几；今天、明天前面再加上「今天」「明天」。 */
internal fun scheduleDateText(date: LocalDate, today: LocalDate): String {
    val pattern =
        if (date.year == today.year) Strings.settingsScheduleDatePattern()
        else Strings.settingsScheduleDatePatternYear()
    val language = UiLanguage.current
    val formatter =
        dateFormatters.computeIfAbsent(pattern to language) { (p, lang) ->
            DateTimeFormatter.ofPattern(p, Locale.forLanguageTag(lang))
        }
    val text =
        Strings.settingsScheduleDateWeekday(
            date.format(formatter),
            Schedules.weekdayName(date.dayOfWeek),
        )
    return when (date) {
        today -> Strings.settingsScheduleToday(text)
        today.plusDays(1) -> Strings.settingsScheduleTomorrow(text)
        else -> text
    }
}
