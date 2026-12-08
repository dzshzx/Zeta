package com.dzshzx.zeta.assistant

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterExitState
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearOutSlowInEasing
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
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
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
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.overflowFade
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 屏幕行、建议行、输入栏左右的边距：几样东西的左缘对齐。 */
internal val ColumnGutter = 18.dp

/** 缩略图：截图按 Crop 填满；没有截图或被去掉时居中一个图片图标。 */
@Composable
internal fun ScreenThumbnail(
    image: ImageBitmap?,
    palette: AssistantPalette,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier =
            modifier
                .size(width = 22.dp, height = 32.dp)
                .clip(SquircleShape(ZetaCorner.Compact))
                .background(palette.control),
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
                tint = palette.faint,
                modifier = Modifier.size(14.dp),
            )
        }
    }
}

/** 主色小字按钮（「带上」「在 Zeta 中继续」）：胶囊形点按区，Role 是 Button。 */
@Composable
internal fun AccentTextButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.primary,
        maxLines = 1,
        modifier =
            modifier
                .clip(CircleShape)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = 10.dp, vertical = 6.dp),
    )
}

/** 带上的屏幕那一行：靠左的一颗小胶囊，缩略图、应用名、右端的去掉/带上。 */
@Composable
internal fun ScreenRow(chip: ScreenChip, palette: AssistantPalette, onToggle: () -> Unit) {
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, bottom = 4.dp),
    ) {
        Row(
            modifier =
                Modifier.floating(palette, Lift.Chip)
                    .padding(start = 11.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ScreenThumbnail(chip.thumbnail?.takeUnless { chip.removed }, palette)
            Text(
                text = chip.app,
                fontSize = 14.sp,
                lineHeight = 19.sp,
                fontWeight = FontWeight.Medium,
                color = if (chip.removed) palette.faint else palette.text,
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
                    backgroundColor = palette.control,
                    tint = palette.secondary,
                    onClick = onToggle,
                )
            }
        }
    }
}

/** 发不出去时的一句说明：错误色小字，放在 16dp 圆角的浮起面里。 */
@Composable
internal fun ProblemBlock(text: String, palette: AssistantPalette) {
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, bottom = 6.dp),
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.footnote1,
            color = MiuixTheme.colorScheme.error,
            modifier =
                Modifier.floating(palette, Lift.Chip, SquircleShape(ZetaCorner.Card))
                    .padding(horizontal = 14.dp, vertical = 10.dp),
        )
    }
}

/** 建议行：唤起态且有建议时出现，没有整行进场过渡（每颗胶囊自己进场），收起时用折叠退出。 */
@Composable
internal fun SuggestionRow(
    suggestions: List<String>,
    shown: Boolean,
    palette: AssistantPalette,
    onPick: (String) -> Unit,
) {
    // 退出过程中列表可能已经变空，折叠时仍画最后一份非空的；记下它放在组合提交以后，组合期间不写状态
    val lastShown = remember { LastShown(suggestions) }
    SideEffect { if (suggestions.isNotEmpty()) lastShown.items = suggestions }
    val items = suggestions.ifEmpty { lastShown.items }
    AnimatedVisibility(
        visible = shown && suggestions.isNotEmpty(),
        enter = EnterTransition.None,
        exit = FoldExit,
    ) {
        val leaving = transition.targetState != EnterExitState.Visible
        val scroll = rememberScrollState()
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .overflowFade(scroll, Orientation.Horizontal)
                    .horizontalScroll(scroll)
                    // 上下留白放在滚动区里面，胶囊的投影和按压回弹不被视口裁平
                    .padding(top = 6.dp, bottom = 10.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Spacer(Modifier.width(RowEdge))
            items.forEachIndexed { index, text ->
                SuggestionChip(text, index, palette, enabled = !leaving) { onPick(text) }
            }
            Spacer(Modifier.width(RowEdge))
        }
    }
}

/** 建议行上一次画出来的非空列表。普通字段：只在列表变空、本来就要重组的那一次读。 */
private class LastShown(var items: List<String>)

/** 行首、行尾的空白：加上 8dp 间隔，第一颗胶囊的左缘离屏幕边 18dp。 */
private val RowEdge = 10.dp

private const val ChipDelayMillis = 120
private const val ChipStaggerMillis = 90

