package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.DropdownPill
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LocalInGlassTopBar
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.pane.HostSwitcher
import com.dzshzx.zeta.ui.settings.choiceEntries
import com.dzshzx.zeta.ui.settings.harnessBadge
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 顶栏中间内容：空新对话放最高层的主机切换胶囊，有内容或不可用时显示标题/模型。 */
@Composable
internal fun ChatTopBarTitle(conversation: Conversation, usable: Boolean) {
    if (usable && !conversation.hasItems && !conversation.loadingHistory) {
        HostSwitcher()
    } else {
        ChatHeader(conversation = conversation)
    }
}

/**
 * 聊天页顶栏：共用的玻璃小顶栏（[PageTopBar]；左边历史对话，右边“更多”菜单，都是玻璃圆钮），标题位置放 [title]。顶栏使用标准渐变色带，
 * 聊天列表离开顶部时显出（[listState] 为 null 时不显），栏内玻璃按钮直接采样页面背景 [backdrop]。
 */
@Composable
internal fun ChatTopBar(
    backdrop: PageLayerBackdrop?,
    listState: LazyListState?,
    onOpenPane: (() -> Unit)?,
    onNewChat: () -> Unit,
    /** 结束当前对话；没有可结束的（空的新对话）时为 null。 */
    onEnd: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onFind: (() -> Unit)?,
    /** 打开新对话启动项弹窗；不可编辑时为 null，菜单里没有这一项。 */
    onLaunch: (() -> Unit)?,
    launchActive: Boolean,
    /** 打开 MCP 服务器面板；不是 Claude Code 对话时为 null，菜单里没有这一项。 */
    onMcp: (() -> Unit)?,
    /** 「后台与多代理 · N」的 N；对话里有执行树、工作板、后台任务或虚拟屏时非空，菜单里才有打开抽屉后台页签 [onBackground] 的那一项。 */
    backgroundCount: Int?,
    onBackground: () -> Unit,
    /** 对话产物的个数；有产物时菜单里才有打开产物页 [onArtifacts] 的那一项。 */
    artifactCount: Int,
    onArtifacts: () -> Unit,
    /** 把会话链接放进剪贴板；还没有会话号（空白新对话）时为 null，菜单里没有这一项。 */
    onCopyLink: (() -> Unit)?,
    title: @Composable () -> Unit,
) {
    val scrolled by remember(listState) { derivedStateOf { listState?.canScrollBackward == true } }
    PageTopBar(
        title = "",
        isContentScrolled = scrolled,
        backdrop = backdrop,
        centeredTitle = true,
        navigationIcon = {
            onOpenPane?.let {
                IconActionButton(
                    MiuixSymbolIcons.Sidebar,
                    Strings.chatHistory(),
                    onClick = it,
                )
            }
        },
        actions = {
            val lang = UiLanguage.current
            val entries =
                remember(
                    lang,
                    onNewChat,
                    onEnd,
                    onOpenSettings,
                    onFind,
                    onLaunch,
                    launchActive,
                    onMcp,
                    backgroundCount,
                    onBackground,
                    artifactCount,
                    onArtifacts,
                    onCopyLink,
                ) {
                    overflowEntries(
                        onNewChat = onNewChat,
                        onEnd = onEnd,
                        onOpenSettings = onOpenSettings,
                        onFind = onFind,
                        onLaunch = onLaunch,
                        launchActive = launchActive,
                        onMcp = onMcp,
                        backgroundCount = backgroundCount,
                        onBackground = onBackground,
                        artifactCount = artifactCount,
                        onArtifacts = onArtifacts,
                        onCopyLink = onCopyLink,
                    )
                }
            TopBarMoreMenu(entries)
        },
        titleContent = title,
    )
}

/**
 * 顶栏中间：只显示信息，不可点（切换模型在输入栏底栏的模型按钮，见 [ModelButton]）。两行结构：
 * - 有标题：标题，副标题空闲时是「主机 · 工具 · 模型」、忙碌时是实时状态与秒表；
 * - 没标题：标题位写「工具 · 模型」，副标题只放主机名（本机不放）或忙碌时的实时状态；
 * - 输入框上方的泳道（[ComposerStatusLane]）有内容时副标题留空：后台与待办只在泳道里说一次。
 *
 * 模型名是中枢推来的 [Conversation.shownModelName]。
 */
