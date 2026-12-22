package com.dzshzx.zeta.assistant

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingBarPlacement
import com.dzshzx.zeta.ui.components.FloatingBarVisibility
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.fieldPlaceholder
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.pressScale
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.TalkLine
import com.dzshzx.zeta.ui.voice.talkLine
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal val ColumnGutter = ZetaSpacing.ScreenGutter

/** 数字助理纯实色浮起胶囊表面（B2 规范：`surfaceContainer` 实底 + `0.5dp` 细描边，零半透明透字与多通道投影）。 */
@Composable
internal fun Modifier.assistantSolidSurface(
    shape: Shape = CircleShape,
    fill: Color = MiuixTheme.colorScheme.surfaceContainer,
): Modifier {
    val outline = MiuixTheme.colorScheme.outline
    return clip(shape).background(fill, shape).border(ZetaStroke.Hairline, outline, shape)
}

/** 数字助理动态底色纯实色表面：[fill] 仅在绘制期读取，底色过渡不引发组合重组。 */
@Composable
internal fun Modifier.assistantSolidSurface(
    shape: Shape = CircleShape,
    fill: () -> Color,
): Modifier {
    val outlineColor = MiuixTheme.colorScheme.outline
    return drawWithCache {
            val outline = shape.createOutline(size, layoutDirection, this)
            val stroke = Stroke(ZetaStroke.Hairline.toPx())
            onDrawWithContent {
                drawOutline(outline, fill())
                drawContent()
                drawOutline(outline, outlineColor, style = stroke)
            }
        }
        .clip(shape)
}

@Composable
internal fun ScreenThumbnail(
    image: ImageBitmap?,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            modifier
                .size(width = 22.dp, height = 32.dp)
                .squircleSurface(colors.tonalFill, ZetaCorner.Compact),
        contentAlignment = Alignment.Center,
    ) {
        if (image != null) {
            Image(
                bitmap = image,
                contentDescription = Strings.assistantScreenshot(),
                contentScale = ContentScale.Crop,
                modifier = Modifier.matchParentSize(),
            )
        } else {
            Icon(
                imageVector = MiuixSymbolIcons.Image,
                contentDescription = null,
                tint = colors.fieldPlaceholder,
                modifier = Modifier.size(14.dp),
            )
        }
    }
}

@Composable
internal fun AccentTextButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Text(
        text = text,
        style = ZetaType.Secondary,
        color = MiuixTheme.colorScheme.primary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier =
            modifier
                .clip(CircleShape)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = 10.dp, vertical = 6.dp),
    )
}

@Composable
internal fun ScreenRow(chip: ScreenChip, onToggle: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, bottom = ZetaSpacing.Xs),
    ) {
        Row(
            modifier =
                Modifier.assistantSolidSurface()
                    .padding(start = 11.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ScreenThumbnail(chip.thumbnail?.takeUnless { chip.removed })
            Text(
                text = chip.app,
                style = ZetaType.BodyCompact.copy(fontWeight = ZetaFontWeight.Label),
                color = if (chip.removed) colors.fieldPlaceholder else colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false).padding(horizontal = 10.dp),
            )
            if (chip.removed) {
                AccentTextButton(Strings.assistantIncludeScreen(), onToggle)
            } else {
                FlatIconButton(
                    icon = MiuixSymbolIcons.Close1,
                    contentDescription = Strings.assistantExcludeScreen(),
                    size = IconButtonSize.Mini,
                    backgroundColor = colors.tonalFill,
                    tint = colors.onSurfaceVariantSummary,
                    onClick = onToggle,
                )
            }
        }
    }
}

@Composable
internal fun ProblemBlock(text: String) {
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, bottom = 6.dp),
    ) {
        Text(
            text = text,
            style = ZetaType.Secondary,
            color = MiuixTheme.colorScheme.error,
            modifier =
                Modifier.assistantSolidSurface(RoundedCornerShape(ZetaCorner.Card))
                    .semantics { liveRegion = LiveRegionMode.Polite }
                    .padding(horizontal = 14.dp, vertical = 10.dp),
        )
    }
}

@Composable
internal fun SuggestionRow(
    suggestions: List<String>,
    shown: Boolean,
    onPick: (String) -> Unit,
) {
    val lastShown = remember { LastShown(suggestions) }
    SideEffect { if (suggestions.isNotEmpty()) lastShown.items = suggestions }
    val items = suggestions.ifEmpty { lastShown.items }
    val barVisible = shown && suggestions.isNotEmpty()
    FloatingBarVisibility(
        visible = barVisible,
        placement = FloatingBarPlacement.AboveBottom,
        animateEnter = false,
        shadowBleed = PaddingValues(top = ZetaSpacing.Md, bottom = ZetaSpacing.Sm),
        label = "suggestion-row",
    ) {
        val scroll = rememberScrollState()
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .horizontalScroll(scroll)
                    // 上下留白放在滚动区里面，确保按压回弹不被视口裁平
                    .padding(top = 6.dp, bottom = 10.dp),
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Spacer(Modifier.width(RowEdge))
            items.forEachIndexed { index, text ->
                SuggestionChip(text, index, enabled = barVisible) { onPick(text) }
            }
            Spacer(Modifier.width(RowEdge))
        }
    }
}

