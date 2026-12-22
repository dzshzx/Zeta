package com.dzshzx.zeta.ui.voice

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.LocalBarButtonTouchExpansion
import com.dzshzx.zeta.ui.chat.TransparentTouchTarget
import com.dzshzx.zeta.ui.components.miuix.ComposerActionCircle
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import kotlin.math.sqrt
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 麦克风键现在的样子。 */
internal enum class MicFace {
    Idle,

    /** 听写中，点一下说完。 */
    Dictating,

    /** 按住说话中。 */
    Holding,

    /** 按住时左滑取消，松手丢弃。 */
    Cancelling,

    /** 按住时右滑转草稿，松手写入草稿不直发。 */
    Drafting,

    /** 等最后的文字，不能点。 */
    Finishing,
}

internal fun micFace(phase: SpeechPhase, holding: Boolean, holdZone: HoldZone): MicFace =
    when {
        phase == SpeechPhase.Idle -> MicFace.Idle
        phase == SpeechPhase.Finishing -> MicFace.Finishing
        holding && holdZone == HoldZone.LeftCancel -> MicFace.Cancelling
        holding && holdZone == HoldZone.RightDraft -> MicFace.Drafting
        holding -> MicFace.Holding
        else -> MicFace.Dictating
    }

internal fun micFace(phase: SpeechPhase, holding: Boolean, cancelling: Boolean): MicFace =
    micFace(
        phase = phase,
        holding = holding,
        holdZone = if (cancelling) HoldZone.LeftCancel else HoldZone.CenterSend,
    )

/**
 * 输入栏的麦克风键：轻点听写，按住说话松手发送（[talkGesture]）。听写时用柔和次级容器底色、图标变成对勾，把实心主色留给右下角直接发送键；按住时变成实心主色圆，外面两圈光晕跟着音量起伏，
 * 移开手指整个变红、图标变成叉。
 */
@Composable
internal fun MicButton(talk: Talk, enabled: Boolean, modifier: Modifier = Modifier) {
    val state by talk.state.collectAsStateWithLifecycle()
    val face = micFace(state.phase, talk.holding, talk.holdZone)
    val held = face == MicFace.Holding || face == MicFace.Cancelling || face == MicFace.Drafting
    val colors = MiuixTheme.colorScheme
    val grow = animateFloatAsState(if (held) 1f else 0f, spring(0.72f, 420f), label = "mic-hold")
    val wash =
        animateFloatAsState(
            if (face == MicFace.Dictating) 1f else 0f,
            tween(180, easing = FastOutSlowInEasing),
            label = "mic-dictate",
        )
    val fill =
        animateColorAsState(
            when (face) {
                MicFace.Cancelling -> colors.error
                MicFace.Drafting -> colors.secondaryContainer
                else -> colors.primary
            },
            tween(160),
            label = "mic-fill",
        )
    val dictateFill = colors.secondaryContainer
    val level = rememberLoudness(state, held)
    val tint by
        animateColorAsState(
            when (face) {
                MicFace.Holding,
                MicFace.Cancelling -> colors.onPrimary
                MicFace.Drafting,
                MicFace.Dictating -> colors.onSecondaryContainer
                MicFace.Finishing -> colors.onSurfaceVariantSummary.copy(alpha = 0.72f)
                MicFace.Idle -> if (enabled) colors.onBackground else colors.disabledOnSurface
            },
            tween(160, easing = FastOutSlowInEasing),
            label = "mic-tint",
        )
    val expansion = LocalBarButtonTouchExpansion.current
    val haptics = LocalHapticFeedback.current
    TransparentTouchTarget(
        visualSize = IconButtonSize.Medium.box,
        horizontalExpansion = expansion.horizontal,
        verticalExpansion = expansion.vertical,
        modifier = modifier,
        hitModifier =
            Modifier.micSemantics(talk, state, enabled)
                .then(
                    if (enabled) Modifier.talkGesture(talk, haptics) else Modifier,
                ),
    ) {
        Box(
            modifier =
                Modifier.size(IconButtonSize.Medium.box)
                    .graphicsLayer {
                        val s = 1f + 0.16f * grow.value
                        scaleX = s
                        scaleY = s
                    }
                    .drawBehind {
                        if (wash.value > 0f) {
                            val r = ComposerActionCircle.toPx() / 2 * (0.84f + 0.16f * wash.value)
                            drawCircle(dictateFill.copy(alpha = dictateFill.alpha * wash.value), r)
                        }
                        drawHeld(fill.value, grow.value, level.value)
                    },
            contentAlignment = Alignment.Center,
        ) {
            MicGlyph(face, tint)
        }
    }
}

/** 按住时的实心圆和外面两圈光晕；[grow] 从 0 到 1 长出来，[level] 是音量。 */
internal fun DrawScope.drawHeld(color: Color, grow: Float, level: Float) {
    if (grow <= 0.005f) return
    val r = size.minDimension / 2
    val shown = grow.coerceAtMost(1f)
    drawCircle(
        color.copy(alpha = (0.14f + 0.18f * level) * shown),
        r * (1.24f + 0.36f * level) * grow,
    )
    drawCircle(
        color.copy(alpha = (0.24f + 0.12f * level) * shown),
        r * (1.06f + 0.18f * level) * grow,
    )
    drawCircle(color.copy(alpha = shown), r * (0.76f + 0.24f * grow))
}

@Composable
private fun MicGlyph(face: MicFace, tint: Color) {
    val icon =
        when (face) {
            MicFace.Cancelling -> MiuixSymbolIcons.Close1
            MicFace.Drafting -> MiuixSymbolIcons.Edit
            MicFace.Dictating -> MiuixSymbolIcons.Ok
            MicFace.Idle,
            MicFace.Holding,
            MicFace.Finishing -> MiuixSymbolIcons.Mic
        }
    AnimatedContent(
        targetState = icon,
        transitionSpec = {
            (fadeIn(tween(130)) + scaleIn(tween(170), initialScale = 0.7f)) togetherWith
                (fadeOut(tween(90)) + scaleOut(tween(110), targetScale = 0.7f))
        },
        label = "mic-glyph",
    ) { shown ->
        Icon(
            imageVector = shown,
            contentDescription = null,
            tint = tint,
            modifier = Modifier.size(IconButtonSize.Medium.icon),
        )
    }
}

/** 音量做了平滑；开方后小声说话也看得出起伏。 */
@Composable
internal fun rememberLoudness(state: SpeechState, shown: Boolean): State<Float> =
    animateFloatAsState(
        if (shown && state.phase == SpeechPhase.Listening) sqrt(state.level.coerceIn(0f, 1f))
        else 0f,
        tween(130),
        label = "loudness",
    )

/** 读屏用户不靠按住的时长：点一下开始，再点一下说完，另有一个取消动作。 */
internal fun Modifier.micSemantics(
    talk: Talk,
    state: SpeechState,
    enabled: Boolean,
): Modifier = semantics {
    val usable = enabled && state.phase != SpeechPhase.Finishing
    role = Role.Button
    contentDescription =
        when {
            state.phase == SpeechPhase.Finishing -> Strings.composerRecognizing()
            state.active -> Strings.composerFinishVoiceInput()
            else -> Strings.composerStartVoiceInput()
        }
    if (!usable) disabled()
    onClick {
        if (usable) if (state.active) talk.finish() else talk.tap()
        usable
    }
    if (state.active)
        customActions =
            listOf(
                CustomAccessibilityAction(Strings.composerCancelVoiceInput()) {
                    talk.cancel()
                    true
                },
            )
}
