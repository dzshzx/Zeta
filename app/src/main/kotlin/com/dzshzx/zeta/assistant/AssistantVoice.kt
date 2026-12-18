package com.dzshzx.zeta.assistant

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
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
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.clearGlassShape
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.voice.BarAction
import com.dzshzx.zeta.ui.voice.CloseKey
import com.dzshzx.zeta.ui.voice.Dot
import com.dzshzx.zeta.ui.voice.MicFace
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.TalkProblem
import com.dzshzx.zeta.ui.voice.drawHeld
import com.dzshzx.zeta.ui.voice.micFace
import com.dzshzx.zeta.ui.voice.micSemantics
import com.dzshzx.zeta.ui.voice.openVoiceSettings
import com.dzshzx.zeta.ui.voice.rememberLoudness
import com.dzshzx.zeta.ui.voice.talkGesture
import kotlin.math.PI
import kotlin.math.sin
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val Sky = Color(0xFF60A5FA)
private val Violet = Color(0xFFA78BFA)
private val Rose = Color(0xFFF472B6)

/** 输入栏尾部的麦克风键：轻点听写，按住说话。按住时变成主色实心圆，光晕跟着音量。 */
@Composable
internal fun TalkKey(talk: Talk, palette: AssistantPalette) {
    val state by talk.state.collectAsStateWithLifecycle()
    val face = micFace(state.phase, talk.holding, talk.cancelling)
    val held = face == MicFace.Holding || face == MicFace.Cancelling
    val colors = MiuixTheme.colorScheme
    val grow = animateFloatAsState(if (held) 1f else 0f, spring(0.72f, 420f), label = "hold")
    val level = rememberLoudness(state, held)
    val fill = if (face == MicFace.Cancelling) colors.error else colors.primary
    Box(
        modifier =
            Modifier.pressScale()
                .size(38.dp)
                .micSemantics(talk, state, enabled = true)
                .talkGesture(talk, LocalHapticFeedback.current)
                .drawBehind {
                    drawCircle(palette.control)
                    drawHeld(fill, grow.value, level.value)
                },
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector =
                if (face == MicFace.Cancelling) MiuixSymbolIcons.Close1 else MiuixSymbolIcons.Mic,
            contentDescription = null,
            tint =
                when {
                    held -> colors.onPrimary
                    face == MicFace.Finishing -> palette.faint
                    else -> palette.text
                },
            modifier = Modifier.size(19.dp),
        )
    }
}

