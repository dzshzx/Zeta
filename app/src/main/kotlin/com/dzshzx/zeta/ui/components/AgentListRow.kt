package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal val AgentRowAvatarSize = 24.dp
private val AgentRowGap = 12.dp
internal val AgentRowTextInset = AgentRowAvatarSize + AgentRowGap

/** 聊天面板、执行树和后台任务共用同一行。头像与名称对齐，摘要从名称左边起，能用到行尾。 */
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
    val titleStyle = MiuixTheme.textStyles.body2.copy(fontSize = 15.sp, lineHeight = 22.sp)
    val small = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum")
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .clip(SquircleShape(ZetaCorner.Control))
                .then(
                    if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick)
                    else Modifier,
                )
                .heightIn(min = 44.dp)
                .padding(8.dp),
        horizontalArrangement = Arrangement.spacedBy(AgentRowGap),
        verticalAlignment =
            if (preview.isBlank() && meta.isBlank()) Alignment.CenterVertically else Alignment.Top,
    ) {
        AgentAvatar(id)
        Column(Modifier.weight(1f)) {
            Row(
                modifier = Modifier.fillMaxWidth().heightIn(min = AgentRowAvatarSize),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (tag.isNotBlank()) TextTag(tag)
                Text(
                    text = title,
                    modifier = Modifier.weight(1f),
                    style = titleStyle,
                    color = colors.onBackground,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (status.isNotBlank() || trailing.isNotBlank()) {
                    // 窄屏或放大字号时，时间可换到状态下面，名称至少留出半行。
                    FlowRow(
                        modifier =
                            Modifier.layout { measurable, constraints ->
                                val placeable =
                                    measurable.measure(
                                        constraints.copy(maxWidth = constraints.maxWidth / 2),
                                    )
                                layout(placeable.width, placeable.height) {
                                    placeable.placeRelative(0, 0)
                                }
                            },
                        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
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
            }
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
}
