package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.PopupPositionProvider
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.scaledDelay
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.PlainTooltip
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TooltipAnchorPosition
import top.yukonga.miuix.kmp.basic.TooltipBox
import top.yukonga.miuix.kmp.basic.TooltipDefaults
import top.yukonga.miuix.kmp.basic.rememberTooltipState
import top.yukonga.miuix.kmp.glass.GlassDropdownPopup
import top.yukonga.miuix.kmp.glass.GlassMotion
import top.yukonga.miuix.kmp.glass.GlassPopupAnchor
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupItem
import top.yukonga.miuix.kmp.glass.GlassPopupSizing
import top.yukonga.miuix.kmp.glass.GlassSecondaryPopup
import top.yukonga.miuix.kmp.glass.GlassTransformPopup
import top.yukonga.miuix.kmp.glass.glassPopupAnchor
import top.yukonga.miuix.kmp.glass.rememberGlassPopupAnchor
import top.yukonga.miuix.kmp.layout.CascadingPopupDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.MiuixPopupUtils.Companion.PopupLayout

/**
 * 菜单里的一项。[icon] 画在文字前面；[alert] 的（删除这类）文字和图标都是红色；[selected] 的打勾，[check] 为假时不打勾、图标和文字都用主题色
 * （每项前面都有图标的单选菜单用它）；[children] 非空时点它在旁边弹出下一层， 这一项自己的 [onClick] 不用。 [stateDescription]
 * 是读屏在名字之后念的状态：开关这类不打勾、只靠图标分开关的项用它念出开没开。
 */
@Immutable
data class MenuItem(
    val text: String,
    val icon: ImageVector? = null,
    val onClick: (() -> Unit)? = null,
    val enabled: Boolean = true,
    val alert: Boolean = false,
    val selected: Boolean = false,
    val check: Boolean = true,
    val summary: String? = null,
    val children: List<MenuEntry>? = null,
    val stateDescription: String? = null,
)

@Immutable data class MenuEntry(val items: List<MenuItem>, val enabled: Boolean = true)

/**
 * 挂在旁边元素（胶囊、按钮、标题、设置行）上的下拉菜单，点一项就收起。和那个元素放进同一个 Box：`Box { 元素; AnchoredMenu(show, entries,
 * onDismiss) }`，菜单以那个 Box 为锚弹出。项可以带二级菜单（[MenuItem.children]），点那一项在旁边弹出下一层。
 * 对齐由锚定（anchoredMenu）：调用方不选。
 *
 * [coverAnchor] 给带下拉箭头的入口（[DropdownPill]）用：菜单至少和入口一样宽（不超过菜单最宽），盖住整个入口，入口两头不从菜单两边露出来。
 * 长按的内容（对话行、气泡）不用：菜单只是从它旁边长出来，不必和它一样宽。[bottomMarginPx] 预留底部栏高度，避免长菜单伸到底栏下面。
 */
@Composable
fun BoxScope.AnchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
) =
    anchoredMenu(
        show = show,
        entries = entries,
        onDismiss = onDismiss,
        alignEnd = false,
        coverAnchor = coverAnchor,
        bottomMarginPx = bottomMarginPx,
    )

/**
 * 挂在旁边元素上的玻璃弹出卡片（与 [AnchoredMenu] 共用 `GlassTransformPopup` + [ClearGlass.popupVisuals]
 * 的圆角、描边、投影与变形动效）。放进同一个 Box：`Box { 元素; AnchoredCardPopup(show, onDismiss) { 内容 } }`。 内部经
 * [OnGlassPanel] 标记玻璃面板上下文，并由 [bottomMarginPx] 避让底部浮岛。仅限 Miuix `Scaffold` 内部使用
 * （`renderInRootScaffold = true`），悬浮窗等无 `Scaffold` 宿主不可直接调用。
 */
