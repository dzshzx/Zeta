package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.QueueStrip
import com.dzshzx.zeta.ui.chat.WorkGroup
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.SettingsScreen
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 回复中发送新消息 3 档（排队条 3 态、设置项下拉菜单）与折叠工作组单行思考动态预览的截图测试。 */
class BusySendAndThinkingShots : ShotTest() {
    @Composable
    private fun Host(content: @Composable () -> Unit) {
        Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
            Column(
                modifier =
                    Modifier.fillMaxSize()
                        .padding(padding)
                        .padding(vertical = 12.dp)
                        .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                content()
            }
        }
    }

    /** 排队条 3 种状态：可撤回 after_step、不可撤回 after_step（仅 ⚡）、after_turn（等待整轮回复完成后发送）。 */
    @Test
    fun queueStripStates() {
        Fixtures.readyRuntime(app)
        shoot("queue-strip-states") {
            Host {
                Column(
                    modifier = Modifier.padding(horizontal = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    SmallTitle("after_step · 可撤回（Claude Code）")
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q-cancel",
                                    text = "顺便把 BusySendModes 的单测也补全",
                                    waitMode = BusySendModes.AFTER_STEP,
                                    canCancel = true,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待当前命令完成后发送" },
                        onSteer = {},
                        onRecall = {},
                        onRemove = {},
                    )

                    SmallTitle("after_step · 不可撤回（Codex / Antigravity）")
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q-injected",
                                    text = "改用增量方式同步状态，不要整表重建",
                                    waitMode = BusySendModes.AFTER_STEP,
                                    canCancel = false,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待当前步骤完成后发送" },
                        onSteer = {},
                        onRecall = {},
                        onRemove = {},
                    )

                    SmallTitle("after_turn · 整轮回复完成后发送")
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q-turn-1",
                                    text = "整轮跑完后把截图对照结果发给我",
                                    waitMode = BusySendModes.AFTER_TURN,
                                    canCancel = true,
                                ),
                                ConvMessage(
                                    uuid = "q-turn-2",
                                    text = "再确认一次英文译文有没有截断",
                                    waitMode = BusySendModes.AFTER_TURN,
                                    canCancel = true,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待整轮回复完成后发送" },
                        onSteer = {},
                        onRecall = {},
                        onRemove = {},
                    )
                }
            }
        }
    }

    /** 折叠工作组正在思考时：卡片头动态展示剥离 Markdown 后的 1 行摘要，窄屏长文自动省略号截断。 */
    @Test
    fun workThinkingPreview() {
        Fixtures.readyRuntime(app)
        shoot("work-thinking-preview") {
            Host {
                WorkGroup(
                    item =
                        WorkItem(
                            id = "w-short",
                            steps =
                                listOf(
                                    ThinkingStep(
                                        id = "t1",
                                        text =
                                            "> ### **先检查** `QueueStrip.kt` 里的 `can_cancel` 分支逻辑。",
                                        running = true,
                                        seconds = null,
                                        startedAt = ShotNow - 6_000L,
                                    ),
                                ),
                        ),
                )
                WorkGroup(
                    item =
                        WorkItem(
                            id = "w-long",
                            steps =
                                listOf(
                                    ToolStep("s1", "Read", null, ToolStatus.Success, "ok"),
                                    ThinkingStep(
                                        id = "t2",
                                        text =
                                            "1. 核对 [ChatItems.kt](file:///app/ChatItems.kt) 中折叠态工作组在窄屏 375dp 下展示超长单行思考摘要时末尾是否正确触发省略号截断且不挤压秒表和展开箭头。",
                                        running = true,
                                        seconds = null,
                                        startedAt = ShotNow - 18_000L,
                                    ),
                                ),
                        ),
                )
            }
        }
    }

    /** 设置页「通用」组：回复中发送新消息 3 档选项展开态。 */
    @Test
    fun settingsBusySend() {
        val runtime = Fixtures.readyRuntime(app)
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
        shoot(
            "settings-busy-send",
            prepare = {
                scrollListTo(Strings.settingsHomeBusySendMode())
                tap(Strings.settingsHomeBusySendMode())
            },
        ) {
            ProvideAppModules(runtime) {
                SettingsScreen(onBack = {}, onOpenLinux = {}, onShowChat = {})
            }
        }
    }
}
