package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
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
import androidx.compose.ui.graphics.GraphicsLayerScope
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.PopupPositionProvider
import com.dzshzx.zeta.i18n.Strings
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
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.layerBackdrop
import top.yukonga.miuix.kmp.blur.rememberLayerBackdrop
import top.yukonga.miuix.kmp.glass.GlassDropdownPopup
import top.yukonga.miuix.kmp.glass.GlassMotion
import top.yukonga.miuix.kmp.glass.GlassPopup
import top.yukonga.miuix.kmp.glass.GlassPopupAnchor
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults
import top.yukonga.miuix.kmp.glass.GlassPopupItem
import top.yukonga.miuix.kmp.glass.GlassPopupSizing
import top.yukonga.miuix.kmp.glass.GlassSecondaryPopup
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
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
 *
 * [coverAnchor] 给带下拉箭头的入口（[DropdownPill]）用：菜单至少和入口一样宽（不超过菜单最宽），盖住整个入口，入口两头不从菜单两边露出来。
 * 长按的内容（对话行、气泡）不用：菜单只是从它旁边长出来，不必和它一样宽。 [belowAnchor] 为 true 时菜单锚在触发控件正下方（不盖住控件和顶栏），并按宿主剩余高度与
 * [bottomMarginPx] 限制最大高度。
 */
@Composable
fun BoxScope.AnchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    coverAnchor: Boolean = false,
    belowAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
) =
    anchoredMenu(
        show = show,
        entries = entries,
        onDismiss = onDismiss,
        alignEnd = false,
        coverAnchor = coverAnchor,
        belowAnchor = belowAnchor,
        bottomMarginPx = bottomMarginPx,
    )

/**
 * [AnchoredMenu] 本身：照 Miuix 从锚的中心、按锚的大小长出来，盖住锚，收起时缩回去；没打开过时什么都不建。[alignEnd]
 * 只给本文件的图标按钮（[IconMenuButton]）用：它们在行尾，菜单向左展开，居中会伸出所在的面板。
 */
@Composable
private fun BoxScope.anchoredMenu(
    show: Boolean,
    entries: List<MenuEntry>,
    onDismiss: () -> Unit,
    alignEnd: Boolean,
    coverAnchor: Boolean = false,
    belowAnchor: Boolean = false,
    bottomMarginPx: () -> Int = { 0 },
) {
    // 锚是叠在控件上的一层透明的 Box，不挂在控件本身上：Miuix 的锚在菜单开着时会把挂着它的元素藏起来，控件要照样看得见（被菜单盖住）
    val glass = rememberGlassPopupAnchor()
    val anchor = remember { MenuAnchor() }
    Box(
        Modifier.matchParentSize()
            .onPlaced { anchor.coordinates = it }
            .glassPopupAnchor(glass, MenuAnchorCorner),
    )
    MenuPopup(
        show = show,
        entries = entries,
        onDismiss = onDismiss,
        onDismissFinished = {},
        materialAnchor = glass,
        bottomReservedPx = bottomMarginPx,
    ) { visible, backdrop, stacked, hostHeightPx, content ->
        val density = LocalDensity.current
        val anchorBounds = remember(show) { anchor.bounds() }
        val anchorWidth = with(density) { anchorBounds.width.toDp() }
        // 图标按钮（alignEnd）和比菜单还宽的锚（整行、整段内容）和它的右边对齐、向左展开，其余（胶囊、底栏按钮）和它水平居中；
        // 贴着屏幕边的由 Miuix 收回窗口里
        val alignment =
            if (alignEnd || anchorWidth > MenuSizing.maxWidth) Alignment.End
            else Alignment.CenterHorizontally
        val sizing =
            if (coverAnchor)
                MenuSizing.copy(
                    minWidth = anchorWidth.coerceIn(MenuSizing.minWidth, MenuSizing.maxWidth),
                )
            else MenuSizing
        if (belowAnchor) {
            val spec =
                with(density) {
                    belowAnchorPopupSpec(
                        anchorBounds = anchorBounds,
                        containerHeightPx = hostHeightPx,
                        gapPx = MenuBelowAnchorGap.toPx(),
                        safeMarginPx = PopupSafeMargin.toPx(),
                        defaultMaxHeightPx = sizing.maxHeight.toPx(),
                        minMaxHeightPx = MenuMinMaxHeight.toPx(),
                    )
                }
            GlassPopup(
                show = visible,
                onDismissRequest = onDismiss,
                anchorBounds = spec.anchor,
                backdrop = backdrop,
                visuals = ClearGlass.popupVisuals(),
                sizing = sizing.copy(maxHeight = with(density) { spec.maxHeightPx.toDp() }),
                horizontalAlignment = alignment,
            ) {
                StackedMask(stacked, content)
            }
        } else {
            // 用 GlassTransformPopup 不用 GlassPopup：GlassPopup 的弹出、收起以菜单停下后那个框的对齐边为起点，不看锚，菜单被收进屏幕里时
            // 就从控件旁边长出来；这个从锚的中心、按锚的大小长到停下的位置，收起时缩回锚上。停下的位置两者一样。
            // 不传 stacked：它把一级菜单朝锚那一角缩小 5%，二级菜单按一级原来的大小摆，两层的左缘、文字起点就错开了，缩小后
            // 一级的角上还露出被盖住的入口。蒙层由 StackedMask 照样画（和下拉行的菜单一样），二级菜单开着时点一级的地方由二级的点外面收起接住
            GlassTransformPopup(
                show = visible,
                onDismissRequest = onDismiss,
                anchor = glass,
                backdrop = backdrop,
                anchorContent = {},
                visuals = ClearGlass.popupVisuals(),
                sizing = sizing,
                horizontalAlignment = alignment,
            ) {
                StackedMask(stacked, content)
            }
        }
    }
}

