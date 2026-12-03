package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.fill4
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassDropdownPopup
import top.yukonga.miuix.kmp.glass.GlassPopupAnchor
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupItem
import top.yukonga.miuix.kmp.glass.GlassPopupSizing
import top.yukonga.miuix.kmp.glass.GlassSecondaryPopup
import top.yukonga.miuix.kmp.glass.GlassTransformPopup
import top.yukonga.miuix.kmp.glass.glassPopupAnchor
import top.yukonga.miuix.kmp.glass.rememberGlassPopupAnchor
import top.yukonga.miuix.kmp.layout.CascadingPopupDefaults
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.MiuixPopupUtils.Companion.PopupLayout

// 菜单照 Eta 的玻璃菜单（ConversationPanePanel.kt 的「更多」、GlassSpinnerPreference.kt 的挂法）：HyperOS 4 的玻璃弹层，
// 行是 Miuix 的 GlassPopupItem（图标在文字前，警示项文字和图标都是红色），组与组之间一条分隔线，二级菜单是 GlassSecondaryPopup。
// 弹层挂在最外层的 Miuix Scaffold 上，拿页面背景（LocalPageBackdrop）做毛玻璃。

/**
 * 菜单里的一项。[icon] 画在文字前面；[alert] 的（删除这类）文字和图标都是红色；[selected] 的打勾；[children] 非空时点它在旁边弹出下一层， 这一项自己的
 * [onClick] 不用。
 */
@Immutable
data class MenuItem(
    val text: String,
    val icon: ImageVector? = null,
    val onClick: (() -> Unit)? = null,
    val enabled: Boolean = true,
    val alert: Boolean = false,
    val selected: Boolean = false,
    val summary: String? = null,
    val children: List<MenuEntry>? = null,
)

/** 菜单里的一组，组与组之间有分隔线；[enabled] 为 false 时整组不能点。 */
@Immutable data class MenuEntry(val items: List<MenuItem>, val enabled: Boolean = true)

/**
 * 挂在旁边元素（胶囊、按钮、标题、设置行）上的下拉菜单，点一项就收起。和那个元素放进同一个 Box：`Box { 元素; AnchoredMenu(show, entries,
 * onDismiss) }`，菜单以那个 Box 为锚弹出。项可以带二级菜单（[MenuItem.children]），点那一项在旁边弹出下一层。 对齐由锚定（MenuPopup）：调用方不选。
 */
@Composable
fun BoxScope.AnchoredMenu(show: Boolean, entries: List<MenuEntry>, onDismiss: () -> Unit) =
    anchoredMenu(show, entries, onDismiss, alignEnd = false)

/** [AnchoredMenu] 本身；[alignEnd] 只给本文件的图标按钮（[IconMenuButton]）用：它们在行尾，菜单向左展开，居中会伸出所在的面板。 */
@Composable
private fun BoxScope.anchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    alignEnd: Boolean,
) {
    val anchor = menuAnchorLayer()
    GlassMenu(show, entries, anchor, onDismiss, alignEnd = alignEnd)
}

/**
 * 叠在控件上的一层透明锚，交给 [GlassMenu]：菜单从这一层的中心、按它的大小长出来，收起时缩回去。不挂在控件本身上：Miuix 的锚在菜单开着时会把挂着它的元素藏起来，
 * 控件要照样看得见（被菜单盖住）。
 */
@Composable
internal fun BoxScope.menuAnchorLayer(): MenuAnchor {
    val glass = rememberGlassPopupAnchor()
    val anchor = remember(glass) { MenuAnchor(glass) }
    Box(
        Modifier.matchParentSize()
            .onPlaced { anchor.coordinates = it }
            .glassPopupAnchor(glass, MenuAnchorCorner),
    )
    return anchor
}

