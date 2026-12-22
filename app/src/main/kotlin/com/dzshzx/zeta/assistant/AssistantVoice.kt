package com.dzshzx.zeta.assistant

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.AssistantGlowColors
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.pressScale
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.voice.AutoDismissTalkProblem
import com.dzshzx.zeta.ui.voice.BarShape
import com.dzshzx.zeta.ui.voice.MicFace
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.TalkBarEnter
import com.dzshzx.zeta.ui.voice.TalkBarExit
import com.dzshzx.zeta.ui.voice.TalkProblem
import com.dzshzx.zeta.ui.voice.TalkProblemContent
import com.dzshzx.zeta.ui.voice.drawHeld
import com.dzshzx.zeta.ui.voice.micFace
import com.dzshzx.zeta.ui.voice.micSemantics
import com.dzshzx.zeta.ui.voice.rememberLoudness
import com.dzshzx.zeta.ui.voice.talkGesture
import kotlin.math.PI
import kotlin.math.sin
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val Sky = AssistantGlowColors.Sky
private val Violet = AssistantGlowColors.Violet
private val Rose = AssistantGlowColors.Rose

/** 输入栏尾部的麦克风键：轻点听写，按住说话。按住时变成主色实心圆，光晕跟着音量；外层 48dp 透明热区，内层保持 38dp 视觉尺寸。 */
@Composable
internal fun TalkKey(talk: Talk) {
    val state by talk.state.collectAsStateWithLifecycle()
    val face = micFace(state.phase, talk.holding, talk.holdZone)
    val held = face == MicFace.Holding || face == MicFace.Cancelling || face == MicFace.Drafting
    val colors = MiuixTheme.colorScheme
    val grow = animateFloatAsState(if (held) 1f else 0f, ZetaMotion.spatialSnappy(), label = "hold")
    val level = rememberLoudness(state, held)
    val fill =
        when (face) {
            MicFace.Cancelling -> colors.error
            MicFace.Drafting -> colors.secondaryContainer
            else -> colors.primary
        }
    Box(
        modifier =
            Modifier.size(48.dp)
                .micSemantics(talk, state, enabled = true)
                .talkGesture(talk, LocalHapticFeedback.current),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier =
                Modifier.size(38.dp).pressScale().drawBehind {
                    drawCircle(colors.tonalFill)
                    drawHeld(fill, grow.value, level.value)
                },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector =
                    when (face) {
                        MicFace.Cancelling -> MiuixSymbolIcons.Close1
                        MicFace.Drafting -> MiuixSymbolIcons.Edit
                        else -> MiuixSymbolIcons.Mic
                    },
                contentDescription = null,
                tint =
                    when {
                        face == MicFace.Drafting -> colors.onSecondaryContainer
                        held -> colors.onPrimary
                        face == MicFace.Finishing -> colors.fieldPlaceholder
                        else -> colors.onBackground
                    },
                modifier = Modifier.size(19.dp),
            )
        }
    }
}

