package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.LongPressDragHandler
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import top.yukonga.miuix.kmp.basic.Checkbox
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal val RowHorizontalPadding = CardRowHorizontalPadding
internal val SessionRowVerticalMargin = 1.5.dp
private val SessionHarnessIconSize = 26.dp

internal val RowCardCorner = ZetaCorner.Card

@Immutable
internal class RowActions(
    val open: (SessionSummary) -> Unit,
    val select: (SessionSummary) -> Unit,
    val toggle: (SessionSummary) -> Unit,
    val togglePin: (SessionSummary) -> Unit,
    val rename: (SessionSummary) -> Unit,
    val copyLink: (SessionSummary) -> Unit,
    val export: (SessionSummary) -> Unit,
    val share: (SessionSummary) -> Unit,
    val archive: (SessionSummary) -> Unit,
    val end: (SessionSummary) -> Unit,
    val delete: (SessionSummary) -> Unit,
)

@Stable
internal data class RowContext(
    val currentSessionId: String?,
    val flash: String?,
    val statusOf: (String) -> SessionStatus?,
    val drafts: ComposerDrafts,
    val sessionList: SessionList,
    val conversations: ConversationStore,
    val pins: Set<String>,
    val highlight: String,
    val mode: SessionPaneMode,
    val reorderState: SessionReorderState,
    val actions: RowActions,
) {
    val selecting: Boolean
        get() = mode is SessionPaneMode.Selecting

    val selected: Set<String>
        get() = (mode as? SessionPaneMode.Selecting)?.selectedIds.orEmpty()
}

internal val LocalHostName = compositionLocalOf<((String) -> String)?> { null }

internal fun rowHostName(deviceSettings: DeviceSettingsStore): ((String) -> String)? =
    if (deviceSettings.allHosts) deviceSettings::backendName else null

internal fun rowDraft(
    drafts: ComposerDrafts,
    sessionId: String,
    currentSessionId: String?,
): String? = if (sessionId != currentSessionId) drafts.preview(sessionId) else null

internal fun rowDraft(rows: RowContext, session: SessionSummary): String? =
    rowDraft(rows.drafts, session.id, rows.currentSessionId)

@Composable
internal fun SessionItem(
    session: SessionSummary,
    rows: RowContext,
    modifier: Modifier = Modifier,
    snippet: String? = null,
    showPinMark: Boolean = true,
    draggable: Boolean = false,
    inPinnedGroup: Boolean = false,
    moveUp: (() -> Unit)? = null,
    moveDown: (() -> Unit)? = null,
) {
    val current = session.id == rows.currentSessionId
    val reorder = rows.reorderState
    val dragging = draggable && reorder.isHiddenInList(session.pinKey)
    val dragHandler =
        if (draggable) {
            remember(reorder, session, inPinnedGroup) {
                LongPressDragHandler(
                    onStart = { grabOffset -> reorder.start(session, inPinnedGroup, grabOffset.y) },
                    onDrag = { delta -> reorder.dragBy(delta.y, session.pinKey) },
                    onEnd = { commit ->
                        if (commit) reorder.finish(session.pinKey)
                        else reorder.cancelIfDragging(session.pinKey)
                    },
                )
            }
        } else {
            null
        }
    val status = whileStarted { rows.statusOf(session.id) }
    SessionRow(
        session = session,
        selected = current || session.id == rows.flash,
        status = status,
        draft = rowDraft(rows, session),
        pinned = session.pinKey in rows.pins,
        showPinMark = showPinMark,
        snippet = snippet,
        highlight = rows.highlight,
        selecting = rows.selecting,
        checked = session.id in rows.selected,
        actions = rows.actions,
        dragging = dragging,
        dragHandler = dragHandler,
        moveUp = moveUp,
        moveDown = moveDown,
        modifier = modifier,
    )
}