@Composable
private fun ChatHeader(conversation: Conversation) {
    val lane =
        rememberComposerStatusSummary(conversation).let { it.agents != null || it.todos != null }
    val liveActivity =
        conversation.turnActivity?.takeIf {
            !lane && conversation.busy && it.prominent && it.text.isNotEmpty()
        }
    val deviceSettings = LocalDeviceSettings.current
    val colors = MiuixTheme.colorScheme
    val harness = conversation.harness
    val host =
        deviceSettings.backendName(conversation.backend).takeIf {
            conversation.backend != Backends.LOCAL
        }
    val modelName = conversation.shownModelName
    val titled = !conversation.untitled
    val title = if (titled) conversation.title else "${Harnesses.shortTitle(harness)} · $modelName"
    val staticSubtitle =
        when {
            lane -> ""
            titled -> listOfNotNull(host, harnessBadge(harness), modelName).joinToString(" · ")
            else -> host.orEmpty()
        }
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
    ) {
        Text(
            text = title,
            style = MiuixTheme.textStyles.headline2,
            fontWeight = FontWeight.SemiBold,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        ChatHeaderSubtitle(liveActivity = liveActivity, staticSubtitle = staticSubtitle)
    }
}

/** 顶栏副标题：忙碌且有高关注轮次状态时平滑切为带蓝点的单行实时状态。行高固定为两者中较高的（带状态点的实时状态行）， 没有副标题时也占这一行：标题位置不随忙闲、有无主机名上下跳动。 */
@Composable
private fun ChatHeaderSubtitle(liveActivity: TurnActivity?, staticSubtitle: String) {
    Box(contentAlignment = Alignment.Center) {
        Row(Modifier.alpha(0f), verticalAlignment = Alignment.CenterVertically) {
            StatusDot(tone = StatusTone.Running, breathing = false)
            Text(text = " ", style = MiuixTheme.textStyles.footnote2)
        }
        ChatHeaderSubtitleContent(liveActivity, staticSubtitle)
    }
}

@Composable
private fun ChatHeaderSubtitleContent(liveActivity: TurnActivity?, staticSubtitle: String) {
    AnimatedContent(
        targetState = liveActivity,
        contentKey = { it != null },
        transitionSpec = {
            (fadeIn(tween(180)) togetherWith fadeOut(tween(120))).using(SizeTransform(clip = false))
        },
        label = "chat-header-subtitle",
    ) { act ->
        if (act != null) {
            LiveTurnSubtitleRow(act)
        } else {
            StaticModelSubtitleRow(staticSubtitle)
        }
    }
}

