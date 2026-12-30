package com.dzshzx.zeta.ui.browser

import android.annotation.SuppressLint
import android.app.Application
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.view.MotionEvent
import android.widget.FrameLayout
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.compose.LifecycleStartEffect
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.browser.AgentBrowser
import com.dzshzx.zeta.phone.browser.BrowserLayout
import com.dzshzx.zeta.phone.browser.BrowserUrls
import com.dzshzx.zeta.ui.app.SystemBarsFollowTheme
import com.dzshzx.zeta.ui.app.ZetaWindowRoot
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.FloatingOverlayVisibility
import com.dzshzx.zeta.ui.components.FloatingShadowBleed
import com.dzshzx.zeta.ui.components.InlineTrailingVisibility
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.FloatingBarHost
import com.dzshzx.zeta.ui.components.miuix.FloatingPillHeight
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.PageTopBarRowHeight
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import com.dzshzx.zeta.ui.components.miuix.TopBarHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.components.miuix.solidCapsule
import com.dzshzx.zeta.ui.components.miuix.solidFloatSurface
import com.dzshzx.zeta.ui.components.rememberRetained
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.SearchClearButton
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 浏览器页：显示代理在用的那个页面（[AgentBrowser] 的 WebView 挂过来），有地址栏、前进后退、刷新和清除数据。 用户在页面上点按就是接管，代理
 * 的浏览器操作先等着，点“交还”或离开本页后继续。单独一个 Activity：WebView 留在固定的窗口里，进出动画由系统合成，不受 Compose 页面切换的裁剪影响。
 */
class BrowserActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val runtime = ZetaRuntime.get(application)
        setContent {
            SystemBarsFollowTheme(runtime.deviceSettings.darkTheme)
            ZetaWindowRoot(runtime) { BrowserScreen(onExit = ::finish) }
        }
    }

    companion object {
        /** 打开浏览器页。从 Activity 里调用时开在同一块屏上。 */
        fun open(context: Context) {
            val intent = Intent(context, BrowserActivity::class.java)
            if (context !is android.app.Activity) intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(intent)
        }
    }
}

@SuppressLint("ViewConstructor")
private class TakeOverFrame(context: Context) : FrameLayout(context) {
    override fun onInterceptTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) AgentBrowser.takeOverByUser()
        return false
    }
}