/** 听写时代替输入栏的一排：左边状态胶囊（声音球加实时文字，随文字变宽），右边两颗圆键，换回键盘和说完了。 */
@Composable
internal fun VoiceEntry(talk: Talk, palette: AssistantPalette, onKeyboard: () -> Unit) {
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
            StatusCapsule(palette) {
                VoiceOrb(state, Modifier.size(22.dp))
                Text(
                    text =
                        when {
                            state.text.isNotEmpty() -> state.text
                            finishing -> Strings.composerRecognizing()
                            else -> Strings.assistantListening()
                        },
                    fontSize = 14.5.sp,
                    lineHeight = 20.sp,
                    fontWeight =
                        if (state.text.isEmpty()) ZetaFontWeight.Label else ZetaFontWeight.Body,
                    color = palette.text,
                    maxLines = 3,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        RoundKey(
            ZetaIcons.Keyboard,
            Strings.assistantUseKeyboard(),
            palette,
            modifier = Modifier.arriving(1),
            onClick = onKeyboard,
        )
        RoundKey(
            ZetaIcons.ArrowUp,
            Strings.composerFinishVoiceInput(),
            palette,
            fill = colors.primary,
            ink = colors.onPrimary,
            enabled = !finishing,
            modifier = Modifier.arriving(2),
            onClick = { talk.finish(send = true) },
        )
    }
}

private val StatusCapsuleShape = clearGlassShape(19.dp)

@Composable
private fun StatusCapsule(
    palette: AssistantPalette,
    endPadding: Dp = 16.dp,
    verticalPadding: Dp = 8.dp,
    content: @Composable RowScope.() -> Unit,
) =
    Row(
        modifier =
            Modifier.floating(palette, Lift.Chip, shape = StatusCapsuleShape)
                // 在胶囊里面变宽：放外面会把圆角裁平
                .animateContentSize(spring(0.92f, 480f))
                .pointerInput(Unit) { detectTapGestures {} }
                .heightIn(min = 44.dp)
                .padding(
                    start = 13.dp,
                    end = endPadding,
                    top = verticalPadding,
                    bottom = verticalPadding,
                ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        content = content,
    )

/** 出错时输入栏上面的一颗胶囊，带淡入展开/收起动画与关闭按钮，过几秒自己收起。 */
@Composable
internal fun TalkProblemChip(problem: TalkProblem?, talk: Talk, palette: AssistantPalette) {
    val context = LocalContext.current
    LaunchedEffect(problem) {
        if (problem == null) return@LaunchedEffect
        delay(8_000)
        talk.dismissProblem()
    }
    val shown = rememberRetained(problem)
    AnimatedVisibility(
        visible = problem != null,
        enter =
            fadeIn(tween(170)) +
                expandVertically(spring(0.85f, 460f), expandFrom = Alignment.Bottom),
        exit =
            fadeOut(tween(110)) +
                shrinkVertically(spring(0.9f, 520f), shrinkTowards = Alignment.Bottom),
    ) {
        Box(
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, bottom = 8.dp),
        ) {
            shown?.let { item ->
                StatusCapsule(palette, endPadding = 6.dp, verticalPadding = 6.dp) {
                    Dot(MiuixTheme.colorScheme.error)
                    Text(
                        text = item.message,
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
                        color = palette.text,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier =
                            Modifier.weight(1f, fill = false).semantics {
                                liveRegion = LiveRegionMode.Polite
                            },
                    )
                    if (item.configure) {
                        BarAction(Strings.voiceOpenSettings(), primary = true) {
                            talk.dismissProblem()
                            openVoiceSettings(context)
                        }
                    }
                    CloseKey(
                        description = Strings.commonClose(),
                        onClick = talk::dismissProblem,
                        tint = palette.secondary,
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
        p.animateTo(1f, tween(220, delayMillis = 50 * order, easing = EmphasizedEasing))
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
    palette: AssistantPalette,
    modifier: Modifier = Modifier,
    fill: Color = palette.capsule,
    ink: Color = palette.text,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val haptics = LocalHapticFeedback.current
    Box(
        modifier =
            modifier
                .pressScale()
                .size(44.dp)
                .floating(palette, Lift.Chip) { fill }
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
            tint = if (enabled) ink else ink.copy(alpha = 0.42f),
            modifier = Modifier.size(20.dp),
        )
    }
}

/** 声音球：一颗渐变小球，外面一圈光晕，跟着音量胀缩。 */
@Composable
private fun VoiceOrb(state: SpeechState, modifier: Modifier) {
    val level = rememberLoudness(state, shown = true)
    Canvas(modifier) {
        val r = size.minDimension / 2
        val v = level.value
        drawCircle(Violet.copy(alpha = 0.18f + 0.2f * v), r * (0.8f + 0.35f * v))
        drawCircle(
            Brush.linearGradient(
                listOf(Sky, Violet, Rose),
                start = Offset(center.x - r, center.y - r),
                end = Offset(center.x + r, center.y + r),
            ),
            r * (0.6f + 0.16f * v),
        )
    }
}

/** 说话时屏幕底边的声波：三层半透明的波叠着往前走，音量越大波越高。只在录音时逐帧画，停下后淡出就不再占帧。 */
@Composable
internal fun VoiceWave(talk: Talk, modifier: Modifier = Modifier) {
    val state by talk.state.collectAsStateWithLifecycle()
    val on = state.phase == SpeechPhase.Listening || state.phase == SpeechPhase.Starting
    val shown =
        animateFloatAsState(
            if (on) 1f else 0f,
            tween(if (on) 220 else 280, easing = FastOutSlowInEasing),
            label = "wave",
        )
    val level = rememberLoudness(state, shown = on)
    var seconds by remember { mutableFloatStateOf(0f) }
    LaunchedEffect(on) {
        if (!on) return@LaunchedEffect
        var last = withFrameNanos { it }
        while (true) withFrameNanos { now ->
            seconds += (now - last) / 1e9f
            last = now
        }
    }
    val path = remember { Path() }
    Canvas(modifier.fillMaxWidth().height(84.dp)) {
        val alpha = shown.value
        if (alpha <= 0.005f) return@Canvas
        WaveLayers.forEach { layer ->
            val crest = size.height * (0.16f + 0.5f * level.value) * layer.reach * alpha
            path.rewind()
            path.moveTo(0f, size.height)
            for (i in 0..WaveSteps) {
                val x = i / WaveSteps.toFloat()
                // 两头收低，中间最高
                val swell = sin(PI.toFloat() * x)
                val ripple =
                    0.62f +
                        0.38f * sin(2 * PI.toFloat() * (layer.turns * x - layer.speed * seconds))
                path.lineTo(x * size.width, size.height - crest * (0.3f + 0.7f * swell * ripple))
            }
            path.lineTo(size.width, size.height)
            path.close()
            drawPath(
                path,
                Brush.verticalGradient(
                    0f to layer.color.copy(alpha = 0.55f * alpha),
                    1f to layer.color.copy(alpha = 0.08f * alpha),
                    startY = size.height - crest,
                    endY = size.height,
                ),
            )
        }
    }
}

private class WaveLayer(val color: Color, val reach: Float, val turns: Float, val speed: Float)

private val WaveLayers =
    listOf(
        WaveLayer(Sky, 1f, 1.3f, 0.42f),
        WaveLayer(Violet, 0.82f, 1.9f, -0.35f),
        WaveLayer(Rose, 0.62f, 2.4f, 0.6f),
    )

private const val WaveSteps = 48