private class LastShown(var items: List<String>)

private val RowEdge = 10.dp

private const val ChipDelayMillis = 120
private const val ChipStaggerMillis = 90

@Composable
private fun SuggestionChip(
    text: String,
    index: Int,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val rise = remember(text) { Animatable(0f) }
    val fade = remember(text) { Animatable(0f) }
    val delay = ChipDelayMillis + ChipStaggerMillis * index
    LaunchedEffect(rise) {
        rise.animateTo(1f, tween(250, delayMillis = delay, easing = ZetaMotion.EmphasizedEasing))
    }
    LaunchedEffect(fade) {
        fade.animateTo(1f, tween(180, delayMillis = delay, easing = FastOutSlowInEasing))
    }
    val interaction = remember { MutableInteractionSource() }
    val colors = MiuixTheme.colorScheme
    val largeFont = LocalDensity.current.fontScale >= 1.3f
    Box(
        modifier =
            Modifier.widthIn(max = 260.dp)
                .graphicsLayer {
                    val p = rise.value
                    translationY = (1f - p) * 10.dp.toPx()
                    val s = 0.93f + 0.07f * p
                    scaleX = s
                    scaleY = s
                    alpha = fade.value
                }
                .then(if (enabled) Modifier.pressScale() else Modifier)
                .assistantSolidSurface()
                .clickable(
                    interactionSource = interaction,
                    indication = if (enabled) LocalIndication.current else null,
                    enabled = enabled,
                    role = Role.Button,
                    onClick = onClick,
                )
                .heightIn(min = 36.dp)
                .padding(horizontal = 15.dp, vertical = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = ZetaType.BodyCompact.copy(fontWeight = ZetaFontWeight.Action),
            color = colors.onBackground.copy(alpha = SuggestionInkAlpha),
            maxLines = if (largeFont) 2 else 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

internal class ComposerState(
    val draft: TextFieldState,
    val busy: Boolean,
    val editable: Boolean,
    val hint: String,
    val focus: FocusRequester,
    val submit: () -> Unit,
    val stop: () -> Unit,
    val talk: Talk? = null,
)

/** 输入栏。点麦克风键听写时换成 [VoiceEntry]，点那里的键盘键回来并弹出键盘；按住说话时一直是输入栏，换掉会丢了手势。 */
@Composable
internal fun ComposerRow(state: ComposerState, keyboardUp: Boolean) {
    val talk = state.talk
    val speech = talk?.state?.collectAsStateWithLifecycle()
    val dictating = talk != null && speech?.value?.active == true && !talk.holding
    var typing by remember { mutableStateOf(false) }
    if (talk != null) TalkProblemChip(talk.problem, talk)
    AnimatedContent(
        targetState = dictating,
        transitionSpec = {
            fadeIn(ZetaMotion.effectsTweenFast(delayMillis = 40)) togetherWith
                fadeOut(ZetaMotion.EffectsFast) using
                null
        },
        contentAlignment = Alignment.BottomCenter,
        label = "voice-entry",
    ) { voice ->
        if (voice && talk != null) {
            VoiceEntry(talk) {
                typing = true
                talk.cancel()
            }
        } else {
            InputBar(state, keyboardUp)
            val keyboard = LocalSoftwareKeyboardController.current
            LaunchedEffect(typing) {
                if (!typing) return@LaunchedEffect
                typing = false
                withFrameNanos {}
                runCatching { state.focus.requestFocus() }
                keyboard?.show()
            }
        }
    }
}

@Composable
private fun InputBar(state: ComposerState, keyboardUp: Boolean) {
    var focused by remember { mutableStateOf(false) }
    val holding = state.talk?.holding == true
    val lit = focused || keyboardUp || holding
    val fill by
        animateFloatAsState(
            if (lit) 1f else 0f,
            ZetaMotion.effectsStandard(),
            label = "fill",
        )
    val ring =
        animateFloatAsState(if (lit) 1f else 0f, ZetaMotion.effectsStandard(), label = "ring")
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val idleFill = colors.surfaceContainer
    val focusedFill = if (dark) colors.surfaceContainerHigh else colors.surface
    val ringColor = colors.primary.copy(alpha = colors.primary.alpha * ZetaAlpha.focusRing(dark))
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, top = 2.dp, bottom = 14.dp)
                .drawWithCache {
                    val outline = CircleShape.createOutline(size, layoutDirection, this)
                    val stroke = Stroke(ZetaStroke.Focus.toPx())
                    onDrawWithContent {
                        drawContent()
                        val p = ring.value
                        if (p > 0f) drawOutline(outline, ringColor, alpha = p, style = stroke)
                    }
                }
                .assistantSolidSurface { lerp(idleFill, focusedFill, fill) }
                .pointerInput(Unit) { detectTapGestures {} }
                .heightIn(min = 50.dp)
                .padding(start = 18.dp, end = 1.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        DraftField(state, Modifier.weight(1f).onFocusChanged { focused = it.isFocused })
        SendKey(state)
    }
}

@Composable
private fun DraftField(state: ComposerState, modifier: Modifier) {
    val colors = MiuixTheme.colorScheme
    val style = ZetaType.Body.copy(color = colors.onBackground)
    val description = Strings.assistantInputDescription()
    BasicTextField(
        state = state.draft,
        enabled = state.editable,
        textStyle = style,
        cursorBrush = SolidColor(colors.primary),
        lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = 4),
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
        onKeyboardAction = { if (canSend(state)) state.submit() },
        modifier =
            modifier
                .focusRequester(state.focus)
                .semantics { contentDescription = description }
                .padding(end = ZetaSpacing.Xs, top = 9.dp, bottom = 9.dp),
        decorator = { field ->
            Box(contentAlignment = Alignment.CenterStart) {
                if (state.draft.text.isEmpty()) {
                    if (state.talk?.holding == true) {
                        HoldHint(state.talk, style)
                    } else {
                        Text(
                            text = state.hint,
                            style = style.copy(color = colors.fieldPlaceholder),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                field()
            }
        },
    )
}

private fun canSend(state: ComposerState): Boolean =
    !state.busy && state.editable && state.draft.text.isNotBlank()

/** 按住说话时输入框里的提示：识别出字之前说怎么松手，之后显示最新的一截。 */
@Composable
private fun HoldHint(talk: Talk, style: TextStyle) {
    val speech by talk.state.collectAsStateWithLifecycle()
    val line = talkLine(speech, talk.holding, talk.cancelling)
    val colors = MiuixTheme.colorScheme
    Text(
        text = line.text,
        style =
            style.copy(
                color =
                    when (line.tone) {
                        TalkLine.Tone.Plain -> colors.onSurfaceVariantSummary
                        TalkLine.Tone.Lead -> colors.primary
                        TalkLine.Tone.Cancel -> colors.error
                    },
                fontWeight = if (line.tone == TalkLine.Tone.Plain) null else ZetaFontWeight.Label,
            ),
        maxLines = 1,
        overflow = TextOverflow.StartEllipsis,
    )
}

/** 尾部的圆键：有字时发送，回答时停止，空着又能用语音时是麦克风。 */
@Composable
private fun SendKey(state: ComposerState) {
    val talk = state.talk
    if (talk != null && !state.busy && state.editable && state.draft.text.isBlank()) {
        TalkKey(talk)
        return
    }
    val sendable = canSend(state)
    val colors = MiuixTheme.colorScheme
    val spec = ZetaMotion.effectsFast<Color>()
    val fill by
        animateColorAsState(
            when {
                state.busy -> colors.onBackground
                sendable -> colors.primary
                else -> colors.tonalFill
            },
            spec,
            label = "key",
        )
    // 图标色只在绘制时读：颜色过渡的那几帧只重画，圆键不重组
    val ink =
        animateColorAsState(
            when {
                state.busy -> colors.surface
                sendable -> colors.onPrimary
                else -> colors.fieldPlaceholder.copy(alpha = ZetaAlpha.Disabled)
            },
            spec,
            label = "ink",
        )
    val haptics = LocalHapticFeedback.current
    val description = if (state.busy) Strings.assistantStop() else Strings.assistantSend()
    Box(
        modifier =
            Modifier.size(48.dp)
                .pressScale()
                .clickable(
                    interactionSource = null,
                    indication = null,
                    enabled = state.busy || sendable,
                    role = Role.Button,
                ) {
                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    if (state.busy) state.stop() else state.submit()
                }
                .semantics(mergeDescendants = true) { contentDescription = description },
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier.size(38.dp).drawBehind { drawCircle(fill) },
            contentAlignment = Alignment.Center,
        ) {
            AnimatedContent(
                targetState = state.busy,
                transitionSpec = {
                    (scaleIn(ZetaMotion.SpatialSnappy, initialScale = 0.72f) +
                        fadeIn(ZetaMotion.EffectsFast)) togetherWith
                        (scaleOut(ZetaMotion.SpatialSnappy, targetScale = 0.72f) +
                            fadeOut(ZetaMotion.EffectsFast))
                },
                label = "keyIcon",
            ) { busy ->
                if (busy) StopSquare { ink.value } else SendArrowIcon { ink.value }
            }
        }
    }
}

@Composable
private fun SendArrowIcon(color: () -> Color) {
    val painter = rememberVectorPainter(ZetaIcons.ArrowUp)
    Box(
        Modifier.size(19.dp).drawBehind {
            with(painter) { draw(size, colorFilter = ColorFilter.tint(color())) }
        },
    )
}

@Composable
private fun StopSquare(color: () -> Color) {
    val painter = rememberVectorPainter(ZetaIcons.Stop)
    Box(
        Modifier.size(10.8.dp).drawBehind {
            with(painter) { draw(size, colorFilter = ColorFilter.tint(color())) }
        },
    )
}

/** 提交：取草稿全文，先清空草稿，再交给 [send]（调用方负责收起键盘）。 */
internal fun TextFieldState.takeAll(): String {
    val text = this.text.toString()
    clearText()
    return text
}

private const val SuggestionInkAlpha = 0.88f
