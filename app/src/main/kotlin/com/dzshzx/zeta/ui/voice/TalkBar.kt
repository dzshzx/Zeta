package com.dzshzx.zeta.ui.voice

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.voice.SpeechConfig
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.miuix.transparentTouchHeight
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import com.dzshzx.zeta.ui.components.rememberRetained
import kotlin.math.PI
import kotlin.math.sin
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal val BarCorner = ZetaCorner.Surface
internal val BarShape = RoundedCornerShape(BarCorner)

private val TalkBarSizeSpec = ZetaMotion.spatialSnappy(IntSize.VisibilityThreshold)
private val TalkBarSlideSpec = ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)

internal val TalkBarEnter =
    fadeIn(ZetaMotion.EffectsFast) +
        expandVertically(TalkBarSizeSpec, expandFrom = Alignment.Bottom)

internal val TalkBarExit =
    fadeOut(ZetaMotion.EffectsFast) +
        shrinkVertically(TalkBarSizeSpec, shrinkTowards = Alignment.Bottom)

@Composable
internal fun AutoDismissTalkProblem(problem: TalkProblem?, talk: Talk) {
    LaunchedEffect(problem, talk) {
        if (problem == null) return@LaunchedEffect
        delay(ProblemMillis)
        talk.dismissProblem()
    }
}

/** 状态条此刻说的话。听写和按住说话时，识别出的字一来就换成字。 */
internal data class TalkLine(val text: String, val tone: Tone) {
    enum class Tone {
        Plain,
        Lead,
        Cancel,
    }
}

internal fun talkLine(
    state: SpeechState,
    holding: Boolean,
    holdZone: HoldZone,
    locked: Boolean = false,
): TalkLine {
    val finishing = state.phase == SpeechPhase.Finishing
    return when {
        holding && holdZone == HoldZone.LeftCancel && !finishing ->
            TalkLine(Strings.composerTalkReleaseCancel(), TalkLine.Tone.Cancel)
        holding && holdZone == HoldZone.RightDraft && !finishing ->
            TalkLine(Strings.composerTalkReleaseDraft(), TalkLine.Tone.Lead)
        state.text.isNotEmpty() -> TalkLine(state.text, TalkLine.Tone.Plain)
        finishing -> TalkLine(Strings.composerRecognizing(), TalkLine.Tone.Plain)
        holding -> TalkLine(Strings.composerTalkReleaseSend(), TalkLine.Tone.Lead)
        locked -> TalkLine(Strings.composerTalkLocked(), TalkLine.Tone.Lead)
        else -> TalkLine(Strings.composerListening(), TalkLine.Tone.Plain)
    }
}

internal fun talkLine(state: SpeechState, holding: Boolean, cancelling: Boolean): TalkLine =
    talkLine(
        state = state,
        holding = holding,
        holdZone = if (cancelling) HoldZone.LeftCancel else HoldZone.CenterSend,
        locked = false,
    )

/** 输入栏上面的语音状态条：左边音量条，中间是提示或正在识别出的字（只留最新的一截），听写时右边是取消和完成；出错时换成一个红点加原因， 能去设置的给入口，过几秒自己收起。 */
@Composable
internal fun TalkBar(talk: Talk, modifier: Modifier = Modifier) {
    val state by talk.state.collectAsStateWithLifecycle()
    val problem = talk.problem
    AutoDismissTalkProblem(problem, talk)
    AnimatedVisibility(
        visible = state.active || problem != null,
        enter = TalkBarEnter,
        exit = TalkBarExit,
    ) {
        // 收起的动画里照着收起前的样子画
        val active = rememberRetained(state.takeIf { it.active })
        val shownProblem = rememberRetained(problem)
        Box(modifier) {
            if (problem != null || active == null) {
                shownProblem?.let { ProblemRow(it, talk) }
            } else {
                ActiveRow(active, talk)
            }
        }
    }
}

private const val ProblemMillis = 8_000L

@Composable
private fun BarRow(edge: Color, end: Boolean, content: @Composable RowScope.() -> Unit) {
    val shownEdge by animateColorAsState(edge, ZetaMotion.effectsStandard(), label = "talk-edge")
    Box {
        Box(Modifier.matchParentSize().chatPanelSurface(cornerRadius = BarCorner))
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .border(0.75.dp, shownEdge, BarShape)
                    .heightIn(min = 40.dp)
                    .padding(
                        start = 14.dp,
                        end = if (end) 6.dp else 14.dp,
                        top = 5.dp,
                        bottom = 5.dp,
                    ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            content()
        }
    }
}

