package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.AsleepFrameAlpha
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.LiveFrames
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.drawFrame
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ChatStripStatusLines
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LocalPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.PageTopBarTotalHeight
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.topBarFallbackScrim
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.darkColorScheme

/** 输入卡片上方的“后台屏幕”条：这个对话的后台屏幕在用时出现，带实时缩略图和上面的应用名。 休眠时缩略图是休眠前那一帧，调暗显示。点它打开全屏查看（会唤醒）；右边是“移到主屏”和“关闭”。 */
@Composable
internal fun AgentDisplayStrip(
    phone: PhoneTools,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val screen = phone.agentDisplay ?: return
    val asleep by screen.asleep.collectAsState()
    ChatStrip(
        modifier = modifier,
        onClick = onOpen,
        onClickLabel = Strings.chatViewAgentDisplay(),
    ) {
        // 缩略图上下各多留 3dp，离条的上下边 6dp
        LiveScreen(
            screen = screen,
            rate = FrameRate.Thumbnail,
            dim = asleep,
            modifier =
                Modifier.padding(vertical = 3.dp)
                    .height(40.dp)
                    .aspectRatio(screen.width / screen.height.toFloat())
                    .clip(SquircleShape(ZetaCorner.Micro)),
        )
        Spacer(Modifier.width(10.dp))
        ChatStripStatusLines(
            tone = if (asleep) StatusTone.Neutral else StatusTone.Running,
            status = if (asleep) Strings.chatAgentDisplayAsleep() else Strings.chatAgentDisplay(),
            detail = AnnotatedString(phone.agentDisplayApp ?: Strings.chatNoAppOpen()),
            modifier = Modifier.weight(1f),
        )
        // 两个图标键同色：颜色只给状态（前面的圆点），不给操作
        ChatStripAction(MiuixSymbolIcons.ExpandMore1, Strings.chatMoveToMain()) {
            phone.moveToMainByUser()
        }
        ChatStripAction(MiuixSymbolIcons.Close1, Strings.chatCloseAgentDisplay()) {
            phone.closeAgentDisplayByUser()
        }
    }
}

/**
 * 全屏查看后台屏幕的实时画面（只能看）。开着时后台屏幕保持醒着（在休眠就唤醒，关掉后睡回去）。后台屏幕没了自动关闭。 是一个全屏的黑底窗口，像看图那样，不随深浅色变；Miuix
 * 没有这种全屏查看器，窗口照旧用 Compose 的 Dialog。
 */
@Composable
internal fun AgentDisplayViewer(phone: PhoneTools, onDismiss: () -> Unit) {
    val screen = phone.agentDisplay
    LaunchedEffect(screen) { if (screen == null) onDismiss() }
    if (screen == null) return
    val primary = MiuixTheme.colorScheme.primary
    val dark = remember(primary) { darkColorScheme(primary = primary) }
    Dialog(
        onDismissRequest = onDismiss,
        properties =
            DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        ImmersiveWindow()
        var entered by remember { mutableStateOf(false) }
        LaunchedEffect(Unit) { entered = true }
        MiuixTheme(colors = dark) {
            val pageBackdrop = rememberPageBackdrop()
            AnimatedVisibility(visible = entered, enter = fadeIn(tween(180))) {
                Box(Modifier.fillMaxSize().background(Color.Black)) {
                    Column(
                        modifier =
                            Modifier.fillMaxSize()
                                .pageBlurSource(pageBackdrop)
                                .windowInsetsPadding(
                                    barSafeInsets()
                                        .only(
                                            WindowInsetsSides.Top +
                                                WindowInsetsSides.Bottom +
                                                WindowInsetsSides.Horizontal,
                                        ),
                                )
                                .padding(top = PageTopBarTotalHeight)
                                .padding(horizontal = 16.dp, vertical = 8.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Box(
                            Modifier.weight(1f).fillMaxWidth().padding(vertical = 12.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            LiveScreen(
                                screen = screen,
                                rate = FrameRate.Live,
                                keepAwake = true,
                                modifier =
                                    Modifier.aspectRatio(screen.width / screen.height.toFloat())
                                        .clip(SquircleShape(ZetaCorner.Card))
                                        .border(
                                            0.5.dp,
                                            Color.White.copy(alpha = 0.2f),
                                            SquircleShape(ZetaCorner.Card),
                                        ),
                            )
                        }
                        ButtonBar(
                            ButtonBarAction(
                                Strings.chatCloseAgentDisplay(),
                                role = ButtonRole.Destructive,
                            ) {
                                phone.closeAgentDisplayByUser()
                                onDismiss()
                            },
                            ButtonBarAction(Strings.chatMoveToMain(), role = ButtonRole.Primary) {
                                phone.moveToMainByUser()
                                onDismiss()
                            },
                        )
                    }
                    PageBlurHost(pageBackdrop) {
                        AgentDisplayTopBar(
                            title = phone.agentDisplayApp ?: Strings.chatNoAppOpen(),
                            onDismiss = onDismiss,
                            modifier = Modifier.align(Alignment.TopCenter),
                        )
                    }
                }
            }
        }
    }
}

/** 后台屏幕全屏查看器的玻璃顶栏，毛玻璃关闭时在后面铺往画面中间淡出的压暗渐变。 */
@Composable
private fun AgentDisplayTopBar(
    title: String,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val backdrop = LocalPageBackdrop.current
    Box(
        modifier
            .fillMaxWidth()
            .then(
                if (backdrop == null) {
                    Modifier.topBarFallbackScrim(midAlpha = 0.35f, edgeAlpha = 0.7f)
                } else {
                    Modifier
                },
            ),
    ) {
        PageTopBar(
            title = title,
            isContentScrolled = true,
            backdrop = backdrop,
            band = SolidColor(Color.Transparent),
            navigationIcon = {
                IconActionButton(
                    MiuixSymbolIcons.Close1,
                    Strings.chatCloseView(),
                    onClick = onDismiss,
                )
            },
        )
    }
}

/** 后台屏幕的实时画面；在屏上的时候才登记要帧，离开就停。[keepAwake]：看的期间让它醒着。[dim]：调暗（休眠时）。 */
@Composable
private fun LiveScreen(
    screen: VirtualScreen,
    rate: FrameRate,
    modifier: Modifier = Modifier,
    keepAwake: Boolean = false,
    dim: Boolean = false,
) {
    LiveFrames(screen, rate, keepAwake)
    val frame by screen.frames.collectAsState()
    Canvas(modifier.background(Color.Black)) {
        frame?.let {
            drawFrame(it, Rect(Offset.Zero, size), alpha = if (dim) AsleepFrameAlpha else 1f)
        }
    }
}
