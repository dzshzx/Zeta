package com.dzshzx.zeta.ui.browser

import android.annotation.SuppressLint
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
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsBottomHeight
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.browser.AgentBrowser
import com.dzshzx.zeta.phone.browser.BrowserUrls
import com.dzshzx.zeta.ui.app.SystemBarsFollowTheme
import com.dzshzx.zeta.ui.app.ZetaWindowRoot
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.FloatingOverlayVisibility
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.BottomBarBandHeight
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EdgeBarHost
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.GlassActionPillGroup
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.bottomBarSurface
import com.dzshzx.zeta.ui.components.miuix.glassFloatSurface
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 浏览器页：显示 Claude 在用的那个页面（[AgentBrowser] 的 WebView 挂过来），有地址栏、前进后退、刷新和清除数据。 用户在页面上点按就是接管，Claude
 * 的浏览器操作先等着，点“交还”或离开本页后继续。 单独一个 Activity（照 Eta）：WebView 留在固定的窗口里，进出动画由系统合成，不受 Compose 页面切换的裁剪影响。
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
) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    val pageBackdrop = rememberPageBackdrop()
    var address by remember { mutableStateOf(TextFieldValue("")) }
    var editing by remember { mutableStateOf(false) }
    var confirmClear by remember { mutableStateOf(false) }
    val url = AgentBrowser.url
    val host = BrowserUrls.host(url).ifEmpty { url.takeIf { it != "about:blank" }.orEmpty() }

    fun cancelEdit() {
        focus.clearFocus(force = true)
        keyboard?.hide()
        editing = false
    }

    BackHandler(enabled = editing || canGoBack) {
        if (editing) cancelEdit() else onGoBack()
    }

    LaunchedEffect(editing) {
        if (editing) address = TextFieldValue(url, TextRange(0, url.length))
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
                pageBackdrop = pageBackdrop,
                editing = editing,
                host = host,
                address = address,
                secure = url.startsWith("https://"),
                onStartEdit = { editing = true },
                onAddressChange = { address = it },
                onGo = ::go,
                onCancelEdit = ::cancelEdit,
                onExit = onExit,
                onClearData = { confirmClear = true },
            )
        },
    ) { innerPadding ->
        Box(Modifier.fillMaxSize()) {
            Box(
                Modifier.fillMaxSize().pageBlurSource(pageBackdrop, fallbackColor = colors.surface),
            ) {
                BrowserPage(
                    modifier =
                        Modifier.fillMaxSize()
                            .padding(top = innerPadding.calculateTopPadding())
                            .windowInsetsPadding(
                                barSafeInsets().only(WindowInsetsSides.Horizontal),
                            )
                            .windowInsetsPadding(WindowInsets.ime.only(WindowInsetsSides.Bottom)),
                )
            }
            PageBlurHost(pageBackdrop) {
                FloatingOverlayVisibility(
                    visible = !editing,
                    modifier = Modifier.align(Alignment.BottomCenter),
                    enter = fadeIn(),
                    exit = fadeOut(),
                    label = "browser-bottom-overlay",
                ) {
                    BrowserBottomOverlay(
                        canGoBack = canGoBack,
                        onGoBack = onGoBack,
                        url = url,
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
}

@Composable
private fun BrowserTopBar(
    pageBackdrop: PageLayerBackdrop?,
    editing: Boolean,
    host: String,
    address: TextFieldValue,
    secure: Boolean,
    onStartEdit: () -> Unit,
    onAddressChange: (TextFieldValue) -> Unit,
    onGo: () -> Unit,
    onCancelEdit: () -> Unit,
    onExit: () -> Unit,
    onClearData: () -> Unit,
) {
    PageTopBar(
        title = "",
        isContentScrolled = true,
        backdrop = pageBackdrop,
        centeredTitle = true,
        navigationIcon = {
            IconActionButton(
                icon = MiuixSymbolIcons.Close1,
                contentDescription = Strings.browserClose(),
                onClick = if (editing) onCancelEdit else onExit,
            )
        },
        actions = {
            TopBarMoreMenu(
                listOf(
                    MenuEntry(
                        items =
                            listOf(
                                MenuItem(
                                    text = Strings.browserClearData(),
                                    onClick = onClearData,
                                ),
                            ),
                    ),
                ),
            )
        },
        bottomContent = {
            LoadingLine(visible = AgentBrowser.loading, progress = AgentBrowser.progress)
        },
        titleContent = {
            BrowserAddressTitle(
                editing = editing,
                host = host,
                address = address,
                secure = secure,
                onStartEdit = onStartEdit,
                onAddressChange = onAddressChange,
                onGo = onGo,
                onCancelEdit = onCancelEdit,
            )
        },
    )
}

@Composable
private fun BrowserAddressTitle(
    editing: Boolean,
    host: String,
    address: TextFieldValue,
    secure: Boolean,
    onStartEdit: () -> Unit,
    onAddressChange: (TextFieldValue) -> Unit,
    onGo: () -> Unit,
    onCancelEdit: () -> Unit,
) {
    if (editing) {
        BrowserAddressInput(
            address = address,
            secure = secure,
            onAddressChange = onAddressChange,
            onGo = onGo,
            onCancelEdit = onCancelEdit,
        )
        return
    }
    val colors = MiuixTheme.colorScheme
    val display = host.ifEmpty { Strings.browserAddressHint() }
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .clip(CircleShape)
                .clickable(
                    role = Role.Button,
                    onClickLabel = Strings.browserAddressHint(),
                    onClick = onStartEdit,
                )
                .padding(horizontal = 8.dp, vertical = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = display,
            style = MiuixTheme.textStyles.title3,
            fontWeight = ZetaFontWeight.PageTitle,
            color = if (host.isNotEmpty()) colors.onBackground else colors.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.Center,
        )
    }
}

@Composable
private fun BrowserAddressInput(
    address: TextFieldValue,
    secure: Boolean,
    onAddressChange: (TextFieldValue) -> Unit,
    onGo: () -> Unit,
    onCancelEdit: () -> Unit,
) {
    val focusRequester = remember { FocusRequester() }
    var hadFocus by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { focusRequester.requestFocus() }
    TextField(
        value = address,
        onValueChange = onAddressChange,
        modifier =
            Modifier.fillMaxWidth().focusRequester(focusRequester).onFocusChanged { state ->
                if (state.hasFocus) {
                    hadFocus = true
                } else if (hadFocus) {
                    onCancelEdit()
                }
            },
        label = Strings.browserAddressHint(),
        compact = true,
        leadingIcon = if (secure) MiuixSymbolIcons.Lock else ZetaIcons.Globe,
        showClearButton = true,
        singleLine = true,
        keyboardOptions =
            KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
        keyboardActions = KeyboardActions(onGo = { onGo() }),
    )
}

@Composable
private fun BrowserBottomOverlay(canGoBack: Boolean, onGoBack: () -> Unit, url: String) {
    Column(modifier = Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        StatusPill(Modifier.padding(horizontal = 16.dp).padding(bottom = 10.dp))
        BrowserBottomBar(canGoBack = canGoBack, onGoBack = onGoBack, url = url)
    }
}

internal const val BrowserBottomBarBackgroundTag = "browser_bottom_bar_background"

@Composable
internal fun BrowserBottomBar(canGoBack: Boolean, onGoBack: () -> Unit, url: String) {
    val bottomSafe = barSafeInsets()
    Box(Modifier.fillMaxWidth()) {
        Box(
            Modifier.align(Alignment.BottomCenter)
                .fillMaxWidth()
                .testTag(BrowserBottomBarBackgroundTag)
                .bottomBarSurface(),
        ) {
            Column {
                Spacer(Modifier.height(BottomBarBandHeight))
                Spacer(Modifier.windowInsetsBottomHeight(bottomSafe))
            }
        }
        EdgeBarHost {
            Row(
                modifier =
                    Modifier.align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .windowInsetsPadding(
                            bottomSafe.only(
                                WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal,
                            ),
                        )
                        .padding(
                            horizontal = GlassTopAppBarDefaults.HorizontalPadding,
                            vertical = BottomBarVerticalPadding,
                        ),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconActionButton(
                    icon = MiuixSymbolIcons.ChevronBackward,
                    contentDescription = Strings.browserBack(),
                    enabled = canGoBack,
                    onClick = onGoBack,
                )
                BrowserActionPill(url = url)
            }
        }
    }
}

@Composable
private fun BrowserActionPill(url: String) {
    val context = LocalContext.current
    val loading = AgentBrowser.loading
    val hasPage = AgentBrowser.hasPage()
    GlassActionPillGroup {
        FlatIconButton(
            icon = MiuixSymbolIcons.ChevronForward,
            contentDescription = Strings.browserForward(),
            size = IconButtonSize.Large,
            enabled = AgentBrowser.canGoForward,
            onClick = AgentBrowser::forwardByUser,
        )
        FlatIconButton(
            icon = if (loading) MiuixSymbolIcons.Close1 else MiuixSymbolIcons.Refresh,
            contentDescription = if (loading) Strings.browserStop() else Strings.browserReload(),
            size = IconButtonSize.Large,
            enabled = hasPage,
            onClick = AgentBrowser::reloadOrStopByUser,
        )
        FlatIconButton(
            icon = ZetaIcons.Globe,
            contentDescription = Strings.browserViewInBrowser(),
            size = IconButtonSize.Large,
            enabled = hasPage && url.isNotBlank(),
            onClick = { openExternalBrowser(context, url) },
        )
    }
}

private fun openExternalBrowser(context: Context, url: String) {
    val parsed = runCatching { Uri.parse(url) }.getOrNull() ?: return
    val intent = Intent(Intent.ACTION_VIEW, parsed).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    runCatching { context.startActivity(intent) }
}

@Composable
private fun BrowserPage(modifier: Modifier) {
    Box(modifier) {
        AndroidView(
            factory = { ctx -> TakeOverFrame(ctx).also { AgentBrowser.attach(it, ctx) } },
            onRelease = { AgentBrowser.detach(it) },
            modifier = Modifier.fillMaxSize(),
        )
        if (!AgentBrowser.hasPage() && !AgentBrowser.loading) {
            PageMessage(message = Strings.browserEmpty())
        }
    }
}

@Composable
private fun StatusPill(modifier: Modifier = Modifier) {
    val colors = MiuixTheme.colorScheme
    val controlling = AgentBrowser.userControlling
    val action = AgentBrowser.agentAction
    if (!controlling && action == null) return
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .glassFloatSurface()
                .padding(start = 16.dp, end = 6.dp)
                .heightIn(min = 44.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OnGlassPanel {
            StatusDot(if (controlling) StatusTone.UserControl else StatusTone.Running)
            Spacer(Modifier.width(8.dp))
            Text(
                text =
                    if (controlling) Strings.browserUserControlling()
                    else Strings.browserClaudeActing(action.orEmpty()),
                style = MiuixTheme.textStyles.footnote1,
                color = colors.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).padding(vertical = 12.dp),
            )
            if (controlling) {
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
    Box(Modifier.fillMaxWidth().height(2.dp)) {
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
        modifier = Modifier.padding(start = 6.dp),
        tint = MiuixTheme.colorScheme.primary,
    ) {
        BrowserActivity.open(context)
    }
}