@Composable
fun BoxScope.AnchoredCardPopup(
    show: Boolean,
    onDismiss: () -> Unit,
    anchorCorner: Dp = MenuAnchorCorner,
    minWidth: Dp = 248.dp,
    maxWidth: Dp = 316.dp,
    maxHeight: Dp = 416.dp,
    contentPadding: PaddingValues = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
    horizontalAlignment: Alignment.Horizontal = Alignment.CenterHorizontally,
    bottomMarginPx: () -> Int = { 0 },
    content: @Composable ColumnScope.() -> Unit,
) {
    val glass = rememberGlassPopupAnchor()
    Box(Modifier.matchParentSize().glassPopupAnchor(glass, anchorCorner))
    ScaffoldPopupHost(show = show, bottomReservedPx = bottomMarginPx) { visible ->
        val sizing =
            remember(minWidth, maxWidth, maxHeight) {
                GlassPopupSizing(minWidth = minWidth, maxWidth = maxWidth, maxHeight = maxHeight)
            }
        GlassTransformPopup(
            show = visible,
            onDismissRequest = onDismiss,
            anchor = glass,
            backdrop = null,
            anchorContent = {},
            visuals = ClearGlass.popupVisuals(),
            sizing = sizing,
            contentPadding = contentPadding,
            horizontalAlignment = horizontalAlignment,
        ) {
            OnGlassPanel { content() }
        }
    }
}

/** 承载根 `Scaffold` 玻璃弹层的公共宿主：统一挂载/退出延时（[MENU_EXIT_MILLIS]）、首帧展开动画过渡与键盘/底部浮岛避让。 */
@Composable
private fun ScaffoldPopupHost(
    show: Boolean,
    bottomReservedPx: () -> Int = { 0 },
    onBeforeExit: () -> Unit = {},
    onExitFinished: () -> Unit = {},
    content: @Composable BoxScope.(visible: Boolean) -> Unit,
) {
    val mounted = remember { mutableStateOf(show) }
    if (show) mounted.value = true
    if (!mounted.value) return
    val onBeforeExitLatest by rememberUpdatedState(onBeforeExit)
    val onExitFinishedLatest by rememberUpdatedState(onExitFinished)
    LaunchedEffect(show) {
        if (!show) {
            onBeforeExitLatest()
            scaledDelay(MENU_EXIT_MILLIS)
            mounted.value = false
            onExitFinishedLatest()
        }
    }
    PopupLayout(
        visible = mounted,
        enterTransition = EnterTransition.None,
        exitTransition = ExitTransition.None,
        enableWindowDim = false,
        enableBackHandler = false,
        renderInRootScaffold = true,
    ) {
        // Miuix 的弹层只避开状态栏和导航栏，不避开输入法，但会把菜单收在宿主里：
        // 宿主底下让出键盘的高度，键盘升起时菜单就往上弹，不被盖住（MenuPopupImeTest）。
        // 用 imePadding 不手算：设置类页面的最外层 Scaffold 已经让出过键盘（MiuixPage），这里只补还没让出的那部分
        // 弹出动画要看到 show 从假变真：Miuix 的 GlassPopup 用 animateFloatAsState，初值就是它第一次组合时的目标值，而这块内容由最外层
        // Scaffold 在打开之后才组合，直接传 show 就没有弹出动画（收起时有）。所以先按收着组合，下一帧再打开。
        // GlassPopup 的进度改成从 0 起步、或首次组合就打开也有弹出动画后，删掉 entered
        var entered by remember { mutableStateOf(false) }
        LaunchedEffect(Unit) { entered = true }
        val density = LocalDensity.current
        val imeBottomPx = WindowInsets.ime.getBottom(density)
        val extraBottom =
            with(density) { (bottomReservedPx() - imeBottomPx).coerceAtLeast(0).toDp() }
        Box(Modifier.fillMaxSize().imePadding().padding(bottom = extraBottom)) {
            content(show && entered)
        }
    }
}

@Composable
private fun BoxScope.anchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    alignEnd: Boolean,
    coverAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
) {
    // 锚是叠在控件上的一层透明的 Box，不挂在控件本身上：Miuix 的锚在菜单开着时会把挂着它的元素藏起来，控件要照样看得见（被菜单盖住）
    val glass = rememberGlassPopupAnchor()
    val anchor = remember { MenuAnchor() }
    Box(
        Modifier.matchParentSize()
            .onGloballyPositioned { anchor.update(it) }
            .glassPopupAnchor(glass, MenuAnchorCorner),
    )
    MenuPopup(
        show = show,
        entries = entries,
        onDismiss = onDismiss,
        onDismissFinished = {},
        materialAnchor = glass,
        bottomReservedPx = bottomMarginPx,
    ) { visible, stacked, content ->
        val density = LocalDensity.current
        val anchorBounds = anchor.bounds()
        val anchorWidth = with(density) { anchorBounds.width.toDp() }
        val alignment =
            if (alignEnd || anchorWidth > MenuSizing.maxWidth) Alignment.End
            else Alignment.CenterHorizontally
        val sizing =
            remember(coverAnchor, anchorWidth) {
                if (coverAnchor)
                    MenuSizing.copy(
                        minWidth = anchorWidth.coerceIn(MenuSizing.minWidth, MenuSizing.maxWidth),
                    )
                else MenuSizing
            }
        GlassTransformPopup(
            show = visible,
            onDismissRequest = onDismiss,
            anchor = glass,
            backdrop = null,
            anchorContent = {},
            visuals = ClearGlass.popupVisuals(),
            sizing = sizing,
            horizontalAlignment = alignment,
        ) {
            StackedMask(stacked, content)
        }
    }
}

