package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.InfiniteProgressIndicator
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

/*
 * 小胶囊：一小块胶囊形淡底里放几个字，可带前置图标。按用户能怎么用分三种，外形一样（同高、同底色、同字号），只在交互和选中色上不同：
 * - [SelectPill] 可选中：一排筛选项、开关、多选的星期几，选中时主题色实底加反白字，最宽比另两种窄一档；
 * - [ActionPill] 点了做一件事：跳到某个目录、载入图片、载入更早的消息、行尾的登录和重连、保存栏的保存，可以有载入态；一处里最主要的那个动作用 primary（主题色实底）；
 * - [LabelPill] 只展示：文件名、图片取不到这类说明，可选地点一下复制，可带尾部内容。
 * 底色和带下拉的入口（[DropdownPill]）同一档；比它矮，是一排里并列多个时用的小号。
 */

/** 胶囊的高度，也是最小宽度。高度固定：中文和英文字体的行高不同，按字撑开的话同一排会一高一矮。 */
private val PillHeight = 32.dp

/** 胶囊最宽多少：胶囊是短标签，名字、路径、文件名再长也只占这么宽，字在里面省略。横向滚动的一排里父级不限宽，靠它才不会一个胶囊撑满一整排；放在窄处时照样被父级压得更窄。 */
internal val PillMaxWidth = 240.dp

/** 可选中的胶囊更窄一档：它总是一排里并列几个（筛选项、星期几），一个长名字也要给旁边的选项留出位置，手机宽度下一排至少露出两三个。 */
private val SelectPillMaxWidth = 160.dp

private val PillIconSize = 14.dp

/** 纯文字小标签的高度，固定的理由同 [PillHeight]。 */
private val TagHeight = 20.dp

/**
 * 置灰的主题色实底（disabledPrimaryButton）上的字。浅色照 Miuix 禁用主按钮的字；深色下 Miuix 的 disabledOnPrimaryButton 落在那块深蓝底上
 * 只有 2.5:1 左右，认不出字，改用半透明的反白字（约 4:1），仍比能点时的纯白暗一截。
 */
private fun Colors.disabledOnPrimaryPill(): Color =
    if (isDark) onPrimary.copy(alpha = 0.5f) else disabledOnPrimaryButton

/**
 * 可选中的胶囊。选中时主题色实底加反白字（一排里一眼看出选了哪几个），没选中时中性淡底加默认字色。置灰时选中的用 Miuix 主按钮的禁用底色（disabledPrimaryButton，
 * 和按钮排里禁用的主按钮一样），字见 [disabledOnPrimaryPill]：只把主题色调淡时深色下字还亮，看着像正常选中。
 */
@Composable
fun SelectPill(
    text: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
) {
    val colors = MiuixTheme.colorScheme
    val tint =
        when {
            selected && enabled -> colors.onPrimary
            selected -> colors.disabledOnPrimaryPill()
            !enabled -> colors.disabledOnSecondaryVariant
            else -> null
        }
    val background =
        when {
            !selected -> colors.fill8
            enabled -> colors.primary
            else -> colors.disabledPrimaryButton
        }
    PillFrame(
        modifier = modifier,
        interaction =
            Modifier.selectable(
                selected = selected,
                enabled = enabled,
                role = Role.Checkbox,
                onClick = onClick,
            ),
        background = background,
        hasIcon = icon != null,
        hasTrailing = false,
        maxWidth = SelectPillMaxWidth,
    ) {
        PillIcon(icon, tint)
        PillText(text, tint)
    }
}

/**
 * 点了做一件事的胶囊。[loading] 时前面换成转圈、不能点，字用说明灰；[enabled] 为 false 时整块置灰。[primary] 时是主题色实底加反白字（和选中的
 * [SelectPill] 同色），给一处里最主要的动作。
 */