/** 一颗建议胶囊：按位置错开进场（从下方 10dp、0.93 倍升到原位），文字变了重播。 */
@Composable
private fun SuggestionChip(
    text: String,
    index: Int,
    palette: AssistantPalette,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val rise = remember(text) { Animatable(0f) }
    val fade = remember(text) { Animatable(0f) }
    val delay = ChipDelayMillis + ChipStaggerMillis * index
    LaunchedEffect(rise) {
        rise.animateTo(1f, tween(250, delayMillis = delay, easing = EmphasizedEasing))
    }
    LaunchedEffect(fade) {
        fade.animateTo(1f, tween(180, delayMillis = delay, easing = FastOutSlowInEasing))
    }
    val interaction = remember { MutableInteractionSource() }
    Box(
        modifier =
            Modifier.graphicsLayer {
                    val p = rise.value
                    translationY = (1f - p) * 10.dp.toPx()
                    val s = 0.93f + 0.07f * p
                    scaleX = s
                    scaleY = s
                    alpha = fade.value
                }
                .then(if (enabled) Modifier.pressScale() else Modifier)
                .floating(palette, Lift.Chip)
                .clickable(
                    interactionSource = interaction,
                    indication = if (enabled) LocalIndication.current else null,
                    enabled = enabled,
                    role = Role.Button,
                    onClick = onClick,
                )
                .height(36.dp)
                .padding(horizontal = 15.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            fontSize = 13.5.sp,
            lineHeight = 18.sp,
            fontWeight = FontWeight.Medium,
            color = palette.text.copy(alpha = SuggestionInkAlpha),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** 输入栏一次的状态与动作，组合时由浮窗整理好交下来。 */
internal class ComposerState(
    val draft: TextFieldState,
    val busy: Boolean,
    val editable: Boolean,
    val hint: String,
    val focus: FocusRequester,
    val submit: () -> Unit,
    val stop: () -> Unit,
)

/** 输入栏：一颗浮起胶囊，左边多行输入框，右边圆键。输入框有焦点或软键盘弹着时高亮：底色变成聚焦色，外沿多一圈主色描边。底色和描边只在绘制时读。 */
@Composable
internal fun InputBar(state: ComposerState, keyboardUp: Boolean, palette: AssistantPalette) {
    var focused by remember { mutableStateOf(false) }
    val lit = focused || keyboardUp
    val fill by
        animateFloatAsState(
            if (lit) 1f else 0f,
            tween(190, easing = LinearOutSlowInEasing),
            label = "fill",
        )
    val ring = animateFloatAsState(if (lit) 1f else 0f, tween(210, easing = FastOutSlowInEasing))
    val primary = MiuixTheme.colorScheme.primary
    val ringColor = primary.copy(alpha = primary.alpha * if (palette.dark) 0.44f else 0.30f)
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .padding(start = ColumnGutter, end = ColumnGutter, top = 2.dp, bottom = 14.dp)
                .drawWithCache {
                    val outline = CircleShape.createOutline(size, layoutDirection, this)
                    val stroke = Stroke(1.15.dp.toPx())
                    onDrawWithContent {
                        drawContent()
                        val p = ring.value
                        if (p > 0f) drawOutline(outline, ringColor, alpha = p, style = stroke)
                    }
                }
                .floating(palette, Lift.Input) {
                    lerp(palette.input, palette.inputFocused, fill)
                }
                // 整颗胶囊吃掉点按：点输入栏的空白处不关浮窗
                .pointerInput(Unit) { detectTapGestures {} }
                .heightIn(min = 50.dp)
                .padding(start = 18.dp, end = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        DraftField(state, palette, Modifier.weight(1f).onFocusChanged { focused = it.isFocused })
        SendKey(state, palette)
    }
}

/** 左边的输入框：最多显示 4 行，空着时垫一行占位提示。 */
@Composable
private fun DraftField(state: ComposerState, palette: AssistantPalette, modifier: Modifier) {
    val style = TextStyle(fontSize = 15.5.sp, lineHeight = 22.sp, color = palette.text)
    val description = Strings.assistantInputDescription()
    BasicTextField(
        state = state.draft,
        enabled = state.editable,
        textStyle = style,
        cursorBrush = SolidColor(MiuixTheme.colorScheme.primary),
        lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = 4),
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
        onKeyboardAction = { if (canSend(state)) state.submit() },
        modifier =
            modifier
                .focusRequester(state.focus)
                .semantics { contentDescription = description }
                .padding(end = 8.dp, top = 9.dp, bottom = 9.dp),
        decorator = { field ->
            Box(contentAlignment = Alignment.CenterStart) {
                if (state.draft.text.isEmpty()) {
                    Text(
                        text = state.hint,
                        style = style.copy(color = palette.faint),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                field()
            }
        },
    )
}

private fun canSend(state: ComposerState): Boolean =
    !state.busy && state.editable && state.draft.text.isNotBlank()

/** 右边的圆键：进行中是停止，否则是发送（有字且能输入时是主色，不然是灰的、点不了）。 */
@Composable
private fun SendKey(state: ComposerState, palette: AssistantPalette) {
    val sendable = canSend(state)
    val primary = MiuixTheme.colorScheme.primary
    val spec = tween<Color>(180, easing = FastOutSlowInEasing)
    val fill by
        animateColorAsState(
            when {
                state.busy -> palette.text
                sendable -> primary
                else -> palette.control
            },
            spec,
            label = "key",
        )
    // 图标色只在绘制时读：颜色过渡的那几帧只重画，圆键不重组
    val ink =
        animateColorAsState(
            when {
                state.busy -> if (palette.dark) AssistantPalette.Dark.panel else Color.White
                sendable -> Color.White
                else -> palette.faint.copy(alpha = DisabledInkAlpha)
            },
            spec,
            label = "ink",
        )
    val haptics = LocalHapticFeedback.current
    val description = if (state.busy) Strings.assistantStop() else Strings.assistantSend()
    Box(
        modifier =
            Modifier.pressScale()
                .size(38.dp)
                .drawBehind { drawCircle(fill) }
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
        AnimatedContent(
            targetState = state.busy,
            transitionSpec = {
                (scaleIn(tween(170, easing = EmphasizedEasing), initialScale = 0.72f) +
                    fadeIn(tween(140))) togetherWith
                    (scaleOut(tween(110), targetScale = 0.72f) + fadeOut(tween(90)))
            },
            label = "keyIcon",
        ) { busy ->
            if (busy) StopSquare { ink.value } else SendArrow({ ink.value })
        }
    }
}

/** 停止键的实心方块：按 [color] 着色，颜色只在绘制时读。 */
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

/** 发不了时箭头的不透明度（取弱文字色的色相）。 */
private const val DisabledInkAlpha = 0.42f

/** 建议问题文字的不透明度（取主文字色的色相）。 */
private const val SuggestionInkAlpha = 0.88f