@Stable
internal class MenuAnchor {
    private var liveBounds by mutableStateOf(Rect.Zero)

    fun update(coordinates: LayoutCoordinates) {
        if (!coordinates.isAttached) return
        val next = coordinates.boundsInWindow()
        if (next != liveBounds) liveBounds = next
    }

    fun bounds(): Rect = liveBounds
}

@Composable
internal fun GlassDropdownMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    glass: GlassPopupAnchor,
    valueBounds: () -> Rect,
    onDismiss: () -> Unit,
    onDismissFinished: () -> Unit,
    onPicked: () -> Unit,
) {
    MenuPopup(show, entries, onDismiss, onDismissFinished, onPicked, materialAnchor = glass) {
        visible,
        stacked,
        content ->
        GlassDropdownPopup(
            show = visible,
            onDismissRequest = onDismiss,
            anchorBounds = valueBounds(),
            backdrop = null,
            anchor = glass,
            visuals = ClearGlass.popupVisuals(),
            sizing = MenuSizing,
        ) {
            StackedMask(stacked, content)
        }
    }
}

@Composable
private fun StackedMask(stacked: Boolean, content: @Composable ColumnScope.() -> Unit) {
    val maskAlpha by
        animateFloatAsState(
            targetValue = if (stacked) 1f else 0f,
            animationSpec = GlassMotion.secondaryPopup(stacked),
            label = "menuStackedMask",
        )
    val dimAlpha = if (MiuixTheme.colorScheme.isDark) 0.35f else 0.14f
    Column(
        Modifier.fillMaxWidth().drawWithContent {
            drawContent()
            if (maskAlpha > 0f) {
                drawRect(
                    Color.Black.copy(alpha = dimAlpha * maskAlpha.coerceIn(0f, 1f)),
                    topLeft = Offset(-size.width, -size.height),
                    size = Size(size.width * 3, size.height * 3),
                )
            }
        },
        content = content,
    )
}

@Composable
private fun MenuPopup(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    onDismissFinished: () -> Unit,
    onPicked: () -> Unit = {},
    materialAnchor: GlassPopupAnchor,
    bottomReservedPx: () -> Int = { 0 },
    primary:
        @Composable
        BoxScope.(
            visible: Boolean,
            stacked: Boolean,
            content: @Composable ColumnScope.() -> Unit,
        ) -> Unit,
) {
    val groups = remember(entries) { entries.nonEmpty() }
    val onClosed by rememberUpdatedState(onDismissFinished)
    var child by remember { mutableStateOf<MenuItem?>(null) }
    var childOpen by remember { mutableStateOf(false) }
    var childAnchor by remember { mutableStateOf<MenuAnchor?>(null) }
    var primaryWidth by remember { mutableStateOf(0.dp) }
    val headerArrow = CascadingPopupDefaults.arrowRotation(LocalLayoutDirection.current)
    val pick: (MenuItem) -> Unit = { item ->
        onPicked()
        item.onClick?.invoke()
        onDismiss()
    }
    ScaffoldPopupHost(
        show = show,
        bottomReservedPx = bottomReservedPx,
        onBeforeExit = { childOpen = false },
        onExitFinished = {
            child = null
            childAnchor = null
            onClosed()
        },
    ) { visible ->
        val density = LocalDensity.current
        primary(visible, visible && childOpen) {
            // 全部包成一列：Miuix 的玻璃菜单估算高度时只量前 8 个子项，多出来的要滚动才看得到，逐行放的话七项加一条分隔线就把删除挤进了滚动区。
            // 量的是撑满面板的这一列，给二级菜单定最小宽度
            Column(
                Modifier.fillMaxWidth().onSizeChanged {
                    primaryWidth = with(density) { it.width.toDp() }
                },
            ) {
                MenuRows(groups, onPick = pick) { item, rowAnchor ->
                    child = item
                    childAnchor = rowAnchor
                    childOpen = true
                }
            }
        }
        val secondarySizing =
            remember(primaryWidth) {
                MenuSizing.copy(minWidth = maxOf(MenuSizing.minWidth, primaryWidth))
            }
        GlassSecondaryPopup(
            show = visible && childOpen,
            onDismissRequest = { childOpen = false },
            anchorBounds = childAnchor?.bounds() ?: Rect.Zero,
            backdrop = null,
            materialAnchor = null,
            visuals = ClearGlass.secondaryPopupVisuals(),
            sizing = secondarySizing,
            onDismissFinished = {
                if (!childOpen) {
                    child = null
                    childAnchor = null
                }
            },
        ) {
            child?.let { parent ->
                SecondaryMenuItems(
                    parent = parent,
                    headerArrow = headerArrow,
                    onBack = { childOpen = false },
                    onPick = pick,
                )
            }
        }
    }
}