/** 锚的布局坐标。会话列表、聊天气泡每一行都挂着菜单，位置不写进 Compose 状态（滚动时每帧都会变，写进状态就每帧重组一遍），菜单打开时才算一次窗口坐标。 */
internal class MenuAnchor(val glass: GlassPopupAnchor? = null) {
    var coordinates: LayoutCoordinates? = null

    fun bounds(): Rect = coordinates?.takeIf { it.isAttached }?.boundsInWindow() ?: Rect.Zero
}

/**
 * 以 [anchor]（[menuAnchorLayer]）为锚的玻璃菜单；菜单和锚不在同一个 Box 里时用（设置行、会话首页的「更多」），其余用 [AnchoredMenu]。 照 Miuix
 * 从锚的中心、按锚的大小长出来，盖住锚。没打开过时什么都不建；收起动画放完后调 [onDismissFinished]。
 */
@Composable
private fun GlassMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    anchor: MenuAnchor,
    onDismiss: () -> Unit,
    alignEnd: Boolean = false,
) {
    MenuPopup(show, entries, onDismiss, onDismissFinished = {}) { visible, backdrop, content ->
        val density = LocalDensity.current
        val anchorBounds = remember(show) { anchor.bounds() }
        // 图标按钮（alignEnd）和比菜单还宽的锚（整行、整段内容）和它的右边对齐、向左展开，其余（胶囊、底栏按钮）和它水平居中；
        // 贴着屏幕边的由 Miuix 收回窗口里
        val alignment =
            if (alignEnd || anchorBounds.width > with(density) { MenuSizing.maxWidth.toPx() })
                Alignment.End
            else Alignment.CenterHorizontally
        // 用 GlassTransformPopup 不用 GlassPopup：GlassPopup 的弹出、收起以菜单停下后那个框的对齐边为起点，不看锚，菜单被收进屏幕里时
        // 就从控件旁边长出来；这个从锚的中心、按锚的大小长到停下的位置，收起时缩回锚上。停下的位置两者一样
        GlassTransformPopup(
            show = visible,
            onDismissRequest = onDismiss,
            anchor = checkNotNull(anchor.glass),
            backdrop = backdrop,
            anchorContent = {},
            sizing = MenuSizing,
            horizontalAlignment = alignment,
            content = content,
        )
    }
}

/**
 * 下拉选择行（[DropdownPreference]）的玻璃菜单：照 Miuix 的玻璃下拉行（GlassDropdownPopup），从行右边的值长出来、收起时缩回值上。[glass]
 * 挂在值上（glassPopupAnchorValue），[valueBounds] 是值在窗口里的位置；选了一项调 [onPicked]。
 */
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
    MenuPopup(show, entries, onDismiss, onDismissFinished, onPicked) { visible, backdrop, content ->
        GlassDropdownPopup(
            show = visible,
            onDismissRequest = onDismiss,
            anchorBounds = remember(show) { valueBounds() },
            backdrop = backdrop,
            anchor = glass,
            sizing = MenuSizing,
            content = content,
        )
    }
}

/**
 * 弹层本身：挂在最外层的 Miuix Scaffold 上，一级菜单由 [primary] 用给它的显隐和内容画出来，二级菜单在这里画。没打开过时什么都不建；收起动画放完 撤下弹层、调
 * [onDismissFinished]。
 */