@Composable
fun ActionPill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    loading: Boolean = false,
    primary: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val tint =
        when {
            primary && enabled && !loading -> colors.onPrimary
            primary -> colors.disabledOnPrimaryPill()
            !enabled -> colors.disabledOnSecondaryVariant
            loading -> colors.onSurfaceVariantSummary
            else -> null
        }
    val background =
        when {
            !primary -> colors.fill8
            enabled && !loading -> colors.primary
            else -> colors.disabledPrimaryButton
        }
    PillFrame(
        modifier = modifier,
        interaction =
            Modifier.clickable(
                enabled = enabled && !loading,
                role = Role.Button,
                onClick = onClick,
            ),
        background = background,
        hasIcon = icon != null || loading,
        hasTrailing = false,
    ) {
        if (loading) InfiniteProgressIndicator(size = PillIconSize) else PillIcon(icon, tint)
        PillText(text, tint)
    }
}

/**
 * 只展示的胶囊：文字可带前置图标，[trailing] 放在文字后面（文件大小、复制记号、移除键）。文字放不下时按 [overflow] 省略，尾部始终露出来。给了 [onClick]
 * 时整块可点（[onClickLabel] 是读屏念的动作）。
 */
@Composable
fun LabelPill(
    text: String,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    PillFrame(
        modifier = modifier,
        interaction =
            if (onClick != null) Modifier.clickable(onClickLabel = onClickLabel, onClick = onClick)
            else Modifier,
        background = MiuixTheme.colorScheme.fill8,
        hasIcon = icon != null,
        hasTrailing = trailing != null,
    ) {
        PillIcon(icon, null)
        PillText(text, null, overflow, Modifier.weight(1f, fill = false))
        trailing?.invoke(this)
    }
}

/** 纯文字的小标签：比胶囊小一档，标在名字旁边说明属性（频道、简报、工具名）。[mono] 时用等宽字（命令、工具名）。 */
@Composable
fun TextTag(text: String, modifier: Modifier = Modifier, mono: Boolean = false) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            modifier
                .height(TagHeight)
                .squircleSurface(colors.fill8, ZetaCorner.XS)
                .padding(horizontal = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style =
                MiuixTheme.textStyles.footnote2.let {
                    if (mono) it.copy(fontFamily = MonoFont) else it
                },
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * 三种胶囊共用的外形：固定高，宽在 [PillHeight] 到 [maxWidth]（默认 [PillMaxWidth]）之间。[interaction]
 * 是点击或选中的修饰，接在裁剪之后，水波才是胶囊形。有图标时左边少留一点，图标看起来和右边的字一样靠边；有尾部时右边少留，尾部多是自带留白的小按钮。
 */
@Composable
private fun PillFrame(
    modifier: Modifier,
    interaction: Modifier,
    background: Color,
    hasIcon: Boolean,
    hasTrailing: Boolean,
    maxWidth: Dp = PillMaxWidth,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            modifier
                .height(PillHeight)
                .widthIn(min = PillHeight, max = maxWidth)
                .clip(CircleShape)
                .background(background, CircleShape)
                .then(interaction)
                .padding(
                    start = if (hasIcon) 10.dp else 12.dp,
                    end = if (hasTrailing) 8.dp else 12.dp,
                ),
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 前置图标。[tint] 为 null 时用说明灰：能点的胶囊里图标也要读得清，不用更淡的那档。 */
@Composable
private fun PillIcon(icon: ImageVector?, tint: Color?) {
    if (icon == null) return
    Icon(
        imageVector = icon,
        contentDescription = null,
        modifier = Modifier.size(PillIconSize),
        tint = tint ?: MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}

/** 胶囊里的字，单行。[tint] 为 null 时用默认字色。 */
@Composable
private fun PillText(
    text: String,
    tint: Color?,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    modifier: Modifier = Modifier,
) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = tint ?: MiuixTheme.colorScheme.onBackground,
        maxLines = 1,
        overflow = overflow,
        modifier = modifier,
    )
}