@Composable
private fun SecondaryMenuItems(
    parent: MenuItem,
    headerArrow: Float,
    onBack: () -> Unit,
    onPick: (MenuItem) -> Unit,
) {
    GlassPopupItem(
        text = parent.text,
        onClick = onBack,
        summary = parent.summary,
        showArrow = true,
        arrowRotation = { headerArrow },
    )
    val groups = parent.children.orEmpty().nonEmpty()
    if (groups.isNotEmpty()) MenuDivider()
    // 行直接放进弹层，没有像一级菜单那样包成一列：超过 8 项时照 Miuix 的估高在弹层里滚动
    // 只有两层：再往下的项即使带 children 也当普通项选
    MenuRows(groups, onPick = onPick) { item, _ -> onPick(item) }
}

private val BlankMenuIcon =
    ImageVector.Builder(
            name = "BlankMenuIcon",
            defaultWidth = GlassPopupDefaults.ItemIconSize,
            defaultHeight = GlassPopupDefaults.ItemIconSize,
            viewportWidth = 1f,
            viewportHeight = 1f,
        )
        .build()

private fun List<MenuEntry>.nonEmpty(): List<MenuEntry> = filter { it.items.isNotEmpty() }

private fun MenuItem.hasChildItems(): Boolean = children.orEmpty().any { it.items.isNotEmpty() }

@Composable
private fun MenuRows(
    groups: List<MenuEntry>,
    onPick: (MenuItem) -> Unit,
    onOpenChild: (MenuItem, MenuAnchor) -> Unit,
) {
    groups.forEachIndexed { index, entry ->
        if (index > 0) MenuDivider()
        val iconSlot = entry.hasIcon()
        entry.items.forEach { item ->
            MenuGroupRow(item, entry.enabled, iconSlot, onPick, onOpenChild)
        }
    }
}

private fun MenuEntry.hasIcon(): Boolean = items.any { it.icon != null }

@Composable
private fun MenuGroupRow(
    item: MenuItem,
    groupEnabled: Boolean,
    iconSlot: Boolean,
    onPick: (MenuItem) -> Unit,
    onOpenChild: (MenuItem, MenuAnchor) -> Unit,
) {
    val hasChildren = item.hasChildItems()
    val anchor = remember { MenuAnchor() }
    MenuRow(
        item,
        groupEnabled,
        iconSlot,
        if (hasChildren) Modifier.onGloballyPositioned { anchor.update(it) } else Modifier,
    ) {
        if (hasChildren) onOpenChild(item, anchor) else onPick(item)
    }
}

@Composable
private fun MenuRow(
    item: MenuItem,
    groupEnabled: Boolean,
    iconSlot: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val enabled = groupEnabled && item.enabled
    val tinted = item.selected && !item.check
    val contentColor =
        when {
            item.alert -> MiuixTheme.colorScheme.error
            tinted -> MiuixTheme.colorScheme.primary
            else -> MiuixTheme.colorScheme.onSurfaceContainer
        }
    GlassPopupItem(
        text = item.text,
        onClick = onClick,
        modifier =
            modifier.semantics {
                item.stateDescription?.let { stateDescription = it }
                if (!item.check) selected = item.selected
            },
        // Miuix 只在给了图标时画图标位；组里别的项有图标时，给一个空图标占住同样的位置
        icon = item.icon ?: BlankMenuIcon.takeIf { iconSlot },
        summary = item.summary,
        enabled = enabled,
        selected = item.selected && item.check,
        showArrow = item.hasChildItems(),
        contentColor = contentColor,
        // 灰着的项 Miuix 只把文字和图标调淡，勾照样是主题色：和上面能点的选中项的勾一样亮，分不出哪个才是当前的。
        // 灰着时勾用和文字一样的淡色
        selectedContentColor =
            if (enabled) MiuixTheme.colorScheme.primary
            else contentColor.copy(alpha = contentColor.alpha * MENU_DISABLED_ALPHA),
    )
}