@Composable
internal fun BrowserScreen(
    onExit: () -> Unit,
    canGoBack: Boolean = AgentBrowser.canGoBack,
    onGoBack: () -> Unit = AgentBrowser::backByUser,
    url: String = AgentBrowser.url,
) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    var address by remember { mutableStateOf(TextFieldValue("")) }
    var editing by remember { mutableStateOf(false) }
    var confirmClear by remember { mutableStateOf(false) }
    val host = BrowserUrls.host(url).ifEmpty { url.takeUnless(BrowserUrls::isBlankPage).orEmpty() }

    fun cancelEdit() {
        focus.clearFocus(force = true)
        keyboard?.hide()
        editing = false
    }

    BackHandler(enabled = editing || canGoBack) {
        if (editing) cancelEdit() else onGoBack()
    }

    LaunchedEffect(editing) {
        if (editing) {
            val initial = url.takeUnless(BrowserUrls::isBlankPage).orEmpty()
            address = TextFieldValue(initial, TextRange(0, initial.length))
        }
    }
    LaunchedEffect(url, editing) {
        if (!editing) address = TextFieldValue(host)
    }

    fun go() {
        val input = address.text.trim()
        if (input.isEmpty()) return
        val target = if (input == BrowserUrls.host(url)) url else input
        val problem = AgentBrowser.navigateByUser(context, target)
        if (problem != null) {
            context.showToast(problem, long = true)
            return
        }
        // 页面开始加载时 WebView 会抢走 View 焦点，Compose 这边的焦点不一定跟着变：显式退出编辑
        cancelEdit()
        address = TextFieldValue(BrowserUrls.host(AgentBrowser.url).ifEmpty { input })
    }

    Scaffold(
        containerColor = Color.Transparent,
        contentWindowInsets = WindowInsets(0),
        topBar = {
            BrowserTopBar(
                editing = editing,
                host = host,
                address = address,
                url = url,
                canGoBack = canGoBack,
                onGoBack = onGoBack,
                onExit = onExit,
                onStartEdit = { editing = true },
                onAddressChange = { address = it },
                onGo = ::go,
                onCancelEdit = ::cancelEdit,
                menu = browserMenu(url, onClearData = { confirmClear = true }, onExit = onExit),
            )
        },
    ) { innerPadding ->
        val pageModifier =
            Modifier.fillMaxSize()
                .padding(top = innerPadding.calculateTopPadding())
                .windowInsetsPadding(
                    barSafeInsets().only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom),
                )
                .windowInsetsPadding(WindowInsets.ime.only(WindowInsetsSides.Bottom))
        val currentCancelEdit by rememberUpdatedState(::cancelEdit)
        Box(Modifier.fillMaxSize().background(colors.surface)) {
            Box(pageModifier) {
                BrowserPage(modifier = Modifier.fillMaxSize())
                if (editing) {
                    // 编辑地址时在页面上方叠透明拦截层：按下即消费并退出编辑，不穿透触发接管。
                    Box(
                        modifier =
                            Modifier.matchParentSize().pointerInput(Unit) {
                                awaitEachGesture {
                                    awaitFirstDown(requireUnconsumed = false).consume()
                                    currentCancelEdit()
                                    waitForUpOrCancellation()?.consume()
                                }
                            },
                    )
                }
            }
            val controlling = AgentBrowser.userControlling
            val agentAction = AgentBrowser.agentAction
            val showStatus = !editing && (controlling || agentAction != null)
            val retainedStatus =
                rememberRetained((controlling to agentAction).takeIf { showStatus })
            FloatingOverlayVisibility(
                visible = showStatus,
                modifier = Modifier.align(Alignment.BottomCenter),
                enter = fadeIn(ZetaMotion.EffectsFast),
                exit = fadeOut(ZetaMotion.EffectsFast),
                shadowBleed = PaddingValues(top = FloatingShadowBleed),
                label = "browser-bottom-overlay",
            ) {
                val (shownControlling, shownAction) = retainedStatus ?: (controlling to agentAction)
                StatusPill(
                    controlling = shownControlling,
                    action = shownAction,
                    modifier =
                        Modifier.windowInsetsPadding(
                                barSafeWithImeInsets()
                                    .only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom),
                            )
                            .padding(horizontal = ZetaSpacing.Lg)
                            .padding(bottom = ZetaSpacing.SmPlus),
                )
            }
            ConfirmDialog(
                show = confirmClear,
                title = Strings.browserClearData(),
                summary = Strings.browserClearDataSummary(),
                confirmText = Strings.browserClear(),
                destructive = true,
                onConfirm = {
                    confirmClear = false
                    AgentBrowser.clearDataByUser(context) {
                        context.showToast(Strings.browserCleared())
                    }
                },
                onDismissRequest = { confirmClear = false },
            )
        }
    }
}

/** 一行放下：后退、前进｜地址｜刷新、更多。编辑地址时两边的按钮收起，地址框占满。 */
@Composable
internal fun BrowserTopBar(
    editing: Boolean,
    host: String,
    address: TextFieldValue,
    url: String,
    canGoBack: Boolean,
    onGoBack: () -> Unit,
    onExit: () -> Unit,
    onStartEdit: () -> Unit,
    onAddressChange: (TextFieldValue) -> Unit,
    onGo: () -> Unit,
    onCancelEdit: () -> Unit,
    menu: List<MenuEntry>,
) {
    FloatingBarHost {
        Column(
            Modifier.fillMaxWidth()
                .background(MiuixTheme.colorScheme.surface)
                .windowInsetsPadding(
                    barSafeInsets().only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal),
                ),
        ) {
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .heightIn(min = BarHeight)
                        .padding(horizontal = TopBarHorizontalPadding, vertical = ZetaSpacing.Xs),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                BarSide(visible = !editing) {
                    IconActionButton(
                        icon = MiuixSymbolIcons.ChevronBackward,
                        contentDescription =
                            if (canGoBack) Strings.browserBack() else Strings.browserClose(),
                        onClick = if (canGoBack) onGoBack else onExit,
                    )
                    Spacer(Modifier.width(ZetaSpacing.Xxs))
                    FlatIconButton(
                        icon = MiuixSymbolIcons.ChevronForward,
                        contentDescription = Strings.browserForward(),
                        size = IconButtonSize.Medium,
                        enabled = AgentBrowser.canGoForward,
                        onClick = AgentBrowser::forwardByUser,
                    )
                }
                AddressPill(
                    editing = editing,
                    host = host,
                    address = address,
                    url = url,
                    onStartEdit = onStartEdit,
                    onAddressChange = onAddressChange,
                    onGo = onGo,
                    onCancelEdit = onCancelEdit,
                    modifier = Modifier.weight(1f).padding(horizontal = ZetaSpacing.Xs),
                )
                BarSide(visible = editing) {
                    Box(
                        modifier =
                            Modifier.heightIn(min = AddressHeight)
                                .clip(CircleShape)
                                .clickable(role = Role.Button, onClick = onCancelEdit)
                                .padding(horizontal = ZetaSpacing.SmPlus),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = Strings.commonCancel(),
                            style = MiuixTheme.textStyles.body2,
                            color = MiuixTheme.colorScheme.primary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                BarSide(visible = !editing) {
                    val loading = AgentBrowser.loading
                    FlatIconButton(
                        icon = if (loading) MiuixSymbolIcons.Close1 else MiuixSymbolIcons.Refresh,
                        contentDescription =
                            if (loading) Strings.browserStop() else Strings.browserReload(),
                        size = IconButtonSize.Medium,
                        enabled = AgentBrowser.hasPage(),
                        onClick = AgentBrowser::reloadOrStopByUser,
                    )
                    Spacer(Modifier.width(ZetaSpacing.Xxs))
                    TopBarMoreMenu(menu)
                }
            }
            LoadingLine(visible = AgentBrowser.loading, progress = AgentBrowser.progress)
        }
    }
}