@Composable
private fun LiveTurnSubtitleRow(act: TurnActivity) {
    val waiting = act.kind == "prompt"
    val tone = if (waiting) StatusTone.Warning else StatusTone.Running
    val textColor = statusTextColor(tone)
    Row(verticalAlignment = Alignment.CenterVertically) {
        StatusDot(tone = tone, breathing = !waiting)
        Spacer(Modifier.width(5.dp))
        Text(
            text = act.text,
            style = MiuixTheme.textStyles.footnote2,
            fontWeight = FontWeight.Medium,
            color = textColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (!waiting && act.startedAt > 0L) {
            TopBarElapsedLabel(act.startedAt, textColor)
        }
    }
}

/** 独立秒表作用域：把每秒刷新的 [rememberNow] 限在单个数字文本内，避免整块顶栏每秒重组。 */
@Composable
private fun TopBarElapsedLabel(startedAt: Long, color: Color) {
    val ms = (rememberNow() - startedAt).coerceAtLeast(0L)
    Text(
        text = " · ${formatElapsed(ms)}",
        style = MiuixTheme.textStyles.footnote2.copy(fontFeatureSettings = "tnum"),
        fontWeight = FontWeight.Medium,
        color = color,
        maxLines = 1,
        softWrap = false,
    )
}

@Composable
private fun StaticModelSubtitleRow(staticSubtitle: String) {
    if (staticSubtitle.isEmpty()) return
    Text(
        text = staticSubtitle,
        style = MiuixTheme.textStyles.footnote2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )
}

/** 切换 Agent 与模型的胶囊控件：空对话页中央，带前置图标。 */
@Composable
internal fun AgentModelPill(
    conversation: Conversation,
    modifier: Modifier = Modifier,
    leadIcon: ImageVector? = null,
    glass: Boolean = LocalInGlassTopBar.current,
) {
    val harness = conversation.harness
    val modelName = conversation.shownModelName
    AgentModelMenuBox(
        conversation = conversation,
        modifier = modifier,
    ) { openMenu ->
        DropdownPill(
            text = "${Harnesses.shortTitle(harness)} · $modelName",
            chevronDescription = Strings.chatSwitchModel(),
            onClick = openMenu,
            leadIcon = leadIcon,
            showIndication = false,
            glass = glass,
        )
    }
}

/** Agent / 模型下拉菜单的公共锚点容器，统一管理展开状态、懒加载菜单项与 [AnchoredMenu]。 */
@Composable
private fun AgentModelMenuBox(
    conversation: Conversation,
    modifier: Modifier = Modifier,
    content: @Composable (openMenu: () -> Unit) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    var expanded by remember(conversation) { mutableStateOf(false) }
    val menu = conversation.composerModel
    val showMenu = expanded && (menu.canOpen || conversation.canSwitchHarness)
    val entries = rememberAgentModelEntries(conversation, menu, showMenu)
    val bottomBarHeightPx = LocalChatBottomBarHeightPx.current
    Box(modifier) {
        content {
            deviceSettings.ensureClaudeDefaults(conversation.backend, conversation.harness)
            expanded = true
        }
        AnchoredMenu(
            show = showMenu,
            entries = entries,
            onDismiss = { expanded = false },
            coverAnchor = true,
            bottomMarginPx = bottomBarHeightPx,
        )
    }
}

@Composable
internal fun rememberAgentModelEntries(
    conversation: Conversation,
    menu: ComposerModelMenu,
    show: Boolean,
): List<MenuEntry> {
    // 首次点开前不构造模型菜单树；开过一次后保留到换对话，确保关闭退场动画期间 entries 不变。
    // 标记用普通数组而不是 State：它在组合期间写，只给本次组合读，不需要触发重组
    val opened = remember(conversation) { BooleanArray(1) }
    if (show) opened[0] = true
    if (!opened[0]) return emptyList()
    val harness = conversation.harness
    val canSwitchHarness = conversation.canSwitchHarness
    val modelFromSession = conversation.modelFromSession
    return remember(menu, harness, canSwitchHarness, modelFromSession, conversation) {
        buildAgentModelEntries(
            menu = menu,
            harness = harness,
            canSwitchHarness = canSwitchHarness,
            modelFromSession = modelFromSession,
            onSelectHarness = conversation::setHarness,
            onSelectModel = conversation::chooseModel,
        )
    }
}

internal fun buildAgentModelEntries(
    menu: ComposerModelMenu,
    harness: String,
    canSwitchHarness: Boolean,
    modelFromSession: Boolean,
    onSelectHarness: (String) -> Unit,
    onSelectModel: (String?) -> Unit,
): List<MenuEntry> {
    val harnessMenu =
        if (canSwitchHarness) harnessMenuEntries(harness, onSelectHarness) else emptyList()
    if (!menu.canOpen) return harnessMenu
    val lead = if (menu.harness) listOf("" to Strings.coreModelDefault()) else emptyList()
    val selected =
        when {
            menu.chosen.isNotEmpty() -> menu.chosen
            !modelFromSession -> ""
            else -> null
        }
    val modelMenu =
        choiceEntries(
            latest = menu.latest.map { it.value to it.name },
            older = menu.older.map { it.value to it.name },
            selected = selected,
            onPick = { value -> onSelectModel(value.ifEmpty { null }) },
            lead = lead,
            orchestrators = menu.orchestrators.map { it.value to it.name },
        )
    return harnessMenu + modelMenu
}

private fun overflowEntries(
    onNewChat: () -> Unit,
    onEnd: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onFind: (() -> Unit)?,
    onLaunch: (() -> Unit)?,
    launchActive: Boolean,
    onMcp: (() -> Unit)?,
    backgroundCount: Int?,
    onBackground: () -> Unit,
    artifactCount: Int,
    onArtifacts: () -> Unit,
    onCopyLink: (() -> Unit)?,
): List<MenuEntry> =
    listOf(
        MenuEntry(
            items =
                listOfNotNull(
                    MenuItem(Strings.chatNewChat(), ZetaIcons.NewChat, onNewChat),
                    onEnd?.let { MenuItem(Strings.chatEndChat(), ZetaIcons.Exit, it) },
                    MenuItem(
                        Strings.chatFindInChat(),
                        MiuixSymbolIcons.Search,
                        { onFind?.invoke() },
                        enabled = onFind != null,
                    ),
                    onLaunch?.let {
                        MenuItem(
                            text = Strings.composerLaunch(),
                            icon = MiuixSymbolIcons.Tune,
                            onClick = it,
                            selected = launchActive,
                        )
                    },
                    onMcp?.let { MenuItem(Strings.chatMcpServers(), ZetaIcons.Puzzle, it) },
                    backgroundCount?.let {
                        // 与工具卡片里「子代理」同一个线条图标（Tasks 是已勾选的复选框，像开关）
                        MenuItem(
                            Strings.chatStatusTabAgents(it),
                            MiuixSymbolIcons.MindMap,
                            onBackground,
                        )
                    },
                    MenuItem(
                            Strings.chatArtifactsCount(artifactCount),
                            MiuixSymbolIcons.Folder,
                            onArtifacts,
                        )
                        .takeIf { artifactCount > 0 },
                    onCopyLink?.let {
                        MenuItem(Strings.chatCopySessionLink(), MiuixSymbolIcons.Link, it)
                    },
                    MenuItem(Strings.chatSettings(), MiuixSymbolIcons.Settings, onOpenSettings),
                ),
        ),
    )

private fun harnessMenuEntries(current: String, onSelect: (String) -> Unit): List<MenuEntry> =
    listOf(
        MenuEntry(
            items =
                Harnesses.DISPLAY.map { h ->
                    MenuItem(
                        text = Harnesses.title(h),
                        selected = current == h,
                        onClick = { onSelect(h) },
                    )
                },
        ),
    )