private fun highlighted(text: String, needle: String, color: Color): AnnotatedString =
    buildAnnotatedString {
        append(text)
        if (needle.isEmpty()) return@buildAnnotatedString
        var from = 0
        while (true) {
            val at = text.indexOf(needle, from, ignoreCase = true)
            if (at < 0) break
            addStyle(
                SpanStyle(color = color, fontWeight = ZetaFontWeight.Label),
                at,
                at + needle.length,
            )
            from = at + needle.length
        }
    }

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SessionRow(
    session: SessionSummary,
    selected: Boolean,
    status: SessionStatus?,
    /** 没发出的草稿开头的一行；没有草稿时为 null。 */
    draft: String?,
    pinned: Boolean,
    showPinMark: Boolean,
    snippet: String?,
    highlight: String,
    selecting: Boolean,
    checked: Boolean,
    actions: RowActions,
    dragging: Boolean,
    dragHandler: LongPressDragHandler?,
    moveUp: (() -> Unit)?,
    moveDown: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    val haptic = LocalHapticFeedback.current
    val currentActions by rememberUpdatedState(actions)
    val menu = remember(session, pinned) { sessionMenu(session, pinned) { currentActions } }
    val highlighted = if (selecting) checked else selected
    val showPin = showPinMark && pinned && !selecting
    val surfaceModifier = if (highlighted) Modifier.cardSurface(paneCardColor()) else Modifier
    val a11yReorder = rememberReorderSemantics(moveUp, moveDown)
    val rowStateDesc =
        listOfNotNull(
                status?.let(::statusText),
                Strings.sidebarPinnedMark().takeIf { showPin },
                Strings.tasksStateEnded().takeIf { !session.live },
            )
            .joinToString(" · ")
            .ifEmpty { null }
    val clickModifier =
        a11yReorder
            .semantics {
                if (selecting) toggleableState = ToggleableState(checked)
                else this.selected = highlighted
                if (rowStateDesc != null) stateDescription = rowStateDesc
            }
            .combinedClickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = rememberSquircleIndication(ZetaCorner.Card),
                role = if (selecting) Role.Checkbox else Role.Button,
                onClick = { rowClick(session, selecting, actions) },
                onLongClick =
                    if (selecting) {
                        {
                            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.toggle(session)
                        }
                    } else {
                        null
                    },
            )
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .graphicsLayer { alpha = if (dragging) 0f else 1f }
                .padding(horizontal = PaneHorizontalPadding, vertical = SessionRowVerticalMargin),
    ) {
        LongPressMenu(entries = menu, enabled = !selecting, drag = dragHandler) {
            SessionRowSurface(surfaceModifier = surfaceModifier, modifier = clickModifier) {
                SessionRowContent(
                    session = session,
                    highlighted = highlighted,
                    status = status,
                    draft = draft,
                    showPin = showPin,
                    snippet = snippet,
                    highlight = highlight,
                )
                if (selecting) {
                    Spacer(Modifier.width(ZetaSpacing.SmPlus))
                    Checkbox(state = ToggleableState(checked), onClick = null)
                }
            }
        }
    }
}

@Composable
internal fun SessionRowSurface(
    surfaceModifier: Modifier,
    modifier: Modifier = Modifier,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 44.dp)
                .then(surfaceModifier)
                .then(modifier)
                .padding(horizontal = RowHorizontalPadding, vertical = ZetaSpacing.SmPlus),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

@Composable
internal fun RowScope.SessionRowContent(
    session: SessionSummary,
    highlighted: Boolean,
    status: SessionStatus?,
    draft: String?,
    showPin: Boolean,
    snippet: String?,
    highlight: String,
) {
    SessionHarnessMark(harness = session.harness, live = session.live)
    Spacer(Modifier.width(ZetaSpacing.SmPlus))
    SessionRowText(session, highlighted, draft, snippet, highlight)
    SessionRowMark(status, showPin)
}

private fun rowClick(session: SessionSummary, selecting: Boolean, actions: RowActions) {
    if (selecting) actions.toggle(session) else actions.open(session)
}

private fun sessionMenu(
    session: SessionSummary,
    pinned: Boolean,
    actions: () -> RowActions,
): List<MenuEntry> {
    val moreEntries =
        listOf(
            MenuEntry(
                items =
                    listOfNotNull(
                        MenuItem(
                            Strings.sidebarRename(),
                            MiuixSymbolIcons.Rename,
                            { actions().rename(session) },
                        ),
                        MenuItem(
                                Strings.sidebarCopyLink(),
                                MiuixSymbolIcons.Link,
                                { actions().copyLink(session) },
                            )
                            .takeIf { session.sessionLink.isNotEmpty() },
                        MenuItem(
                            Strings.sidebarExport(),
                            MiuixSymbolIcons.Download,
                            { actions().export(session) },
                        ),
                        MenuItem(
                            Strings.sidebarShare(),
                            MiuixSymbolIcons.Share,
                            { actions().share(session) },
                        ),
                    ),
            ),
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            Strings.sidebarDelete(),
                            MiuixSymbolIcons.Delete,
                            { actions().delete(session) },
                            alert = true,
                        ),
                    ),
            ),
        )
    return listOf(
        MenuEntry(
            items =
                listOfNotNull(
                    MenuItem(
                        if (pinned) Strings.sidebarUnpin() else Strings.sidebarPin(),
                        if (pinned) MiuixSymbolIcons.Unpin else MiuixSymbolIcons.Pin,
                        { actions().togglePin(session) },
                    ),
                    MenuItem(
                        Strings.sidebarSelect(),
                        MiuixSymbolIcons.MultiSelect,
                        { actions().select(session) },
                    ),
                    MenuItem(Strings.sidebarEnd(), ZetaIcons.Exit, { actions().end(session) })
                        .takeIf { session.live && session.canEnd },
                    MenuItem(
                        if (session.archived) Strings.sidebarUnarchive()
                        else Strings.sidebarArchive(),
                        if (session.archived) ZetaIcons.Unarchive else ZetaIcons.Archive,
                        { actions().archive(session) },
                    ),
                ),
        ),
        MenuEntry(
            items =
                listOf(
                    MenuItem(
                        text = Strings.componentsMore(),
                        icon = MiuixSymbolIcons.More,
                        children = moreEntries,
                    ),
                ),
        ),
    )
}

