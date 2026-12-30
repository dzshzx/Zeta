package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ActionPillGroup
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

fun allSelected(selected: Set<String>, scope: List<SessionSummary>): Boolean =
    scope.isNotEmpty() && scope.all { it.id in selected }

fun toggleAll(selected: Set<String>, scope: List<SessionSummary>): Set<String> {
    val ids = scope.mapTo(HashSet()) { it.id }
    return if (allSelected(selected, scope)) selected - ids else selected + ids
}

fun chosenSessions(scope: List<SessionSummary>, selected: Set<String>): List<SessionSummary> =
    scope.filter {
        it.id in selected
    }

fun archiveAction(chosen: List<SessionSummary>): Boolean =
    chosen.isEmpty() || !chosen.all { it.archived }

fun endable(chosen: List<SessionSummary>): List<SessionSummary> = chosen.filter {
    it.live && it.canEnd
}

class ConfirmPrompt(
    val title: String,
    val summary: String,
    val confirmText: String,
    val action: () -> Unit,
)

fun inProgress(session: SessionSummary, isActive: (String) -> Boolean): Boolean =
    session.external || isActive(session.id)

fun deletable(
    chosen: List<SessionSummary>,
    isActive: (String) -> Boolean,
): List<SessionSummary> = chosen.filterNot { inProgress(it, isActive) }

/**
 * 单条删除的确认框。打开那一刻就定下是只提示（[Blocked]：正在进行，只有“知道了”）还是确认删除（[Confirm]），开着的时候不再变：
 * 否则对话恰好在框开着时结束，“知道了”会在手指下面变成同一位置的“删除”，一点就删掉了。
 */
sealed interface DeletePrompt {
    val session: SessionSummary

    data class Blocked(override val session: SessionSummary) : DeletePrompt

    data class Confirm(override val session: SessionSummary) : DeletePrompt
}

fun deletePrompt(session: SessionSummary, isActive: (String) -> Boolean): DeletePrompt =
    if (deletable(listOf(session), isActive).isEmpty()) DeletePrompt.Blocked(session)
    else DeletePrompt.Confirm(session)

/**
 * 在确认框里点了“删除”以后真正删的那个：只提示的框不删；框开着时才开始进行的（定时任务、通知触发、别处的 CLI 接上了它）也不删， 因为删除会结束它的对话进程。批量删除在点“删除”时同样用
 * [deletable] 再筛一遍。
 */
fun confirmedDeletion(
    prompt: DeletePrompt?,
    isActive: (String) -> Boolean,
): SessionSummary? =
    (prompt as? DeletePrompt.Confirm)?.session?.takeIf {
        deletable(listOf(it), isActive).isNotEmpty()
    }

fun combineExports(parts: List<ExportedMarkdown>): String =
    parts.singleOrNull()?.markdown
        ?: parts.joinToString("\n---\n\n") { it.markdown.trimEnd() + "\n" }

@Composable
fun SelectionHeader(
    count: Int,
    allSelected: Boolean,
    canSelectAll: Boolean,
    onToggleAll: () -> Unit,
    onExit: () -> Unit,
) {
    PaneTopBarRow {
        Text(
            text =
                if (count > 0) Strings.sidebarSelectedCount(count)
                else Strings.sidebarSelectConversations(),
            style = MiuixTheme.textStyles.title4.copy(fontWeight = ZetaFontWeight.PageTitle),
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(ZetaSpacing.Sm))
        ActionPillGroup {
            FlatIconButton(
                icon = MiuixSymbolIcons.SelectAll,
                contentDescription =
                    if (allSelected) Strings.sidebarSelectNone() else Strings.sidebarSelectAll(),
                size = IconButtonSize.Large,
                enabled = canSelectAll,
                tint =
                    if (allSelected) MiuixTheme.colorScheme.primary
                    else MiuixTheme.colorScheme.onBackground,
                onClick = onToggleAll,
            )
            FlatIconButton(
                icon = MiuixSymbolIcons.Close1,
                contentDescription = Strings.sidebarExitSelection(),
                size = IconButtonSize.Large,
                onClick = onExit,
            )
        }
    }
}

private class SelectionBarItem(
    val icon: ImageVector,
    val label: String,
    val enabled: Boolean,
    val destructive: Boolean = false,
    val onClick: () -> Unit,
)

/** 多选时的底部轻量横向动作条：归档或取消归档、导出、结束、删除（红色）。没选中时都不能点，选中的都已结束时「结束」不能点（[onEnd] 为 null）。 */
@Composable
fun SelectionActions(
    count: Int,
    archive: Boolean,
    onArchive: () -> Unit,
    onExport: () -> Unit,
    /** 结束选中的；选中的都已结束时为 null，按钮不能点。 */
    onEnd: (() -> Unit)?,
    onDelete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val enabled = count > 0
    val colors = MiuixTheme.colorScheme
    val items =
        listOf(
            SelectionBarItem(
                icon = if (archive) ZetaIcons.Archive else ZetaIcons.Unarchive,
                label = if (archive) Strings.sidebarArchive() else Strings.sidebarUnarchive(),
                enabled = enabled,
                onClick = onArchive,
            ),
            SelectionBarItem(
                icon = MiuixSymbolIcons.Download,
                label = Strings.sidebarExport(),
                enabled = enabled,
                onClick = onExport,
            ),
            SelectionBarItem(
                icon = ZetaIcons.Exit,
                label = Strings.sidebarEnd(),
                enabled = onEnd != null,
                onClick = { onEnd?.invoke() },
            ),
            SelectionBarItem(
                icon = MiuixSymbolIcons.Delete,
                label = Strings.sidebarDelete(),
                enabled = enabled,
                destructive = true,
                onClick = onDelete,
            ),
        )
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(horizontal = PaneHorizontalPadding, vertical = BottomBarVerticalPadding)
                .chatPanelSurface()
                .pointerInput(Unit) { detectTapGestures {} }
                .padding(horizontal = ZetaSpacing.XsPlus, vertical = ZetaSpacing.Xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        InPanelSurface {
            items.forEachIndexed { index, item ->
                if (index > 0) {
                    Box(
                        Modifier.width(0.5.dp)
                            .height(18.dp)
                            .background(colors.dividerLine.copy(alpha = 0.6f)),
                    )
                }
                SelectionActionItem(item, Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun SelectionActionItem(item: SelectionBarItem, modifier: Modifier = Modifier) {
    val colors = MiuixTheme.colorScheme
    val contentColor =
        when {
            !item.enabled -> colors.disabledOnSurface
            item.destructive -> colors.error
            else -> colors.onBackground
        }
    Column(
        modifier =
            modifier
                .heightIn(min = 48.dp)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = rememberSquircleIndication(ZetaCorner.Panel),
                    enabled = item.enabled,
                    role = Role.Button,
                    onClick = item.onClick,
                )
                .padding(horizontal = ZetaSpacing.Xs, vertical = ZetaSpacing.XsPlus),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(3.dp, Alignment.CenterVertically),
    ) {
        Icon(
            imageVector = item.icon,
            contentDescription = null,
            modifier = Modifier.size(ZetaIconSize.Lg),
            tint = contentColor,
        )
        Text(
            text = item.label,
            style = MiuixTheme.textStyles.footnote2,
            color = contentColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
