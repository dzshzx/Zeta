package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.LiveFrames
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.drawFrame
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.PageTopBarTotalHeight
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.topBarScrim
import com.dzshzx.zeta.ui.components.rememberRetainedWhile
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.theme.darkColorScheme

private val LiveScreenCardShape = RoundedCornerShape(ZetaCorner.Card)

/**
 * 全屏查看后台屏幕的实时画面（只能看）。开着时后台屏幕保持醒着（在休眠就唤醒，关掉后睡回去）。后台屏幕没了自动关闭。 是一个全屏的黑底窗口，像看图那样，不随深浅色变；Miuix
 * 没有这种全屏查看器，窗口照旧用 Compose 的 Dialog。
 */
@Composable
internal fun AgentDisplayViewer(show: Boolean, phone: PhoneTools, onDismiss: () -> Unit) {
    val screen = phone.agentDisplay
    val targetVisible = show && screen != null
    val transition = remember { MutableTransitionState(false) }
    transition.targetState = targetVisible
    val activeScreen =
        rememberRetainedWhile(screen, keepWhenNull = transition.isVisibleOrTransitioning)
    val activeTitle =
        rememberRetainedWhile(
            phone.agentDisplayApp,
            keepWhenNull = !targetVisible && transition.isVisibleOrTransitioning,
        )
    val latestOnDismiss by rememberUpdatedState(onDismiss)
    val latestTargetVisible by rememberUpdatedState(targetVisible)
    val dismissIfVisible = {
        if (latestTargetVisible) latestOnDismiss()
    }
    LaunchedEffect(show, screen) {
        if (show && screen == null) latestOnDismiss()
    }
    if (!transition.isVisibleOrTransitioning) return
    activeScreen ?: return
    DisposableEffect(phone) {
        ZetaRuntime.ifCreated()?.platform?.setViewingVirtualDisplay(phone, true)
        onDispose { ZetaRuntime.ifCreated()?.platform?.setViewingVirtualDisplay(phone, false) }
    }
    val primary = MiuixTheme.colorScheme.primary
    val dark = remember(primary) { darkColorScheme(primary = primary) }
    val leaving = !targetVisible
    Dialog(
        onDismissRequest = dismissIfVisible,
        properties =
            DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        ImmersiveWindow()
        MiuixTheme(colors = dark) {
            AnimatedVisibility(
                visibleState = transition,
                enter = fadeIn(ZetaMotion.EffectsStandard),
                exit = fadeOut(ZetaMotion.EffectsFast),
            ) {
                Box(
                    Modifier.fillMaxSize().pointerInput(leaving) {
                        if (leaving) swallowAll()
                    },
                ) {
                    Column(
                        modifier =
                            Modifier.fillMaxSize()
                                .background(Color.Black)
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
                                screen = activeScreen,
                                rate = FrameRate.Live,
                                keepAwake = targetVisible,
                                modifier =
                                    Modifier.aspectRatio(
                                            activeScreen.width / activeScreen.height.toFloat(),
                                        )
                                        .clip(LiveScreenCardShape)
                                        .border(
                                            ZetaStroke.Hairline,
                                            Color.White.copy(alpha = 0.2f),
                                            LiveScreenCardShape,
                                        ),
                            )
                        }
                        ButtonBar(
                            ButtonBarAction(
                                Strings.chatCloseAgentDisplay(),
                                role = ButtonRole.Destructive,
                            ) {
                                if (!latestTargetVisible) return@ButtonBarAction
                                phone.closeAgentDisplayByUser()
                                latestOnDismiss()
                            },
                            ButtonBarAction(Strings.chatMoveToMain(), role = ButtonRole.Primary) {
                                if (!latestTargetVisible) return@ButtonBarAction
                                phone.handoffToMainByUser()
                                latestOnDismiss()
                            },
                        )
                    }
                    AgentDisplayTopBar(
                        title = activeTitle ?: Strings.chatNoAppOpen(),
                        onDismiss = dismissIfVisible,
                        modifier = Modifier.align(Alignment.TopCenter),
                    )
                }
            }
        }
    }
}

@Composable
private fun AgentDisplayTopBar(
    title: String,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    PageTopBar(
        title = title,
        isContentScrolled = true,
        modifier = modifier.fillMaxWidth().topBarScrim(midAlpha = 0.35f, edgeAlpha = 0.7f),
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

/** 后台屏幕的实时画面；在屏上的时候才登记要帧，离开就停；帧读取推迟至 Canvas 绘制阶段避免 30–60fps 重组。[keepAwake]：看的期间让它醒着。 */
@Composable
internal fun LiveScreen(
    screen: VirtualScreen,
    rate: FrameRate,
    modifier: Modifier = Modifier,
    keepAwake: Boolean = false,
) {
    LiveFrames(screen, rate, keepAwake)
    val frame = screen.frames.collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)
    Canvas(modifier.background(Color.Black)) {
        frame.value?.let { drawFrame(it, Rect(Offset.Zero, size)) }
    }
}

private suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}
