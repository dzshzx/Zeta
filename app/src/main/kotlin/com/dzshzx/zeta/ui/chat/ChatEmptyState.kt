package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.DropdownPill
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val EmptyCwdMaxWidth = 248.dp

@Composable
internal fun EmptyState(
    conversation: Conversation,
    cwd: String,
    flow: ChatFlowState,
    contentPadding: PaddingValues,
) {
    val colors = MiuixTheme.colorScheme
    BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .heightIn(min = maxHeight)
                    .padding(contentPadding),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            Text(
                text = Strings.chatEmptyGreeting(),
                style = MiuixTheme.textStyles.title2,
                color = colors.onBackground,
            )
            Spacer(Modifier.height(ZetaSpacing.Lg))
            AgentPill(
                conversation = conversation,
                modifier = Modifier.padding(bottom = ZetaSpacing.Md),
            )
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier =
                    Modifier.clip(CircleShape)
                        .clickable(role = Role.Button) { flow.openRemoteDirPicker() }
                        .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Xs),
            ) {
                Icon(
                    MiuixSymbolIcons.Folder,
                    contentDescription = null,
                    modifier = Modifier.size(ZetaIconSize.Sm),
                    tint = colors.onSurfaceVariantSummary,
                )
                Spacer(Modifier.width(ZetaSpacing.Xs))
                Text(
                    text = cwd,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.StartEllipsis,
                    modifier = Modifier.widthIn(max = EmptyCwdMaxWidth),
                )
                Spacer(Modifier.width(ZetaSpacing.Xs))
                Icon(
                    MiuixSymbolIcons.Edit,
                    contentDescription = null,
                    modifier = Modifier.size(ZetaIconSize.Xs),
                    tint = colors.onSurfaceVariantSummary,
                )
            }
        }
    }
}

@Composable
private fun AgentPill(
    conversation: Conversation,
    modifier: Modifier = Modifier,
) {
    val harness = conversation.harness
    val canSwitch = conversation.canSwitchHarness
    var expanded by remember(conversation) { mutableStateOf(false) }
    LaunchedEffect(canSwitch) { if (!canSwitch) expanded = false }
    val showMenu = expanded && canSwitch
    val entries =
        remember(harness, conversation) { harnessMenuEntries(harness, conversation::setHarness) }
    val bottomBarHeightPx = LocalChatBottomBarHeightPx.current
    Box(modifier) {
        DropdownPill(
            text = Harnesses.title(harness),
            chevronDescription = Strings.chatSwitchAgent(),
            onClick = { if (canSwitch) expanded = true },
            enabled = canSwitch,
            leadIcon = ZetaIcons.harness(harness),
            elevated = true,
        )
        AnchoredMenu(
            show = showMenu,
            entries = entries,
            onDismiss = { expanded = false },
            coverAnchor = true,
            bottomMarginPx = bottomBarHeightPx,
        )
    }
}

internal fun harnessMenuEntries(current: String, onSelect: (String) -> Unit): List<MenuEntry> =
    listOf(
        MenuEntry(
            items =
                Harnesses.DISPLAY.map { h ->
                    MenuItem(
                        text = Harnesses.title(h),
                        icon = ZetaIcons.harness(h),
                        selected = current == h,
                        onClick = { onSelect(h) },
                    )
                },
        ),
    )
