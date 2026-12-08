package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.endConfirmSummary
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.GlassActionPillGroup
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.PageTopBarBottomPadding
import com.dzshzx.zeta.ui.components.miuix.PageTopBarRowHeight
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 侧栏的多选：选几条会话，一起归档或取消归档、导出、结束、删除。做法照 Eta 模型列表的多选：
// 顶部换成“已选 N 个”和全选，底部换成操作按钮，返回键退出多选。

/** [scope]（当前看得到的那些会话）是不是都选上了。 */
fun allSelected(selected: Set<String>, scope: List<SessionSummary>): Boolean =
    scope.isNotEmpty() && scope.all { it.id in selected }

/** 全选或全不选 [scope]；别处选中的（比如搜索前选的）不动。 */
fun toggleAll(selected: Set<String>, scope: List<SessionSummary>): Set<String> {
    val ids = scope.mapTo(HashSet()) { it.id }
    return if (allSelected(selected, scope)) selected - ids else selected + ids
}

/** 当前多选命中的会话：按当前可见列表 [scope] 的顺序筛选，已经不在其中的不算。 */
fun chosenSessions(scope: List<SessionSummary>, selected: Set<String>): List<SessionSummary> =
    scope.filter {
        it.id in selected
    }

/** 底部那个按钮是归档（true）还是取消归档（false）：选中的全是已归档的才是取消归档。 */
fun archiveAction(chosen: List<SessionSummary>): Boolean =
    chosen.isEmpty() || !chosen.all { it.archived }

/** 选中的会话里能结束的：还在运行的（[SessionSummary.live]），已经结束的跳过。 */
fun endable(chosen: List<SessionSummary>): List<SessionSummary> = chosen.filter { it.live }

/** 先问再做的一件事：标题、说明和确认按钮上的字在打开时定下，确认后做 [action]。侧栏的结束、归档都用它。 */
class ConfirmPrompt(
    val title: String,
    val summary: String,
    val confirmText: String,
    val action: () -> Unit,
)

/**
 * 结束 [sessions] 的确认框，确认后做 [onConfirm]。说明：一个时说它在别处运行（会停掉那边的进程）、还在进行还是闲着；几个时说
 * 其中有没有还在进行或在别处运行的。侧栏里结束一律先问：列表上看不出它在做什么，一点就停掉不合适。
 */
fun endPrompt(
    sessions: List<SessionSummary>,
    isActive: (String) -> Boolean,
    onConfirm: () -> Unit,
): ConfirmPrompt {
    val title =
        if (sessions.size == 1) Strings.chatEndTitle() else Strings.sidebarEndMany(sessions.size)
    return ConfirmPrompt(title, endSummary(sessions, isActive), Strings.chatEnd(), onConfirm)
}

/** 结束 [sessions] 的说明（结束、归档还在运行的都用它；同桌面版的 endSummary）。 */
private fun endSummary(sessions: List<SessionSummary>, isActive: (String) -> Boolean): String {
    val busy = sessions.any { inProgress(it, isActive) }
    val one = sessions.singleOrNull()
    return when {
        one != null -> endConfirmSummary(one.external, handoff = null, busy = busy)
        busy -> Strings.sidebarEndManySummaryActive()
        else -> Strings.sidebarEndManySummaryIdle()
    }
}

/**
 * 归档（[archive] 为真）[sessions] 前要不要先问：其中有还在运行的（[endable]）时，同结束一样问（说明同 [endPrompt]）， 确认后把还在运行的交给
 * [onConfirm]（结束它们再归档）；都已结束或是取消归档时是 null，直接做。
 */
fun archivePrompt(
    sessions: List<SessionSummary>,
    archive: Boolean,
    isActive: (String) -> Boolean,
    onConfirm: (running: List<SessionSummary>) -> Unit,
): ConfirmPrompt? {
    val live = endable(sessions)
    if (!archive || live.isEmpty()) return null
    val title =
        if (sessions.size == 1) Strings.sidebarArchiveRunningTitle()
        else Strings.sidebarArchiveMany(sessions.size)
    return ConfirmPrompt(title, endSummary(live, isActive), Strings.sidebarArchive()) {
        onConfirm(live)
    }
}

/** 正在进行：Zeta 里在跑、等确认、后台任务没完，或别处的 Claude Code 开着它。删除时跳过它，结束时确认框说会一并停掉。 */
fun inProgress(session: SessionSummary, isActive: (String) -> Boolean): Boolean =
    session.external || isActive(session.id)

/** 选中的会话里能删的：正在进行的（[inProgress]）不删。 */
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
 * 在确认框里点了“删除”以后真正删的那个：只提示的框不删；框开着时才开始进行的（定时任务、通知触发、别处的 Claude Code 接上了它）也不删，
 * 因为删除会结束它的对话进程。批量删除在点“删除”时同样用 [deletable] 再筛一遍。
 */
fun confirmedDeletion(
    prompt: DeletePrompt?,
    isActive: (String) -> Boolean,
): SessionSummary? =
    (prompt as? DeletePrompt.Confirm)?.session?.takeIf {
        deletable(listOf(it), isActive).isNotEmpty()
    }

/** 导出存成的文件内容：一个会话是它的导出原样；几个会话各自照原样，中间用分隔线隔开。 */
fun combineExports(parts: List<ExportedMarkdown>): String =
    parts.singleOrNull()?.markdown
        ?: parts.joinToString("\n---\n\n") { it.markdown.trimEnd() + "\n" }

/** 多选时的顶部：左侧标题（已选几个 / 选择对话），右侧全选与圆形玻璃关闭钮。 */
@Composable
fun SelectionHeader(
    count: Int,
    allSelected: Boolean,
    canSelectAll: Boolean,
    onToggleAll: () -> Unit,
    onExit: () -> Unit,
) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(bottom = PageTopBarBottomPadding)
                .heightIn(min = PageTopBarRowHeight)
                .padding(horizontal = PaneHorizontalPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text =
                if (count > 0) Strings.sidebarSelectedCount(count)
                else Strings.sidebarSelectConversations(),
            style = MiuixTheme.textStyles.title4.copy(fontWeight = FontWeight.SemiBold),
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(8.dp))
        GlassActionPillGroup {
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
                .padding(horizontal = 6.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OnGlassPanel {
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

/** 多选底栏中的单项操作：上方图标 + 下方短字，保持 48dp 最小触控高度与圆角点击态。 */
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
                .clip(SquircleShape(ZetaCorner.M))
                .clickable(enabled = item.enabled, role = Role.Button, onClick = item.onClick)
                .padding(horizontal = 4.dp, vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(3.dp, Alignment.CenterVertically),
    ) {
        Icon(
            imageVector = item.icon,
            contentDescription = null,
            modifier = Modifier.size(18.dp),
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