private const val MENU_DISABLED_ALPHA = 0.4f

@Composable
private fun MenuDivider() {
    HorizontalDivider(
        modifier =
            Modifier.padding(
                horizontal = GlassPopupDefaults.DividerPaddingHorizontal,
                vertical = GlassPopupDefaults.DividerPaddingVertical,
            ),
        thickness = GlassPopupDefaults.DividerThickness,
    )
}

/** 菜单最高 600dp（Miuix 默认 416dp）：Zeta 最长的菜单（会话的九项、模型清单）放得下就整个展开，不用滚；屏幕不够时弹层自己收在窗口里。 */
private val MenuSizing = GlassPopupSizing(maxHeight = 600.dp)

private val MenuAnchorCorner = ZetaCorner.Card

private const val MENU_EXIT_MILLIS = 420L

@Composable
fun TopBarMoreMenu(entries: List<MenuEntry>) {
    var expanded by remember { mutableStateOf(false) }
    Box {
        IconActionButton(
            icon = MiuixSymbolIcons.More,
            contentDescription = Strings.componentsMore(),
            holdDownState = expanded,
            onClick = { expanded = true },
        )
        AnchoredMenu(show = expanded, entries = entries, onDismiss = { expanded = false })
    }
}

@Composable
fun RowMoreMenu(
    contentDescription: String,
    entries: List<MenuEntry>,
    modifier: Modifier = Modifier,
    size: IconButtonSize = IconButtonSize.Large,
) {
    IconMenuButton(MiuixSymbolIcons.More, contentDescription, entries, modifier, size = size)
}

/**
 * 平的图标按钮加以它为锚的菜单（如 [RowMoreMenu]）：菜单展开时按钮保持按下的样子，点一项就收起。这类按钮都在行尾， 菜单和按钮右边对齐、向左展开，不伸出所在的面板。
 * [stateDescription] 是读屏在名字之后念的状态（比如当前选的是哪一项），没有就不念。
 */
@Composable
fun IconMenuButton(
    icon: ImageVector,
    contentDescription: String,
    entries: List<MenuEntry>,
    modifier: Modifier = Modifier,
    size: IconButtonSize = IconButtonSize.Large,
    stateDescription: String = "",
) {
    var expanded by remember { mutableStateOf(false) }
    Box(modifier) {
        FlatIconButton(
            icon = icon,
            contentDescription = contentDescription,
            size = size,
            modifier =
                if (stateDescription.isEmpty()) Modifier
                else Modifier.semantics { this.stateDescription = stateDescription },
            holdDownState = expanded,
            tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            onClick = { expanded = true },
        )
        anchoredMenu(
            show = expanded,
            entries = entries,
            onDismiss = { expanded = false },
            alignEnd = true,
        )
    }
}

/**
 * 带下拉箭头的入口（设备切换、Agent/模型切换共用），显示当前选的值，与同 Box 内的 [AnchoredMenu] 配合使用。玻璃态最小高度对齐
 * [GlassPillGroupHeight]（44dp），非玻璃态至少 38dp 高，最宽和别的胶囊一样（[PillMaxWidth]），名字太长时省略名字、箭头留着。
 * [cornerRadius] 为 null 时是胶囊（聊天页中间的那些）；给了就是这一档圆角（取 [ZetaCorner]）的硬件圆角矩形，和旁边同一形状的入口块并排时用（侧栏顶部）。
 */
