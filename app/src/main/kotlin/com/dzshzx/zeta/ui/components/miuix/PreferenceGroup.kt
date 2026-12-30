package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.noticeIcon
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** [PreferenceGroup] 花括号里的写法：每一行写进一个 `item { }`，[key] 让前面的行增减时这一行留住自己的状态。 */
interface PreferenceGroupScope {
    fun item(key: Any? = null, content: @Composable () -> Unit)
}

private class PreferenceGroupScopeImpl : PreferenceGroupScope {
    val rows = mutableListOf<Pair<Any?, @Composable () -> Unit>>()

    override fun item(key: Any?, content: @Composable () -> Unit) {
        rows += key to content
    }
}

val CardGroupHorizontalPadding = ZetaSpacing.Md

val CardRowHorizontalPadding = ZetaSpacing.Lg

/** 分组卡里自绘内容行的内边距。普通设置行由 Miuix 自带边距，无需再加。 */
val CardRowPadding = PaddingValues(horizontal = CardRowHorizontalPadding, vertical = ZetaSpacing.Md)

val CardGroupBottomGap = ZetaSpacing.Md

val CardFooterGap = ZetaSpacing.Sm

val CardTextInset = CardGroupHorizontalPadding + CardRowHorizontalPadding

/**
 * 设置页的一组：分类标题、圆角卡片里的一组设置行、卡片下面的说明文字。行用 Miuix 的设置项（SwitchPreference、ArrowPreference、
 * DropdownPreference、BasicComponent……）写在 `item { }` 里；HyperOS 的卡片里行与行之间不画分隔线。
 * 在面板内（[LocalInPanelSurface]）自动改用 [SheetSectionCard]，普通页面使用 `Card`。
 */
@Composable
fun PreferenceGroup(
    modifier: Modifier = Modifier,
    title: String? = null,
    footer: String? = null,
    content: PreferenceGroupScope.() -> Unit,
) {
    val rows = PreferenceGroupScopeImpl().apply(content).rows
    val inPanel = LocalInPanelSurface.current
    GroupFrame(title, footer, modifier) {
        if (inPanel) {
            SheetSectionCard { PreferenceRows(rows) }
        } else {
            ZetaCard { PreferenceRows(rows) }
        }
    }
}

@Composable
private fun PreferenceRows(rows: List<Pair<Any?, @Composable () -> Unit>>) {
    rows.forEachIndexed { index, (rowKey, row) -> key(rowKey ?: index) { row() } }
}

@Composable
internal fun GroupFrame(
    title: String?,
    footer: String?,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    Column(modifier) {
        if (title != null) SmallTitle(text = title, modifier = Modifier.semantics { heading() })
        Box(
            Modifier.fillMaxWidth()
                .padding(horizontal = CardGroupHorizontalPadding)
                .padding(bottom = if (footer == null) CardGroupBottomGap else 0.dp),
            propagateMinConstraints = true,
        ) {
            content()
        }
        if (footer != null) {
            FooterHint(summary = footer, modifier = Modifier.padding(top = CardFooterGap))
        }
    }
}

@Composable
fun FooterHint(summary: String, modifier: Modifier = Modifier) {
    Text(
        text = summary,
        style = MiuixTheme.textStyles.body2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        modifier =
            modifier
                .fillMaxWidth()
                .padding(horizontal = CardTextInset)
                .padding(bottom = CardGroupBottomGap),
    )
}

@Composable
fun LoadingRow(text: String = Strings.commonReading()) {
    BasicComponent(title = text, endActions = { LoadingSpinner() })
}

/**
 * 分组卡片里没有内容时的一行（列表为空、读不出来、暂不可用），置灰、不可点；[summary] 写原因或下一步怎么做。放在 [PreferenceGroup] 的 `item { }` 里。
 */
@Composable
fun EmptyRow(title: String, summary: String? = null) {
    BasicComponent(title = title, summary = summary, enabled = false)
}

/**
 * 分组卡片里一句要留意的话（和别的行在同一张卡片里的告警、风险说明）：行首是 [tone] 色的图标（和提示块 NoticeBlock 同一套），标题和说明用默认字色。单独放在页面上的用
 * NoticeBlock。放在 [PreferenceGroup] 的 `item { }` 里。
 */
@Composable
fun NoticeRow(
    title: String,
    tone: StatusTone,
    summary: String? = null,
    onClick: (() -> Unit)? = null,
    endActions: (@Composable RowScope.() -> Unit)? = null,
) {
    BasicComponent(
        title = title,
        summary = summary,
        startAction = { SettingsIcon(noticeIcon(tone), tint = statusColor(tone)) },
        endActions = endActions,
        onClick = onClick,
    )
}

/** 列表行 24dp 行首图标。 */
@Composable
fun SettingsIcon(icon: ImageVector, enabled: Boolean = true, tint: Color = Color.Unspecified) {
    val colors = MiuixTheme.colorScheme
    Icon(
        imageVector = icon,
        contentDescription = null,
        modifier = Modifier.size(ZetaIconSize.Xxl),
        tint = if (enabled) tint.takeOrElse { colors.primary } else colors.disabledOnSurface,
    )
}

/**
 * 分组卡片里某一块读不出来时的一行（目录列表、配置、日志没取到，页面别的部分照常可用）：出错的 [NoticeRow]，标题 [title] 是出了什么事，[summary]
 * 是补充说明，行尾是重试 [onRetry]。整个页面都没内容时用 [PageMessage]。放在 [PreferenceGroup] 的 `item { }` 里。
 */
@Composable
fun ErrorRow(title: String, summary: String? = null, onRetry: (() -> Unit)? = null) {
    NoticeRow(
        title = title,
        tone = StatusTone.Error,
        summary = summary,
        endActions =
            onRetry?.let { retry ->
                {
                    RowEndIconButton(
                        MiuixSymbolIcons.Refresh,
                        Strings.commonRetry(),
                        onClick = retry,
                    )
                }
            },
    )
}

@Composable
fun RowEndIconButton(
    icon: ImageVector,
    contentDescription: String,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    FlatIconButton(
        icon = icon,
        contentDescription = contentDescription,
        size = IconButtonSize.Medium,
        modifier = Modifier.offset(x = IconButtonSize.Medium.inset),
        enabled = enabled,
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        onClick = onClick,
    )
}

/**
 * 设置行右侧显示的当前值，放进行的 endActions：`endActions = { PreferenceValue("跟随系统") }`。要按状态上色（出错）时给 [color]。
 * [color] 为 Unspecified 时按这一行是否禁用上色，和行能不能点无关：能点的值和只读的值（版本号、「当前」、已用时长）都用 Miuix 的值色
 * `onSurfaceVariantActions`；只有禁用的行（[enabled] 为 false，和行的 enabled 一致）用禁用色
 * `disabledOnSecondaryVariant`。只读的值也用禁用色会让人以为这一行坏了、点不了是出了问题。标题加值的一行用 `ValueRow`，它把行的 enabled 传过来。
 */
@Composable
fun RowScope.PreferenceValue(
    text: String,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    enabled: Boolean = true,
) {
    Text(
        text = text,
        modifier = Modifier.weight(1f, fill = false).then(modifier),
        style = MiuixTheme.textStyles.body2,
        color =
            color.takeOrElse {
                if (enabled) MiuixTheme.colorScheme.onSurfaceVariantActions
                else MiuixTheme.colorScheme.disabledOnSecondaryVariant
            },
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )
}
