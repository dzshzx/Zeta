package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.key
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.noticeIcon
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassCard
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

/** 卡片分组离屏幕边的标准水平外边距（与 Miuix `Card` / 玻璃顶栏一致）。 */
val CardGroupHorizontalPadding = 12.dp

/** 卡片内部行的标准水平内边距（与 `BasicComponentDefaults.InsideMargin` 一致）。 */
val CardRowHorizontalPadding = 16.dp

/** 卡片分组底部留给下一组的标准间距。 */
val CardGroupBottomGap = 12.dp

/** 卡片底部紧接 [FooterHint] 时的标准间距。 */
val CardFooterGap = 8.dp

/** 页面底板文字与分组卡片内文字对齐的标准水平缩进（`12dp + 16dp = 28dp`，与 `SmallTitle` 一致）。 */
val CardTextInset = CardGroupHorizontalPadding + CardRowHorizontalPadding

/**
 * 设置页的一组：分类标题、圆角卡片里的一组设置行、卡片下面的说明文字。行用 Miuix 的设置项（SwitchPreference、ArrowPreference、
 * DropdownPreference、BasicComponent……）写在 `item { }` 里；HyperOS 的卡片里行与行之间不画分隔线。
 * 在玻璃面板内（[LocalOnGlassPanel]）自动改用 `GlassCard`，普通页面使用 `Card`。
 */
@Composable
fun PreferenceGroup(
    modifier: Modifier = Modifier,
    title: String? = null,
    footer: String? = null,
    content: PreferenceGroupScope.() -> Unit,
) {
    val rows = PreferenceGroupScopeImpl().apply(content).rows
    val onGlass = LocalOnGlassPanel.current
    GroupFrame(title, footer, modifier) {
        if (onGlass) {
            GlassCard {
                CompositionLocalProvider(LocalOptionRowPadding provides CardRowHorizontalPadding) {
                    PreferenceRows(rows)
                }
            }
        } else {
            Card { PreferenceRows(rows) }
        }
    }
}

@Composable
private fun PreferenceRows(rows: List<Pair<Any?, @Composable () -> Unit>>) {
    rows.forEachIndexed { index, (rowKey, row) -> key(rowKey ?: index) { row() } }
}

/**
 * 一组的框架（[PreferenceGroup]、[FieldGroup] 共用）：分类标题 [title]，[content] 离屏幕边 12dp、横向撑满、离下一组 12dp（照 Miuix
 * 的示例和 Eta 的设置页），下面接说明 [footer]。
 */
@Composable
internal fun GroupFrame(
    title: String?,
    footer: String?,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    Column(modifier) {
        if (title != null) SmallTitle(text = title)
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

/**
 * 直接放在页面底板上的一段说明：卡片下面、列表末尾、页顶副标题（照 Eta 的 FooterHint）。成句的说明要读得清，颜色用 onSurfaceVariantSummary；偏淡的
 * onBackgroundVariant 只留给分组小标题、字段名这类短标签和占位的字、图标。卡片、对话框、面板里的小号说明用 [SmallNote]。出错或告警不用它染色，用提示块
 * ListNotice。
 */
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

/** 分组卡片里的一行「正在读取」，右边转圈。放在 [PreferenceGroup] 的 `item { }` 里，内容到了换成真正的行。 */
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
        // 和别的行的行首图标一样大
        startAction = { SettingsIcon(noticeIcon(tone), tint = statusColor(tone)) },
        endActions = endActions,
        onClick = onClick,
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

/** 行尾的图标按钮（重试、编辑），放进行的 endActions。让出按钮外框比图标多的那一圈，图标的右缘和别的行行尾的内容对齐；图标用读得清的灰， 不抢标题。 */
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
        // 放不下时（译文比中文长）显示省略号，不在词边界上悄悄截掉后半
        overflow = TextOverflow.Ellipsis,
    )
}