/** 听写时代替输入栏的一排：左边状态胶囊（声音球加实时文字，随文字变宽），右边两颗圆键，换回键盘和说完了。 */
@Composable
internal fun VoiceEntry(talk: Talk, onKeyboard: () -> Unit) {
    val state by talk.state.collectAsStateWithLifecycle()
    val finishing = state.phase == SpeechPhase.Finishing
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, top = 2.dp, bottom = 14.dp)
                .heightIn(min = 50.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.weight(1f).arriving(0), contentAlignment = Alignment.CenterStart) {
            StatusCapsule {
                VoiceOrb(state, Modifier.size(22.dp))
                Text(
                    text =
                        when {
                            state.text.isNotEmpty() -> state.text
                            finishing -> Strings.composerRecognizing()
                            else -> Strings.assistantListening()
                        },
                    style =
                        ZetaType.BodyCompact.copy(
                            fontWeight =
                                if (state.text.isEmpty()) ZetaFontWeight.Label
                                else ZetaFontWeight.Body,
                        ),
                    color = colors.onBackground,
                    maxLines = 3,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        RoundKey(
            MiuixSymbolIcons.Keyboard,
            Strings.assistantUseKeyboard(),
            modifier = Modifier.arriving(1),
            onClick = onKeyboard,
        )
        RoundKey(
            ZetaIcons.ArrowUp,
            Strings.composerFinishVoiceInput(),
            fill = colors.primary,
            ink = colors.onPrimary,
            enabled = !finishing,
            modifier = Modifier.arriving(2),
            onClick = { talk.finish(send = true) },
        )
    }
}

@Composable
private fun StatusCapsule(
    endPadding: Dp = ZetaSpacing.Lg,
    verticalPadding: Dp = ZetaSpacing.Sm,
    content: @Composable RowScope.() -> Unit,
) =
    Row(
        modifier =
            Modifier.assistantSolidSurface(shape = BarShape)
                // 在胶囊里面变宽：放外面会把圆角裁平
                .animateContentSize(ZetaMotion.spatialSnappy(IntSize.VisibilityThreshold))
                .pointerInput(Unit) { detectTapGestures {} }
                .heightIn(min = 44.dp)
                .padding(
                    start = 13.dp,
                    end = endPadding,
                    top = verticalPadding,
                    bottom = verticalPadding,
                ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
        content = content,
    )

/** 出错时输入栏上面的一颗胶囊，带淡入展开/收起动画与关闭按钮，过几秒自己收起。 */
@Composable
internal fun TalkProblemChip(problem: TalkProblem?, talk: Talk) {
    AutoDismissTalkProblem(problem, talk)
    val shown = rememberRetained(problem)
    val colors = MiuixTheme.colorScheme
    AnimatedVisibility(
        visible = problem != null,
        enter = TalkBarEnter,
        exit = TalkBarExit,
    ) {
        Box(
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, bottom = ZetaSpacing.Sm),
        ) {
            shown?.let { item ->
                StatusCapsule(endPadding = 6.dp, verticalPadding = 6.dp) {
                    TalkProblemContent(
                        problem = item,
                        talk = talk,
                        textColor = colors.onBackground,
                        closeTint = colors.onSurfaceVariantSummary,
                        fillText = false,
                    )
                }
            }
        }
    }
}

/** 依次浮出来：第 [order] 个晚一点。 */
@Composable
private fun Modifier.arriving(order: Int): Modifier {
    val p = remember { Animatable(0f) }
    LaunchedEffect(Unit) {
        p.animateTo(1f, tween(220, delayMillis = 50 * order, easing = ZetaMotion.EmphasizedEasing))
    }
    return graphicsLayer {
        alpha = p.value
        val s = 0.86f + 0.14f * p.value
        scaleX = s
        scaleY = s
    }
}

@Composable
private fun RoundKey(
    icon: ImageVector,
    description: String,
    modifier: Modifier = Modifier,
    fill: Color = MiuixTheme.colorScheme.surfaceContainer,
    ink: Color = MiuixTheme.colorScheme.onBackground,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val haptics = LocalHapticFeedback.current
    Box(
        modifier =
            modifier
                .pressScale()
                .size(44.dp)
                .assistantSolidSurface { fill }
                .clickable(enabled = enabled, role = Role.Button) {
                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    onClick()
                }
                .semantics { contentDescription = description },
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = if (enabled) ink else ink.copy(alpha = ZetaAlpha.Disabled),
            modifier = Modifier.size(20.dp),
        )
    }
}

/** 声音球：一颗渐变小球，外面一圈光晕，跟着音量胀缩。渐变 Brush 按尺寸缓存，避免每帧分配。 */
@Composable
private fun VoiceOrb(state: SpeechState, modifier: Modifier) {
    val level = rememberLoudness(state, shown = true)
    Spacer(
        modifier.drawWithCache {
            val r = size.minDimension / 2f
            val cx = size.width / 2f
            val cy = size.height / 2f
            val coreBrush =
                Brush.linearGradient(
                    listOf(Sky, Violet, Rose),
                    start = Offset(cx - r, cy - r),
                    end = Offset(cx + r, cy + r),
                )
            onDrawBehind {
                val v = level.value
                drawCircle(Violet.copy(alpha = 0.18f + 0.2f * v), r * (0.8f + 0.35f * v))
                drawCircle(coreBrush, r * (0.6f + 0.16f * v))
            }
        },
    )
}

