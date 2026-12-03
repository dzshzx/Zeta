package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.StepRow
import com.dzshzx.zeta.ui.components.miuix.StepState
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.miuix.textBlock
import org.junit.Test
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 占位、状态行与文字零件的样板，一格一种用法：placeholders 是转圈占位、聊天里的跳点、整页提示；status-rows 是步骤行和出错行；text-blocks 是卡片里的整段文字。
 */
class PlaceholderShots : ShotTest() {
    @Test
    fun placeholders() {
        shoot("placeholders") {
            LazyColumn(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                loadingSamples()
                typingSamples()
                pageMessageSamples()
            }
        }
    }

    @Test
    fun statusRows() {
        shoot("status-rows") {
            LazyColumn(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                stepSamples()
                errorSamples()
            }
        }
    }

    @Test
    fun textBlocks() {
        shoot("text-blocks") {
            LazyColumn(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                textSamples()
            }
        }
    }
}

private fun LazyListScope.loadingSamples() {
    section("转圈占位：列表里一行 / 带说明 / 占满一块")
    item { LoadingPlaceholder() }
    item { LoadingPlaceholder(text = "正在读取更早的消息…") }
    item { Box(Modifier.fillMaxWidth().height(72.dp)) { LoadingPlaceholder(fill = true) } }
}

private fun LazyListScope.section(title: String) {
    item { SmallTitle(text = title) }
}

private fun LazyListScope.typingSamples() {
    section("聊天里的跳点：只有跳点 / 带说明")
    item { TypingRow() }
    item { TypingRow("已等待 12 秒") }
}

private fun LazyListScope.pageMessageSamples() {
    section("整页提示：标题、说明、操作 / 检查中 / 只有说明和小字")
    item {
        // 和聊天页的同一种空状态一个样子：标题、一句说明、一排 ButtonBar（次要在左、主操作在右）
        PageMessage(
            Modifier.height(260.dp),
            title = "没有 Linux 环境",
            message = "在手机上装一个 Debian，或连接远程设备。",
        ) {
            ButtonBar(
                ButtonBarAction("连接远程设备", onClick = {}),
                ButtonBarAction("安装 Debian", role = ButtonRole.Primary, onClick = {}),
            )
        }
    }
    item { PageMessage(Modifier.height(130.dp), title = "正在检查环境", loading = true) }
    item {
        PageMessage(
            Modifier.height(150.dp),
            message = "「工作站」无响应（超时）",
            hint = "无法浏览时仍可直接输入路径",
        )
    }
}

private fun LazyListScope.stepSamples() {
    item {
        PreferenceGroup(title = "步骤行：完成 / 失败 / 有比例 / 没有比例 / 还没做到") {
            item { StepRow("下载系统", StepState.Done) }
            item { StepRow("校验", StepState.Failed, summary = "校验和对不上") }
            item {
                StepRow("建磁盘镜像", StepState.Running, summary = "4.5 GB / 10.1 GB", fraction = 0.45f)
            }
            item { StepRow("统计大小", StepState.Running, summary = "已用 0:12") }
            item { StepRow("收尾", StepState.Pending) }
        }
    }
}

private fun LazyListScope.errorSamples() {
    item {
        PreferenceGroup(title = "出错行：能重试 / 不能重试") {
            item {
                ErrorRow(
                    "「工作站」无响应（超时）",
                    summary = "无法浏览时仍可直接输入路径",
                    onRetry = {},
                )
            }
            item { ErrorRow("读不出这个文件", summary = "权限不足") }
        }
    }
}

private fun LazyListScope.textSamples() {
    textBlock("plain", "整理一下这个仓的提交记录，按模块列出改动，长的段落照常折行。", title = "整段文字")
    textBlock("mono", "git log --oneline -5\nd2393446 style(ui): 深色下更暗", title = "等宽", mono = true)
    textBlock(
        "collapsed",
        (1..8).joinToString("\n") { "第 $it 步：按说明处理这一部分，做完再看下一步。" },
        title = "收起（超过 5 行）",
        collapsible = true,
    )
    textBlock(
        "chunked",
        (1..6).joinToString("\n") { "12-03 10:0$it hub: 第 $it 行日志" },
        title = "等宽、切段",
        mono = true,
        chunked = true,
    )
}