@Composable
private fun RowScope.SessionRowText(
    session: SessionSummary,
    selected: Boolean,
    draft: String?,
    snippet: String?,
    highlight: String,
) {
    val colors = MiuixTheme.colorScheme
    val title = session.title.ifBlank { session.shownPreview }.ifBlank { Strings.sidebarUntitled() }
    Column(modifier = Modifier.weight(1f)) {
        Text(
            text =
                if (highlight.isEmpty()) AnnotatedString(title)
                else highlighted(title, highlight, colors.primary),
            style =
                MiuixTheme.textStyles.body1.copy(
                    fontWeight = if (selected) ZetaFontWeight.Selected else ZetaFontWeight.Body,
                ),
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        SessionSubtitle(session, draft, snippet, highlight)
    }
}

@Composable
private fun SessionHarnessMark(harness: String, live: Boolean) {
    val colors = MiuixTheme.colorScheme
    val iconTint = if (live) colors.onBackground else colors.onSurfaceVariantActions
    Icon(
        imageVector = ZetaIcons.harness(harness),
        contentDescription = null,
        modifier = Modifier.size(SessionHarnessIconSize).testTag("session_harness_$harness"),
        tint = iconTint,
    )
}

@Composable
private fun SessionSubtitle(
    session: SessionSummary,
    draft: String?,
    snippet: String?,
    highlight: String,
) {
    val colors = MiuixTheme.colorScheme
    val subtitleStyle = MiuixTheme.textStyles.footnote2
    val subtitleColor = colors.onSurfaceVariantSummary
    when {
        snippet != null ->
            Text(
                text = highlighted(snippet, highlight, colors.primary),
                style = subtitleStyle,
                color = subtitleColor,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        draft != null ->
            Text(
                text =
                    buildAnnotatedString {
                        withStyle(SpanStyle(color = statusTextColor(StatusTone.Warning))) {
                            append(Strings.sidebarDraft() + " ")
                        }
                        append(draft)
                    },
                style = subtitleStyle,
                color = subtitleColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        else ->
            Text(
                text =
                    sessionPlace(
                        session,
                        highlight,
                        LocalHostName.current?.invoke(session.backend),
                    ),
                style = subtitleStyle,
                color = subtitleColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
    }
}

private fun sessionPlace(session: SessionSummary, highlight: String, host: String?): String =
    (host?.let { "$it · " } ?: "") +
        session.cwd.trimEnd('/').substringAfterLast('/').ifBlank { "/" } +
        (if (session.external) " · " + Strings.sidebarRunningElsewhere() else "") +
        (if (highlight.isNotEmpty() && session.archived) " · " + Strings.sidebarArchivedMark()
        else "")

@Composable
private fun SessionRowMark(status: SessionStatus?, showPin: Boolean) {
    when {
        status != null -> {
            Spacer(Modifier.width(ZetaSpacing.Sm))
            SessionStatusLabel(status, announce = false)
        }
        showPin -> {
            Spacer(Modifier.width(ZetaSpacing.XsPlus))
            Icon(
                imageVector = MiuixSymbolIcons.Pin,
                contentDescription = null,
                modifier = Modifier.size(ZetaIconSize.Md),
                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
}

@Composable
private fun rememberReorderSemantics(moveUp: (() -> Unit)?, moveDown: (() -> Unit)?): Modifier {
    if (moveUp == null && moveDown == null) return Modifier
    val upLabel = if (moveUp != null) Strings.sidebarMoveUp() else ""
    val downLabel = if (moveDown != null) Strings.sidebarMoveDown() else ""
    return remember(moveUp, moveDown, upLabel, downLabel) {
        Modifier.semantics {
            customActions = buildList {
                if (moveUp != null) {
                    add(
                        CustomAccessibilityAction(upLabel) {
                            moveUp()
                            true
                        },
                    )
                }
                if (moveDown != null) {
                    add(
                        CustomAccessibilityAction(downLabel) {
                            moveDown()
                            true
                        },
                    )
                }
            }
        }
    }
}