/** 锚在触发控件下方时的弹窗锚点与最大高度计算结果。 */
internal data class BelowAnchorPopupSpec(val anchor: Rect, val maxHeightPx: Float)

/**
 * 计算锚在触发控件下方时的弹窗锚点与最大高度：顶边落在触发控件底边往下 [gapPx]，避免盖住顶栏； 高度限制在可用空间（扣除 [safeMarginPx]）与
 * [defaultMaxHeightPx] 之间，避免伸到底栏下面。
 */
internal fun belowAnchorPopupSpec(
    anchorBounds: Rect,
    containerHeightPx: Float,
    gapPx: Float,
    safeMarginPx: Float,
    defaultMaxHeightPx: Float,
    minMaxHeightPx: Float,
): BelowAnchorPopupSpec {
    val top = anchorBounds.bottom + gapPx
    val ceiling = defaultMaxHeightPx.coerceAtLeast(minMaxHeightPx)
    val maxHeight =
        if (containerHeightPx > 0f) {
            (containerHeightPx - top - safeMarginPx).coerceIn(
                minMaxHeightPx,
                ceiling,
            )
        } else {
            defaultMaxHeightPx
        }
    return BelowAnchorPopupSpec(
        anchor = Rect(anchorBounds.left, top, anchorBounds.right, top),
        maxHeightPx = maxHeight,
    )
}

/** 锚的布局坐标。会话列表、聊天气泡每一行都挂着菜单，位置不写进 Compose 状态（滚动时每帧都会变，写进状态就每帧重组一遍），菜单打开时才算一次窗口坐标。 */
internal class MenuAnchor {
    var coordinates: LayoutCoordinates? = null

    fun bounds(): Rect = coordinates?.takeIf { it.isAttached }?.boundsInWindow() ?: Rect.Zero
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
    MenuPopup(show, entries, onDismiss, onDismissFinished, onPicked, materialAnchor = glass) {
        visible,
        backdrop,
        stacked,
        _,
        content ->
        GlassDropdownPopup(
            show = visible,
            onDismissRequest = onDismiss,
            anchorBounds = remember(show) { valueBounds() },
            backdrop = backdrop,
            anchor = glass,
            visuals = ClearGlass.popupVisuals(),
            sizing = MenuSizing,
        ) {
            StackedMask(stacked, content)
        }
    }
}