@Composable
private fun ActiveRow(state: SpeechState, talk: Talk) {
    val colors = MiuixTheme.colorScheme
    val zone = talk.holdZone
    val locked = talk.locked
    val line = talkLine(state, talk.holding, zone, locked)
    val cancelling = line.tone == TalkLine.Tone.Cancel
    val drafting =
        talk.holding && zone == HoldZone.RightDraft && state.phase != SpeechPhase.Finishing
    val finishing = state.phase == SpeechPhase.Finishing
    val edge =
        when {
            cancelling -> colors.error.copy(alpha = 0.48f)
            drafting -> colors.primary.copy(alpha = 0.28f)
            talk.holding || locked -> colors.primary.copy(alpha = 0.36f)
            else -> Color.Transparent
        }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (talk.holding && !finishing) {
            HoldZoneFanRow(activeZone = zone)
        }
        BarRow(edge, end = !talk.holding || finishing) {
            when {
                cancelling -> Dot(colors.error)
                locked && !finishing ->
                    Icon(
                        imageVector = MiuixSymbolIcons.Lock,
                        contentDescription = null,
                        tint = colors.primary,
                        modifier = Modifier.size(16.dp),
                    )
                else -> LevelBars(state)
            }
            AnimatedContent(
                // 字一个个来时不做过场，只在换一种话时过场
                targetState = line,
                contentKey = { it.tone to (it.text == state.text) },
                transitionSpec = {
                    (fadeIn(ZetaMotion.EffectsFast) +
                        slideInVertically(TalkBarSlideSpec) { it / 4 }) togetherWith
                        (fadeOut(ZetaMotion.EffectsFast) +
                            slideOutVertically(TalkBarSlideSpec) { -it / 4 })
                },
                modifier = Modifier.weight(1f),
                label = "talk-line",
            ) { shown ->
                BarText(
                    shown.text,
                    color =
                        when (shown.tone) {
                            TalkLine.Tone.Cancel -> colors.error
                            TalkLine.Tone.Lead -> colors.primary
                            TalkLine.Tone.Plain -> colors.onSurfaceVariantSummary
                        },
                    strong = shown.tone != TalkLine.Tone.Plain,
                )
            }
            when {
                finishing -> CloseKey(Strings.composerCancelVoiceInput(), talk::cancel)
                !talk.holding && locked -> {
                    BarAction(Strings.commonCancel(), primary = false, onClick = talk::cancel)
                    BarAction(
                        Strings.composerTalkZoneDraft(),
                        primary = false,
                        onClick = talk::finishDraft,
                    )
                    BarAction(Strings.composerSend(), primary = true) { talk.finish(send = true) }
                }
                !talk.holding -> {
                    BarAction(Strings.commonCancel(), primary = false, onClick = talk::cancel)
                    BarAction(Strings.commonDone(), primary = true) { talk.finish() }
                }
            }
        }
    }
}

@Composable
private fun HoldZoneFanRow(activeZone: HoldZone) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        HoldZoneCueChip(
            label = "← ${Strings.commonCancel()}",
            active = activeZone == HoldZone.LeftCancel,
            destructive = true,
        )
        HoldZoneCueChip(
            label = "↑ ${Strings.composerTalkZoneLock()}",
            active = activeZone == HoldZone.UpLock,
            destructive = false,
        )
        HoldZoneCueChip(
            label = "→ ${Strings.composerTalkZoneDraft()}",
            active = activeZone == HoldZone.RightDraft,
            destructive = false,
        )
    }
}

@Composable
private fun HoldZoneCueChip(label: String, active: Boolean, destructive: Boolean) {
    val colors = MiuixTheme.colorScheme
    val scale =
        animateFloatAsState(
            targetValue = if (active) 1.08f else 1f,
            animationSpec = ZetaMotion.spatialSnappy(),
            label = "zone-cue-scale",
        )
    val bg =
        animateColorAsState(
            targetValue =
                when {
                    active && destructive -> colors.error
                    active -> colors.primary
                    else -> colors.surfaceContainer
                },
            animationSpec = ZetaMotion.effectsFast(),
            label = "zone-cue-bg",
        )
    val ink by
        animateColorAsState(
            targetValue =
                when {
                    active -> colors.onPrimary
                    else -> colors.onSurfaceVariantSummary
                },
            animationSpec = ZetaMotion.effectsFast(),
            label = "zone-cue-ink",
        )
    Box(
        modifier =
            Modifier.graphicsLayer {
                    scaleX = scale.value
                    scaleY = scale.value
                }
                .clip(CircleShape)
                .drawBehind { drawRect(bg.value) }
                .border(
                    ZetaStroke.Hairline,
                    if (active) Color.Transparent else colors.outline,
                    CircleShape,
                )
                .padding(horizontal = 10.dp, vertical = 4.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = ink,
            fontSize = 12.sp,
            lineHeight = 16.sp,
            fontWeight = if (active) ZetaFontWeight.Action else ZetaFontWeight.Body,
            maxLines = 1,
        )
    }
}

@Composable
internal fun RowScope.TalkProblemContent(
    problem: TalkProblem,
    talk: Talk,
    textColor: Color,
    closeTint: Color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    fillText: Boolean = true,
) {
    val context = LocalContext.current
    Dot(MiuixTheme.colorScheme.error)
    BarText(
        problem.message,
        color = textColor,
        maxLines = 2,
        modifier =
            Modifier.weight(1f, fill = fillText).semantics { liveRegion = LiveRegionMode.Polite },
    )
    if (problem.configure) {
        BarAction(Strings.voiceOpenSettings(), primary = true) {
            talk.dismissProblem()
            openVoiceSettings(context)
        }
    }
    CloseKey(Strings.commonClose(), talk::dismissProblem, tint = closeTint)
}