@Composable
private fun MenuPopup(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    onDismissFinished: () -> Unit,
    onPicked: () -> Unit = {},
    primary:
        @Composable
        BoxScope.(
            visible: Boolean,
            backdrop: Backdrop?,
            content: @Composable ColumnScope.() -> Unit,
        ) -> Unit,
) {
    val mounted = remember { mutableStateOf(show) }
    if (show) mounted.value = true
    if (!mounted.value) return
    val groups = remember(entries) { entries.filter { it.items.isNotEmpty() } }
    val onClosed by rememberUpdatedState(onDismissFinished)
    // 二级菜单：childOpen 管弹出收起，child 留到收起动画放完，收起时内容不跟着先没了
    var child by remember { mutableStateOf<MenuItem?>(null) }
    var childOpen by remember { mutableStateOf(false) }
    var childBounds by remember { mutableStateOf(Rect.Zero) }
    LaunchedEffect(show) {
        if (!show) {
            childOpen = false
            // 等的是收起动画，跟动画一样按动画时长缩放（系统的动画速度设置；截图测试里是 0）：撤下之前这一层盖在页面和随后弹出的对话框上面，挡着点按
            delay(
                (MENU_EXIT_MILLIS * (coroutineContext[MotionDurationScale]?.scaleFactor ?: 1f))
                    .toLong(),
            )
            child = null
            mounted.value = false
            onClosed()
        }
    }
    // 在这里读：弹层挂在最外层的 Scaffold 上，那里没有页面提供的背景
    val backdrop = LocalPageBackdrop.current
    // 二级菜单的头一行（回到上一层）箭头转向和 Miuix 的级联菜单一样
    val headerArrow = CascadingPopupDefaults.arrowRotation(LocalLayoutDirection.current)
    val pick: (MenuItem) -> Unit = { item ->
        onPicked()
        item.onClick?.invoke()
        onDismiss()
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
        Box(Modifier.fillMaxSize().imePadding()) {
            primary(show && entered, backdrop) {
                MenuRows(groups, onPick = pick) { item, rowBounds ->
                    child = item
                    childBounds = rowBounds
                    childOpen = true
                }
            }
            GlassSecondaryPopup(
                show = show && childOpen,
                onDismissRequest = { childOpen = false },
                anchorBounds = childBounds,
                backdrop = backdrop,
                sizing = MenuSizing,
                onDismissFinished = { if (!childOpen) child = null },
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
}

/** 二级玻璃菜单的内容：返回头、分隔线和按 [MenuEntry] 分组的子项（组间自动加分隔线）。 */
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
    val groups = parent.children.orEmpty().filter { it.items.isNotEmpty() }
    if (groups.isNotEmpty()) MenuDivider()
    groups.forEachIndexed { index, entry ->
        if (index > 0) MenuDivider()
        entry.items.forEach { item -> MenuRow(item, entry.enabled) { onPick(item) } }
    }
}

private fun MenuItem.hasChildItems(): Boolean = children.orEmpty().any { it.items.isNotEmpty() }

/**
 * 一级菜单的各组，组与组之间一条分隔线；带二级菜单的项点了交给 [onOpenChild]（带上这一行此刻的窗口坐标），其余的交给 [onPick]。全部包成一列：Miuix
 * 的玻璃菜单估算高度时只量前 8 个子项，多出来的要滚动才看得到，逐行放的话七项加一条分隔线就把删除挤进了滚动区。
 */
@Composable
private fun MenuRows(
    groups: List<MenuEntry>,
    onPick: (MenuItem) -> Unit,
    onOpenChild: (MenuItem, Rect) -> Unit,
) {
    Column(Modifier.fillMaxWidth()) {
        groups.forEachIndexed { index, entry ->
            if (index > 0) MenuDivider()
            entry.items.forEach { item -> MenuGroupRow(item, entry.enabled, onPick, onOpenChild) }
        }
    }
}

@Composable
private fun MenuGroupRow(
    item: MenuItem,
    groupEnabled: Boolean,
    onPick: (MenuItem) -> Unit,
    onOpenChild: (MenuItem, Rect) -> Unit,
) {
    val hasChildren = item.hasChildItems()
    val anchor = remember { MenuAnchor() }
    MenuRow(
        item,
        groupEnabled,
        if (hasChildren) Modifier.onPlaced { anchor.coordinates = it } else Modifier,
    ) {
        if (hasChildren) onOpenChild(item, anchor.bounds()) else onPick(item)
    }
}

@Composable
private fun MenuRow(
    item: MenuItem,
    groupEnabled: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val enabled = groupEnabled && item.enabled
    val contentColor =
        if (item.alert) MiuixTheme.colorScheme.error else MiuixTheme.colorScheme.onSurfaceContainer
    GlassPopupItem(
        text = item.text,
        onClick = onClick,
        modifier = modifier,
        icon = item.icon,
        summary = item.summary,
        enabled = enabled,
        selected = item.selected,
        showArrow = item.hasChildItems(),
        contentColor = contentColor,
        // 灰着的项 Miuix 只把文字和图标调淡，勾照样是主题色：和上面能点的选中项的勾一样亮，分不出哪个才是当前的。
        // 灰着时勾用和文字一样的淡色
        selectedContentColor =
            if (enabled) MiuixTheme.colorScheme.primary
            else contentColor.copy(alpha = contentColor.alpha * MENU_DISABLED_ALPHA),
    )
}

/** Miuix 的 GlassPopupItem 画灰着的项时文字的透明度（文字色乘以它）。 */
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

/** 收起动画的时长（照 Eta 的 GlassSpinnerPreference），放完才把弹层从 Scaffold 上撤下。 */
/** 菜单收回锚上时的圆角。 */
private val MenuAnchorCorner = 16.dp

private const val MENU_EXIT_MILLIS = 420L

/** 顶栏右边的“更多”：在玻璃顶栏里是玻璃圆钮，[entries] 每组之间有分隔线，点一项就收起。 */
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

/** 列表行里的“更多”：平的图标按钮，菜单展开时按钮保持按下的样子，点一项就收起；按钮和菜单在同一个 Box 里，菜单以按钮为锚。 */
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
 * 平的图标按钮加以它为锚的菜单（[RowMoreMenu]、侧栏的排序按钮）：菜单展开时按钮保持按下的样子，点一项就收起。这类按钮都在行尾， 菜单和按钮右边对齐、向左展开，不伸出所在的面板。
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
 * 带下拉箭头的入口（设备切换、Agent/模型切换共用），显示当前选的值，与同 Box 内的 [AnchoredMenu] 配合使用。至少 38dp 高。 [cornerRadius] 为
 * null 时是胶囊（聊天页中间的那些）；给了就是这一档圆角（取 [ZetaCorner]）的超椭圆矩形，和旁边同一形状的入口块并排时用（侧栏顶部）。
 */
@Composable
fun DropdownPill(
    text: String,
    chevronDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    leadIcon: ImageVector? = null,
    textMaxWidth: Dp = Dp.Unspecified,
    showIndication: Boolean = true,
    cornerRadius: Dp? = null,
) {
    val colors = MiuixTheme.colorScheme
    val shape = cornerRadius?.let(::SquircleShape) ?: CircleShape
    val clickModifier =
        if (showIndication) Modifier.clickable(onClick = onClick)
        else
            Modifier.clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = onClick,
            )
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier =
            modifier
                .heightIn(min = 38.dp)
                .clip(shape)
                .then(
                    if (cornerRadius == null) Modifier.background(colors.fill4, CircleShape)
                    // 半透明的底在超椭圆上用 squircleSurface 画
                    else Modifier.squircleSurface(colors.fill4, cornerRadius),
                )
                .then(clickModifier)
                .padding(start = 12.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
    ) {
        if (leadIcon != null) {
            Icon(
                imageVector = leadIcon,
                contentDescription = null,
                modifier = Modifier.size(15.dp),
                tint = colors.primary,
            )
            Spacer(Modifier.width(6.dp))
        }
        Text(
            text = text,
            style = MiuixTheme.textStyles.button,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier =
                if (textMaxWidth != Dp.Unspecified) Modifier.widthIn(max = textMaxWidth)
                else Modifier,
        )
        Spacer(Modifier.width(4.dp))
        Icon(
            imageVector = ZetaIcons.ChevronDown,
            contentDescription = chevronDescription,
            modifier = Modifier.size(14.dp),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}