/**
 * 二级菜单打开时盖在一级菜单行上的蒙层，照 Miuix GlassTransformPopup 的 stacked（同一个颜色、同一条弹簧），分得出哪层在上面；超出行的部分由面板
 * 自己的圆角裁掉，正好盖满面板。两种一级菜单都用它、不用 stacked 本身：那会把一级面板缩小 5%，和二级菜单对不齐（GlassDropdownPopup 也没有 stacked）。
 */
@Composable
private fun StackedMask(stacked: Boolean, content: @Composable ColumnScope.() -> Unit) {
    val mask = GlassPopupDefaults.maskColor()
    val maskAlpha by
        animateFloatAsState(
            targetValue = if (stacked) 1f else 0f,
            animationSpec = GlassMotion.secondaryPopup(stacked),
            label = "menuStackedMask",
        )
    Column(
        Modifier.fillMaxWidth().drawWithContent {
            drawContent()
            if (maskAlpha > 0f) {
                drawRect(
                    mask.copy(alpha = mask.alpha * maskAlpha.coerceIn(0f, 1f)),
                    topLeft = Offset(-size.width, -size.height),
                    size = Size(size.width * 3, size.height * 3),
                )
            }
        },
        content = content,
    )
}

/**
 * 弹层本身：挂在最外层的 Miuix Scaffold 上，一级菜单由 [primary] 用给它的显隐、二级菜单是否叠在上面（stacked）和内容画出来，二级菜单在这里画。 叠法照 Miuix
 * 的 GlassIconDropdownMenu：二级菜单从那一行的位置长出来，至少和一级菜单一样宽，毛玻璃里透出一级菜单；
 * 一级菜单退到后面、盖一层蒙层。没打开过时什么都不建；收起动画放完撤下弹层、调 [onDismissFinished]。
 */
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
            backdrop: Backdrop?,
            stacked: Boolean,
            hostHeightPx: Float,
            content: @Composable ColumnScope.() -> Unit,
        ) -> Unit,
) {
    val mounted = remember { mutableStateOf(show) }
    if (show) mounted.value = true
    if (!mounted.value) return
    val groups = remember(entries) { entries.nonEmpty() }
    val onClosed by rememberUpdatedState(onDismissFinished)
    // 二级菜单：childOpen 管弹出收起，child 留到收起动画放完，收起时内容不跟着先没了
    var child by remember { mutableStateOf<MenuItem?>(null) }
    var childOpen by remember { mutableStateOf(false) }
    var childBounds by remember { mutableStateOf(Rect.Zero) }
    // 一级菜单的宽（量的是撑满面板的那一列）：二级菜单至少这么宽，不比一级窄、让一级的边角从旁边露出来
    var primaryWidth by remember { mutableStateOf(0.dp) }
    LaunchedEffect(show) {
        if (!show) {
            childOpen = false
            // 等的是收起动画，跟动画一样按动画时长缩放（系统的动画速度设置；截图测试里是 0）：撤下之前这一层盖在页面和随后弹出的对话框上面，挡着点按
            scaledDelay(MENU_EXIT_MILLIS)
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
        val density = LocalDensity.current
        val imeBottomPx = WindowInsets.ime.getBottom(density)
        val extraBottom =
            with(density) { (bottomReservedPx() - imeBottomPx).coerceAtLeast(0).toDp() }
        val primaryBackdrop = rememberLayerBackdrop()
        val layeredBackdrop =
            remember(backdrop, primaryBackdrop) {
                backdrop?.let { StackedBackdrop(it, primaryBackdrop) }
            }
        BoxWithConstraints(Modifier.fillMaxSize().imePadding().padding(bottom = extraBottom)) {
            val hostHeightPx = constraints.maxHeight.toFloat()
            // 二级菜单在的时候才把一级菜单录下来给它做毛玻璃；录进二级菜单自己就成了自己采自己
            Box(
                if (child != null) Modifier.matchParentSize().layerBackdrop(primaryBackdrop)
                else Modifier.matchParentSize(),
            ) {
                primary(show && entered, backdrop, show && childOpen, hostHeightPx) {
                    // 全部包成一列：Miuix 的玻璃菜单估算高度时只量前 8 个子项，多出来的要滚动才看得到，逐行放的话七项加一条分隔线就把删除挤进了滚动区。
                    // 量的是撑满面板的这一列，给二级菜单定最小宽度
                    Column(
                        Modifier.fillMaxWidth().onSizeChanged {
                            primaryWidth = with(density) { it.width.toDp() }
                        },
                    ) {
                        MenuRows(groups, onPick = pick) { item, rowBounds ->
                            // 行的位置在一级菜单退到后面之前取，二级菜单从这里长出来
                            child = item
                            childBounds = rowBounds
                            childOpen = true
                        }
                    }
                }
            }
            GlassSecondaryPopup(
                show = show && childOpen,
                onDismissRequest = { childOpen = false },
                anchorBounds = childBounds,
                backdrop = layeredBackdrop,
                materialAnchor = materialAnchor,
                visuals = ClearGlass.popupVisuals(),
                sizing = MenuSizing.copy(minWidth = maxOf(MenuSizing.minWidth, primaryWidth)),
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
    val groups = parent.children.orEmpty().nonEmpty()
    if (groups.isNotEmpty()) MenuDivider()
    // 行直接放进弹层，没有像一级菜单那样包成一列：超过 8 项时照 Miuix 的估高在弹层里滚动
    // 只有两层：再往下的项即使带 children 也当普通项选
    MenuRows(groups, onPick = onPick) { item, _ -> onPick(item) }
}

/** 二级菜单毛玻璃里看到的东西：页面背景上叠着一级菜单（照 Miuix 的 GlassIconDropdownMenu）。不叠的话二级菜单只采页面， 一级菜单在它下面的那部分整个看不见。 */
private class StackedBackdrop(private val page: Backdrop, private val primary: Backdrop) :
    Backdrop {
    override val isCoordinatesDependent = true
    override val offsetResidualX: Float
        get() = page.offsetResidualX

    override val offsetResidualY: Float
        get() = page.offsetResidualY

    override fun DrawScope.drawBackdrop(
        density: Density,
        coordinates: LayoutCoordinates?,
        layerBlock: (GraphicsLayerScope.() -> Unit)?,
        downscaleFactor: Float,
    ) {
        with(page) { drawBackdrop(density, coordinates, layerBlock, downscaleFactor) }
        with(primary) { drawBackdrop(density, coordinates, layerBlock, downscaleFactor) }
    }
}

/** 占图标位置的空图标，大小和 Miuix 菜单项的图标一样。 */
private val BlankMenuIcon =
    ImageVector.Builder(
            name = "BlankMenuIcon",
            defaultWidth = GlassPopupDefaults.ItemIconSize,
            defaultHeight = GlassPopupDefaults.ItemIconSize,
            viewportWidth = 1f,
            viewportHeight = 1f,
        )
        .build()

/** 去掉没有项的组：空组不占分隔线。 */
private fun List<MenuEntry>.nonEmpty(): List<MenuEntry> = filter { it.items.isNotEmpty() }

private fun MenuItem.hasChildItems(): Boolean = children.orEmpty().any { it.items.isNotEmpty() }

/** 菜单的各组逐行放进调用处的布局（一级、二级共用），组与组之间一条分隔线；带二级菜单的项点了交给 [onOpenChild]（带上这一行此刻的窗口坐标），其余的交给 [onPick]。 */
@Composable
private fun MenuRows(
    groups: List<MenuEntry>,
    onPick: (MenuItem) -> Unit,
    onOpenChild: (MenuItem, Rect) -> Unit,
) {
    groups.forEachIndexed { index, entry ->
        if (index > 0) MenuDivider()
        val iconSlot = entry.hasIcon()
        entry.items.forEach { item ->
            MenuGroupRow(item, entry.enabled, iconSlot, onPick, onOpenChild)
        }
    }
}

/** 这一组里有没有带图标的项：有就整组都留出图标的位置，没图标的项文字和带图标的对齐。 */
private fun MenuEntry.hasIcon(): Boolean = items.any { it.icon != null }

@Composable
private fun MenuGroupRow(
    item: MenuItem,
    groupEnabled: Boolean,
    iconSlot: Boolean,
    onPick: (MenuItem) -> Unit,
    onOpenChild: (MenuItem, Rect) -> Unit,
) {
    val hasChildren = item.hasChildItems()
    val anchor = remember { MenuAnchor() }
    MenuRow(
        item,
        groupEnabled,
        iconSlot,
        if (hasChildren) Modifier.onPlaced { anchor.coordinates = it } else Modifier,
    ) {
        if (hasChildren) onOpenChild(item, anchor.bounds()) else onPick(item)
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
    val contentColor =
        if (item.alert) MiuixTheme.colorScheme.error else MiuixTheme.colorScheme.onSurfaceContainer
    GlassPopupItem(
        text = item.text,
        onClick = onClick,
        modifier = modifier,
        // Miuix 只在给了图标时画图标位；组里别的项有图标时，给一个空图标占住同样的位置
        icon = item.icon ?: BlankMenuIcon.takeIf { iconSlot },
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

/** 锚在触发控件下方时，弹窗顶边与控件底边之间的间距。 */
private val MenuBelowAnchorGap = 6.dp

/** 锚在触发控件下方时的最小限高，避免极端矮屏或大键盘下弹窗被压扁到无法交互。 */
private val MenuMinMaxHeight = 120.dp

/** 菜单收回锚上时的圆角。 */
private val MenuAnchorCorner = ZetaCorner.L

/** 收起动画的时长（照 Eta 的 GlassSpinnerPreference），放完才把弹层从 Scaffold 上撤下。 */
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
 * 带下拉箭头的入口（设备切换、Agent/模型切换共用），显示当前选的值，与同 Box 内的 [AnchoredMenu] 配合使用。玻璃态最小高度对齐
 * [GlassPillGroupHeight]（44dp），非玻璃态至少 38dp 高，最宽和别的胶囊一样（[PillMaxWidth]），名字太长时省略名字、箭头留着。
 * [cornerRadius] 为 null 时是胶囊（聊天页中间的那些）；给了就是这一档圆角（取 [ZetaCorner]）的超椭圆矩形，和旁边同一形状的入口块并排时用（侧栏顶部）。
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
        val backdrop = currentGlassBackdrop()
        val glassShape =
            remember(cornerRadius) {
                cornerRadius?.let(::clearGlassShape) ?: CapsuleGlassShape
            }
        val edgeShape = if (cornerRadius == null) CircleShape else glassShape
        val glassSurface =
            if (cornerRadius == null) {
                Modifier.clearGlassCapsule(backdrop)
            } else {
                val fill = GlassTopAppBarDefaults.buttonFill()
                Modifier.clearGlass(
                    backdrop = backdrop,
                    shape = glassShape,
                    edgeShape = glassShape,
                    fallback = { Modifier.background(fill, glassShape).outerEdge(glassShape) },
                )
            }
        return Modifier.glassClickable(enabled = enabled, onClick = onClick)
            .then(glassSurface)
            .clip(edgeShape)
    }
    val shape = remember(cornerRadius) { cornerRadius?.let(::SquircleShape) ?: CircleShape }
    val fill = MiuixTheme.colorScheme.tonalFill
    val baseSurface =
        if (cornerRadius == null) Modifier.background(fill, CircleShape)
        // 半透明的底在超椭圆上用 squircleSurface 画
        else Modifier.squircleSurface(fill, cornerRadius)
    val interactionModifier =
        when {
            !enabled ->
                Modifier.semantics(mergeDescendants = true) {
                    role = Role.Button
                    disabled()
                }
            showIndication -> Modifier.clickable(role = Role.Button, onClick = onClick)
            else ->
                Modifier.clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                )
        }
    return baseSurface.clip(shape).then(interactionModifier)
}

/** 弹层、长按说明与屏幕左右边缘保持的安全距离（同 Miuix 玻璃弹窗）。 */
val PopupSafeMargin: Dp = GlassPopupDefaults.SafeMargin

/**
 * 锚在控件旁的长按说明（基于 Miuix `TooltipBox`），并把横向位置收进离窗口左右边各 [PopupSafeMargin] 的安全范围内，
 * 避免贴着屏幕边的控件弹出说明时紧贴屏幕边缘。
 */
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