/**
 * 说话时屏幕底边的声波：三层半透明的波叠着往前走，音量越大波越高。只在录音且可见时逐帧推进； 关闭动画（`MotionDurationScale <=
 * 0f`）时熔断帧循环画静态波形，[Brush] 与 [Path] 在 `drawWithCache` 内复用。
 */
@Composable
internal fun VoiceWave(
    talk: Talk,
    modifier: Modifier = Modifier,
    onPhaseChange: ((Float) -> Unit)? = null,
) {
    val state by talk.state.collectAsStateWithLifecycle()
    val on = state.phase == SpeechPhase.Listening || state.phase == SpeechPhase.Starting
    val shown =
        animateFloatAsState(
            if (on) 1f else 0f,
            ZetaMotion.EffectsStandard,
            label = "wave",
        )
    val level = rememberLoudness(state, shown = on)
    val seconds = remember { mutableFloatStateOf(0f) }
    val latestOnPhaseChange by rememberUpdatedState(onPhaseChange)
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(on, lifecycle) {
        if (!on) return@LaunchedEffect
        val motionScale = currentCoroutineContext()[MotionDurationScale]
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            snapshotFlow { motionScale?.scaleFactor ?: 1f }
                .distinctUntilChanged()
                .collectLatest { scale ->
                    if (!scale.isFinite() || scale <= 0f) return@collectLatest
                    val safeScale = scale.coerceAtLeast(0.05f)
                    var last = withFrameNanos { it }
                    while (true) withFrameNanos { now ->
                        val dt = ((now - last).coerceAtLeast(0L) / 1e9f).coerceAtMost(0.1f)
                        val next = seconds.floatValue + dt / safeScale
                        if (next.isFinite()) {
                            seconds.floatValue = next
                            latestOnPhaseChange?.invoke(next)
                        }
                        last = now
                    }
                }
        }
    }
    Spacer(
        modifier.fillMaxWidth().height(84.dp).drawWithCache {
            val path = Path()
            val brushes = WaveLayers.map { layer ->
                val maxCrest = size.height * 0.66f * layer.reach
                Brush.verticalGradient(
                    0f to layer.color.copy(alpha = 0.55f),
                    1f to layer.color.copy(alpha = 0.08f),
                    startY = (size.height - maxCrest).coerceAtLeast(0f),
                    endY = size.height,
                )
            }
            onDrawBehind {
                val alpha = shown.value
                if (alpha <= 0.005f) return@onDrawBehind
                val phase = seconds.floatValue
                val v = level.value
                WaveLayers.forEachIndexed { index, layer ->
                    val crest = size.height * (0.16f + 0.5f * v) * layer.reach * alpha
                    path.rewind()
                    path.moveTo(0f, size.height)
                    for (i in 0..WaveSteps) {
                        val x = i / WaveSteps.toFloat()
                        // 两头收低，中间最高
                        val swell = sin(PI.toFloat() * x)
                        val ripple =
                            0.62f +
                                0.38f *
                                    sin(2 * PI.toFloat() * (layer.turns * x - layer.speed * phase))
                        path.lineTo(
                            x * size.width,
                            size.height - crest * (0.3f + 0.7f * swell * ripple),
                        )
                    }
                    path.lineTo(size.width, size.height)
                    path.close()
                    drawPath(path = path, brush = brushes[index], alpha = alpha)
                }
            }
        },
    )
}

private class WaveLayer(val color: Color, val reach: Float, val turns: Float, val speed: Float)

private val WaveLayers =
    listOf(
        WaveLayer(Sky, 1f, 1.3f, 0.42f),
        WaveLayer(Violet, 0.82f, 1.9f, -0.35f),
        WaveLayer(Rose, 0.62f, 2.4f, 0.6f),
    )

private const val WaveSteps = 48
