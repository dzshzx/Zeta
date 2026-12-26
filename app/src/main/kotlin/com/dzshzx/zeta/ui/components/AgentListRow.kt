package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal val AgentRowAvatarSize = 24.dp
private val AgentRowGap = ZetaSpacing.Md
internal val AgentRowTextInset = AgentRowAvatarSize + AgentRowGap

/** 聊天面板、执行树和后台任务共用同一行。头像与名称首行光学对齐，摘要从名称左边起，能用到行尾。 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun AgentListRow(
    id: String,
    title: String,
    preview: String,
    trailing: String,
    modifier: Modifier = Modifier,
    status: String = "",
    statusTone: StatusTone? = null,
    meta: String = "",
    tag: String = "",
    onClick: (() -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    val secondary = colors.onSurfaceVariantSummary
    val titleStyle = ZetaType.Body
    val small = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum")
    val hasRight = status.isNotBlank() || trailing.isNotBlank()
    FirstLineAlignedRow(
        firstLineStyle = titleStyle,
        leading = { AgentAvatar(id) },
        supporting =
            if (preview.isNotBlank() || meta.isNotBlank()) {
                {
                    Column {
                        if (preview.isNotBlank()) {
                            Text(
                                text = preview,
                                style = titleStyle.copy(fontSize = 14.sp, lineHeight = 20.sp),
                                color = secondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (meta.isNotBlank()) {
                            Text(
                                text = meta,
                                style = small,
                                color = secondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            } else {
                null
            },
        leadingGap = AgentRowGap,
        verticalPadding = ZetaSpacing.Sm,
        minHeight = ZetaControlSize.Touch,
        modifier =
            modifier
                .fillMaxWidth()
                .then(
                    if (onClick != null) {
                        Modifier.clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = rememberSquircleIndication(ZetaCorner.Control),
                            role = Role.Button,
                            onClick = onClick,
                        )
                    } else {
                        Modifier
                    },
                )
                .padding(horizontal = ZetaSpacing.Sm),
    ) {
        FirstLineAlignedRow(
            firstLineStyle = titleStyle,
            leading = if (tag.isNotBlank()) ({ TextTag(tag) }) else null,
            leadingGap = if (tag.isNotBlank()) ZetaSpacing.Sm else 0.dp,
            trailing =
                if (hasRight) {
                    {
                        // 窄屏或放大字号时，时间可换到状态下面，名称至少留出半行。
                        FlowRow(
                            modifier =
                                Modifier.layout { measurable, constraints ->
                                    val capped =
                                        if (constraints.hasBoundedWidth) constraints.maxWidth / 2
                                        else constraints.maxWidth
                                    val placeable =
                                        measurable.measure(
                                            constraints.copy(maxWidth = capped),
                                        )
                                    layout(placeable.width, placeable.height) {
                                        placeable.placeRelative(0, 0)
                                    }
                                },
                            horizontalArrangement =
                                Arrangement.spacedBy(ZetaSpacing.Sm, Alignment.End),
                        ) {
                            if (status.isNotBlank()) {
                                Text(
                                    text = status,
                                    style = small,
                                    color =
                                        statusTextColor(
                                            statusTone?.takeUnless {
                                                it == StatusTone.Neutral ||
                                                    it == StatusTone.Disabled ||
                                                    it == StatusTone.Success
                                            },
                                            secondary,
                                        ),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            if (trailing.isNotBlank()) {
                                Text(
                                    text = trailing,
                                    style = small,
                                    color = secondary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                } else null,
            trailingGap = if (hasRight) ZetaSpacing.Sm else 0.dp,
            trailingAlignment = FirstLineTrailingAlignment.CenterVertically,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(
                text = title,
                style = titleStyle,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