@Composable
private fun RowScope.BarSide(visible: Boolean, content: @Composable () -> Unit) {
    InlineTrailingVisibility(
        visible = visible,
        expandFrom = Alignment.Start,
        label = "browser-bar-side",
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            content()
        }
    }
}

/** 地址：平时只显示主机名，点一下换成整个网址来改。 */
@Composable
private fun AddressPill(
    editing: Boolean,
    host: String,
    address: TextFieldValue,
    url: String,
    onStartEdit: () -> Unit,
    onAddressChange: (TextFieldValue) -> Unit,
    onGo: () -> Unit,
    onCancelEdit: () -> Unit,
    modifier: Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val hint = Strings.browserAddressHint()
    Row(
        modifier =
            modifier
                .heightIn(min = AddressHeight)
                .solidCapsule(fill = SolidSurface.searchCapsuleFill())
                .then(
                    if (editing) Modifier
                    else
                        Modifier.clickable(
                            role = Role.Button,
                            onClickLabel = hint,
                            onClick = onStartEdit,
                        ),
                )
                .padding(
                    start = ZetaSpacing.Md,
                    end = if (editing) ZetaSpacing.Xs else ZetaSpacing.Md,
                    top = ZetaSpacing.Xs,
                    bottom = ZetaSpacing.Xs,
                ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector =
                if (url.startsWith("https://")) MiuixSymbolIcons.Lock else ZetaIcons.Globe,
            contentDescription = null,
            modifier = Modifier.size(15.dp),
            tint = colors.onSurfaceVariantSummary,
        )
        Spacer(Modifier.width(ZetaSpacing.Sm))
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (if (editing) address.text.isEmpty() else host.isEmpty()) {
                AddressText(hint, colors.onSurfaceVariantSummary)
            }
            if (editing) AddressInput(address, onAddressChange, onGo, onCancelEdit)
            else if (host.isNotEmpty()) AddressText(host, colors.onSurface)
        }
        InlineTrailingVisibility(
            visible = editing,
            expandFrom = Alignment.End,
            label = "browser-address-actions",
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                InlineTrailingVisibility(
                    visible = address.text.isNotEmpty(),
                    expandFrom = Alignment.End,
                    label = "browser-address-clear",
                ) {
                    SearchClearButton(
                        onClick = { onAddressChange(TextFieldValue("")) },
                        modifier = Modifier.size(IconButtonSize.Medium.box),
                        contentDescription = Strings.browserClearAddress(),
                    )
                }
                FlatIconButton(
                    icon = ZetaIcons.ArrowUp,
                    contentDescription = Strings.browserGo(),
                    size = IconButtonSize.Medium,
                    iconModifier = Modifier.rotate(90f),
                    enabled = address.text.isNotBlank(),
                    onClick = onGo,
                )
            }
        }
    }
}

@Composable
private fun AddressText(text: String, color: Color) =
    Text(
        text = text,
        style = MiuixTheme.textStyles.body2,
        color = color,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )

@Composable
private fun AddressInput(
    address: TextFieldValue,
    onAddressChange: (TextFieldValue) -> Unit,
    onGo: () -> Unit,
    onCancelEdit: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val label = Strings.browserAddressHint()
    val focusRequester = remember { FocusRequester() }
    var hadFocus by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { focusRequester.requestFocus() }
    BasicTextField(
        value = address,
        onValueChange = onAddressChange,
        modifier =
            Modifier.fillMaxWidth()
                .semantics { contentDescription = label }
                .focusRequester(focusRequester)
                .onFocusChanged { state ->
                    if (state.hasFocus) hadFocus = true else if (hadFocus) onCancelEdit()
                },
        textStyle = MiuixTheme.textStyles.body2.copy(color = colors.onSurface),
        cursorBrush = SolidColor(colors.primary),
        singleLine = true,
        keyboardOptions =
            KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
        keyboardActions = KeyboardActions(onGo = { onGo() }),
    )
}

