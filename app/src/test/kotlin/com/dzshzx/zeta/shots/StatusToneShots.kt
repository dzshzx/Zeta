package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.statusTextColor
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 状态样板：每种语义（[StatusTone]）一行，并排画出两种呈现——圆点加文字（[StatusDotLabel]）、只给文字上色（写字用的颜色）。 用来一眼对比各语义的颜色。 */
class StatusToneShots : ShotTest() {
    @Test
    fun statusTones() {
        shoot("status-tones") {
            SpecimenPage(spacing = 18.dp) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    SpecimenLabel("语义", Modifier.width(NameWidth))
                    SpecimenLabel("圆点加文字", Modifier.width(DotWidth))
                    SpecimenLabel("文字")
                }
                StatusTone.entries.forEach { tone ->
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SpecimenLabel(tone.name, Modifier.width(NameWidth))
                        StatusDotLabel(tone, SampleText.getValue(tone), Modifier.width(DotWidth))
                        Text(
                            SampleText.getValue(tone),
                            style = MiuixTheme.textStyles.body2,
                            color = statusTextColor(tone),
                        )
                    }
                }
                StatusDotLabel(
                    StatusTone.Success,
                    "完成 · 3 秒（文字用中性灰）",
                    mutedText = true,
                )
            }
        }
    }

    /** 圆形状态记号样板：每种状态一行，各档大小并排，后面是它取色的语义。 */
    @Test
    fun statusMarks() {
        shoot("status-marks") {
            SpecimenPage(spacing = 18.dp) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    SpecimenLabel("状态", Modifier.width(NameWidth))
                    StatusMarkSize.entries.forEach {
                        SpecimenLabel(it.name, Modifier.width(MarkWidth))
                    }
                    SpecimenLabel("语义")
                }
                StatusMarkKind.entries.forEach { kind ->
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SpecimenLabel(kind.name, Modifier.width(NameWidth))
                        StatusMarkSize.entries.forEach { size ->
                            Box(Modifier.width(MarkWidth)) { StatusMark(kind, size) }
                        }
                        SpecimenLabel(kind.tone.name)
                    }
                }
            }
        }
    }

    /** 提示块样板：出错、警告、中性三种，各有可点和不可点；最后一条是折行的长句。 */
    @Test
    fun noticeBlocks() {
        shoot("notice-blocks") {
            SpecimenPage(spacing = 8.dp) {
                NoticeBlock("beta 最后一步执行出错（已停留 68 秒）", StatusTone.Error, onClick = {})
                NoticeBlock("alpha 额度快用完了", StatusTone.Warning, onClick = {})
                NoticeBlock("读取协同工作板失败：文件损坏", StatusTone.Error)
                NoticeBlock("这个协同工作板的成员在远端环境 remote-box 上，Zeta 暂时只能查看本机的协同工作板", StatusTone.Warning)
                NoticeBlock("消息板已暂停更新，回到底部后继续", StatusTone.Neutral)
            }
        }
    }
}

private val NameWidth = 100.dp
private val DotWidth = 110.dp
private val MarkWidth = 76.dp

private val SampleText =
    mapOf(
        StatusTone.Running to "进行中",
        StatusTone.Success to "已完成",
        StatusTone.Error to "失败",
        StatusTone.Warning to "需要登录",
        StatusTone.AwaitingUser to "等你确认",
        StatusTone.Neutral to "空闲",
        StatusTone.Disabled to "已关闭",
        StatusTone.UserControl to "你在操作",
    )