@Composable
private fun ProblemRow(problem: TalkProblem, talk: Talk) {
    BarRow(Color.Transparent, end = true) {
        TalkProblemContent(
            problem = problem,
            talk = talk,
            textColor = MiuixTheme.colorScheme.onBackground,
        )
    }
}

@Composable
internal fun CloseKey(
    description: String,
    onClick: () -> Unit,
    tint: Color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
) =
    FlatIconButton(
        MiuixSymbolIcons.Close1,
        description,
        size = IconButtonSize.Small,
        tint = tint,
        onClick = onClick,
    )

@Composable
private fun BarText(
    text: String,
    color: Color,
    modifier: Modifier = Modifier,
    strong: Boolean = false,
    maxLines: Int = 1,
) =
    Text(
        text = text,
        color = color,
        fontSize = 13.sp,
        lineHeight = 18.sp,
        fontWeight = if (strong) ZetaFontWeight.Label else ZetaFontWeight.Body,
        maxLines = maxLines,
        overflow = if (maxLines == 1) TextOverflow.StartEllipsis else TextOverflow.Ellipsis,
        modifier = modifier,
    )

@Composable
internal fun Dot(color: Color) = Box(Modifier.size(6.5.dp).background(color, CircleShape))

/** 状态条上的小胶囊按钮，[primary] 用主色淡底；视觉高保持 30dp，外层经透明热区扩展至 >= 48dp。 */
@Composable
internal fun BarAction(text: String, primary: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val ink = if (primary) colors.primary else colors.onSurfaceVariantSummary
    val interactionSource = remember { MutableInteractionSource() }
    Box(
        modifier =
            Modifier.transparentTouchHeight(IconButtonSize.Small.box)
                .clickable(
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                ),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier =
                Modifier.heightIn(min = IconButtonSize.Small.box)
                    .widthIn(min = 48.dp)
                    .clip(CircleShape)
                    .background(
                        if (primary) ink.copy(alpha = if (colors.isDark) 0.22f else 0.12f)
                        else colors.onBackground.copy(alpha = 0.06f),
                    )
                    .indication(interactionSource, LocalIndication.current)
                    .padding(horizontal = 11.dp, vertical = 5.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = text,
                color = ink,
                fontSize = 12.sp,
                lineHeight = 16.sp,
                fontWeight = ZetaFontWeight.Action,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/** 五根竖条跟着音量起伏，中间高两边低；没声音时收成五个点。 */
@Composable
internal fun LevelBars(state: SpeechState, color: Color = MiuixTheme.colorScheme.primary) {
    val level = rememberLoudness(state, shown = true)
    val clock = rememberIndicatorClock(IndicatorPace.Fast)
    Canvas(Modifier.size(width = 22.dp, height = 16.dp)) {
        val bar = 2.5.dp.toPx()
        val gap = (size.width - bar * BarPeaks.size) / (BarPeaks.size - 1)
        val seconds = clock.value % 10_000 / 1000f
        BarPeaks.forEachIndexed { i, peak ->
            // 各根错开一点相位，音量不变时也不显得僵
            val sway = 0.82f + 0.18f * sin(2 * PI.toFloat() * (1.7f * seconds + i * 0.37f))
            val h = bar + (size.height - bar) * (level.value * peak * sway).coerceIn(0f, 1f)
            drawRoundRect(
                color = color,
                topLeft = Offset(i * (bar + gap), (size.height - h) / 2),
                size = Size(bar, h),
                cornerRadius = CornerRadius(bar / 2),
            )
        }
    }
}

private val BarPeaks = floatArrayOf(0.5f, 0.8f, 1f, 0.75f, 0.55f)

/** 设置页里试一试的一行：点一下开始，再点一下说完，识别出的字或出错的原因显示在下面。用的是 [config] 给的设置，不必先保存。 */
@Composable
internal fun TestTalkRow(config: () -> SpeechConfig, enabled: Boolean) {
    var heard by remember { mutableStateOf("") }
    val talk =
        rememberTalk(config = config)
            ?: return ActionRow(
                title = Strings.voiceTestStart(),
                summary = Strings.voiceNoRecognizer(),
                enabled = false,
                onClick = {},
            )
    SideEffect { talk.onText = { text, _ -> heard = text } }
    val state by talk.state.collectAsStateWithLifecycle()
    ActionRow(
        title = if (state.active) Strings.voiceTestFinish() else Strings.voiceTestStart(),
        summary =
            when {
                state.active -> talkLine(state, holding = false, cancelling = false).text
                else -> talk.problem?.message ?: heard.ifEmpty { null }
            },
        busy = state.phase == SpeechPhase.Finishing,
        enabled = enabled,
        onClick = {
            if (state.active) {
                talk.finish()
            } else {
                heard = ""
                talk.tap()
            }
        },
    )
}