private val BarHeight = PageTopBarRowHeight
private val AddressHeight = FloatingPillHeight

@Composable
private fun browserMenu(
    url: String,
    onClearData: () -> Unit,
    onExit: () -> Unit,
): List<MenuEntry> {
    val context = LocalContext.current
    val settings = ZetaRuntime.get(context.applicationContext as Application).settings
    val desktop = AgentBrowser.layout == BrowserLayout.Desktop
    return listOf(
        MenuEntry(
            listOf(
                MenuItem(
                    text = Strings.browserDesktopSite(),
                    selected = desktop,
                    onClick = {
                        settings.browserDesktop = !desktop
                        AgentBrowser.switchLayoutByUser(BrowserLayout.of(desktop = !desktop))
                    },
                ),
                MenuItem(
                    text = Strings.browserOpenExternal(),
                    enabled = AgentBrowser.hasPage(),
                    onClick = { openExternalBrowser(context, url) },
                ),
            ),
        ),
        MenuEntry(
            listOf(
                MenuItem(text = Strings.browserClearData(), onClick = onClearData),
                MenuItem(text = Strings.browserClose(), onClick = onExit),
            ),
        ),
    )
}

private fun openExternalBrowser(context: Context, url: String) {
    val parsed = runCatching { Uri.parse(url) }.getOrNull() ?: return
    val intent = Intent(Intent.ACTION_VIEW, parsed).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    runCatching { context.startActivity(intent) }
}

@Composable
private fun BrowserPage(modifier: Modifier) {
    val context = LocalContext.current
    val frame = remember { TakeOverFrame(context) }
    LifecycleStartEffect(frame) {
        AgentBrowser.attach(frame, context)
        onStopOrDispose { AgentBrowser.hostStopped(frame) }
    }
    Box(modifier) {
        AndroidView(
            factory = { frame },
            onRelease = { AgentBrowser.detach(it) },
            modifier = Modifier.fillMaxSize(),
        )
        if (!AgentBrowser.hasPage() && !AgentBrowser.loading) {
            PageMessage(message = Strings.browserEmpty())
        }
    }
}

@Composable
private fun StatusPill(
    controlling: Boolean,
    action: String?,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    if (!controlling && action == null) return
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .solidFloatSurface()
                .padding(start = ZetaSpacing.Lg, end = ZetaSpacing.XsPlus)
                .heightIn(min = ZetaControlSize.Touch),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        InPanelSurface {
            StatusDot(if (controlling) StatusTone.UserControl else StatusTone.Running)
            Spacer(Modifier.width(ZetaSpacing.Sm))
            Text(
                text =
                    if (controlling) Strings.browserUserControlling()
                    else Strings.browserAgentActing(action.orEmpty()),
                style = MiuixTheme.textStyles.footnote1,
                color = colors.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).padding(vertical = ZetaSpacing.Md),
            )
            InlineTrailingVisibility(
                visible = controlling,
                expandFrom = Alignment.End,
                label = "browser-handback-action",
            ) {
                ActionPill(
                    text = Strings.browserHandBack(),
                    onClick = { AgentBrowser.handBackByUser() },
                    primary = true,
                )
            }
        }
    }
}

@Composable
private fun LoadingLine(visible: Boolean, progress: Int) {
    val fraction = progress.coerceIn(0, 100) / 100f
    Box(
        Modifier.fillMaxWidth()
            .height(2.dp)
            .then(
                if (visible) {
                    Modifier.semantics {
                        progressBarRangeInfo = ProgressBarRangeInfo(fraction, 0f..1f)
                    }
                } else {
                    Modifier
                },
            ),
    ) {
        if (visible) {
            Box(
                Modifier.fillMaxHeight()
                    .fillMaxWidth(progress.coerceIn(5, 100) / 100f)
                    .background(MiuixTheme.colorScheme.primary),
            )
        }
    }
}

@Composable
internal fun BrowserStepButton() {
    val context = LocalContext.current
    FlatIconButton(
        icon = MiuixSymbolIcons.Forward,
        contentDescription = Strings.browserViewInBrowser(),
        size = IconButtonSize.Small,
        modifier = Modifier.padding(start = ZetaSpacing.XsPlus),
        tint = MiuixTheme.colorScheme.primary,
    ) {
        BrowserActivity.open(context)
    }
}