@Composable
fun DropdownPill(
    text: String,
    chevronDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    leadIcon: ImageVector? = null,
    enabled: Boolean = true,
    showIndication: Boolean = true,
    cornerRadius: Dp? = null,
    glass: Boolean = LocalInGlassTopBar.current,
) {
    val colors = dropdownPillColors(glass = glass, enabled = enabled)
    val surfaceModifier =
        dropdownPillSurface(
            glass = glass,
            cornerRadius = cornerRadius,
            enabled = enabled,
            showIndication = showIndication,
            onClick = onClick,
        )
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier =
            modifier
                .heightIn(min = if (glass) GlassPillGroupHeight else 38.dp)
                .widthIn(max = PillMaxWidth)
                .then(surfaceModifier)
                .padding(start = 12.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
    ) {
        if (leadIcon != null) {
            Icon(
                imageVector = leadIcon,
                contentDescription = null,
                modifier = Modifier.size(15.dp),
                tint = colors.lead,
            )
            Spacer(Modifier.width(6.dp))
        }
        Text(
            text = text,
            style = MiuixTheme.textStyles.button,
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        Spacer(Modifier.width(4.dp))
        Icon(
            imageVector = ZetaIcons.ChevronDown,
            contentDescription = chevronDescription,
            modifier = Modifier.size(14.dp),
            tint = colors.chevron,
        )
    }
}

private class DropdownPillColors(
    val lead: androidx.compose.ui.graphics.Color,
    val text: androidx.compose.ui.graphics.Color,
    val chevron: androidx.compose.ui.graphics.Color,
)

@Composable
private fun dropdownPillColors(glass: Boolean, enabled: Boolean): DropdownPillColors {
    val scheme = MiuixTheme.colorScheme
    if (!enabled) {
        val disabled = if (glass) scheme.disabledOnSurface else scheme.disabledOnSecondaryVariant
        return DropdownPillColors(lead = disabled, text = disabled, chevron = disabled)
    }
    return DropdownPillColors(
        lead = scheme.primary,
        text = scheme.onBackground,
        chevron = scheme.onSurfaceVariantActions,
    )
}

@Composable
private fun dropdownPillSurface(
    glass: Boolean,
    cornerRadius: Dp?,
    enabled: Boolean,
    showIndication: Boolean,
    onClick: () -> Unit,
): Modifier {
    if (glass) {
        val glassSurface =
            if (cornerRadius == null) {
                Modifier.clearGlassCapsule()
            } else {
                val glassShape = remember(cornerRadius) { clearGlassShape(cornerRadius) }
                Modifier.clearGlass(shape = glassShape)
            }
        return Modifier.glassClickable(enabled = enabled, onClick = onClick).then(glassSurface)
    }
    val fill = MiuixTheme.colorScheme.tonalFill
    val baseSurface =
        if (cornerRadius == null) {
            if (enabled && showIndication) Modifier.clip(CircleShape).background(fill)
            else Modifier.background(fill, CircleShape)
        } else {
            Modifier.zetaSquircleSurface(fill, cornerRadius)
        }
    val interactionModifier =
        when {
            !enabled -> Modifier.disabledButton(active = false)
            showIndication -> Modifier.clickable(role = Role.Button, onClick = onClick)
            else ->
                Modifier.clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                )
        }
    return baseSurface.then(interactionModifier)
}

private val PopupSafeMargin: Dp = GlassPopupDefaults.SafeMargin

@Composable
fun AnchoredTooltip(
    text: String,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    position: TooltipAnchorPosition = TooltipAnchorPosition.Above,
    content: @Composable () -> Unit,
) {
    val base = TooltipDefaults.rememberTooltipPositionProvider(position)
    val margin = with(LocalDensity.current) { PopupSafeMargin.roundToPx() }
    val provider = remember(base, margin) { SafeMarginPosition(base, margin) }
    TooltipBox(
        positionProvider = provider,
        tooltip = {
            PlainTooltip {
                Text(
                    text = text,
                    color = TooltipDefaults.plainTooltipContentColor,
                    style = MiuixTheme.textStyles.body2,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        },
        state = rememberTooltipState(isPersistent = false),
        modifier = modifier,
        enableUserInput = enabled,
        content = content,
    )
}

/** 照 [base] 放，再把横向位置收进离窗口左右边各 [margin] 的范围里。 */
class SafeMarginPosition(
    private val base: PopupPositionProvider,
    private val margin: Int,
) : PopupPositionProvider {
    override fun calculatePosition(
        anchorBounds: IntRect,
        windowSize: IntSize,
        layoutDirection: LayoutDirection,
        popupContentSize: IntSize,
    ): IntOffset {
        val p = base.calculatePosition(anchorBounds, windowSize, layoutDirection, popupContentSize)
        val max = (windowSize.width - popupContentSize.width - margin).coerceAtLeast(margin)
        return IntOffset(p.x.coerceIn(margin, max), p.y)
    }
}
