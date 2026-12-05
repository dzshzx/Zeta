package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.saveable.SaverScope
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LocalDateSerializer
import com.dzshzx.zeta.core.LocalTimeSerializer
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.claude.AgyGCP
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgySandboxProxy
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.notify.RuleDraft
import com.dzshzx.zeta.core.notify.TimeWindow
import com.dzshzx.zeta.ui.components.jsonSaver
import com.dzshzx.zeta.ui.components.nullableJsonSaver
import java.time.LocalDate
import java.time.LocalTime
import kotlinx.serialization.Serializable
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 单元测试：验证后台运行参数联动规则（[RunParams]）与通用 `jsonSaver` / 时间序列化器往返。 */
class RunParamsAndJsonSaverTest {
    private val saverScope = SaverScope { true }

    @Serializable
    private data class DateTimeBox(
        @Serializable(with = LocalDateSerializer::class) val date: LocalDate,
        @Serializable(with = LocalTimeSerializer::class) val time: LocalTime,
    )

    @Test
    fun runParamsWithHarnessClearsModelAndMigratesPermissionMode() {
        val claudeBypass =
            RunParams(
                harness = Harnesses.CLAUDE,
                cwd = "/workspace",
                model = "claude-sonnet-4-6",
                mode = "bypassPermissions",
                allowAll = false,
            )
        // 同工具切换为无操作，保留原模型与权限模式
        assertSame(claudeBypass, claudeBypass.withHarness(Harnesses.CLAUDE))

        // Claude bypassPermissions 切到 Antigravity：清空模型、拆成 auto + allowAll=true
        val toAgy = claudeBypass.withHarness(Harnesses.AGY)
        assertEquals(Harnesses.AGY, toAgy.harness)
        assertEquals("/workspace", toAgy.cwd)
        assertNull(toAgy.model)
        assertEquals("auto", toAgy.mode)
        assertTrue(toAgy.allowAll)

        // Antigravity allowAll=true 切回 Claude：清空模型、保留 auto 并清掉 allowAll
        val backToClaude = toAgy.copy(model = "gemini-pro").withHarness(Harnesses.CLAUDE)
        assertEquals(Harnesses.CLAUDE, backToClaude.harness)
        assertNull(backToClaude.model)
        assertEquals("auto", backToClaude.mode)
        assertFalse(backToClaude.allowAll)

        // 双方共有的 acceptEdits 模式直接保留
        val claudeEdits =
            RunParams(
                harness = Harnesses.CLAUDE,
                cwd = "",
                model = "opus",
                mode = "acceptEdits",
                allowAll = false,
            )
        val agyEdits = claudeEdits.withHarness(Harnesses.AGY)
        assertEquals("acceptEdits", agyEdits.mode)
        assertFalse(agyEdits.allowAll)
        assertNull(agyEdits.model)
    }

    @Test
    fun jsonSaverRoundTripsOpenTargetRuleDraftRelayDraftAgySettingsAndDateTime() {
        val target = OpenTarget(openId = 3, id = "agent-1.md")
        val savedTarget = with(OpenTargetSaver) { saverScope.save(target) }!!
        assertEquals(target, OpenTargetSaver.restore(savedTarget))
        assertNull(OpenTargetSaver.restore(with(OpenTargetSaver) { saverScope.save(null) }!!))
        assertNull(OpenTargetSaver.restore("{broken json"))

        val window = TimeWindow(LocalTime.of(8, 30), LocalTime.of(22, 15))
        val ruleDraft =
            RuleDraft(
                name = "快递提醒",
                packageName = "com.example.express",
                appLabel = "快递",
                keywords = "取件码",
                window = window,
                prompt = "记录：{text}",
                cwd = "/workspace",
                model = "sonnet",
                permissionMode = "default",
                cooldownMinutes = 10,
                dailyLimit = 20,
                enabled = true,
                onlyOnChange = true,
                harness = Harnesses.AGY,
                allowAll = true,
            )
        val ruleSaver = jsonSaver<RuleDraft>()
        assertEquals(ruleDraft, ruleSaver.restore(with(ruleSaver) { saverScope.save(ruleDraft) }!!))

        val relay = RelayDraft(name = "r1", baseUrl = "https://example.com", key = "k", model = "m")
        val relaySaver = jsonSaver<RelayDraft>()
        assertEquals(relay, relaySaver.restore(with(relaySaver) { saverScope.save(relay) }!!))

        val agy =
            AgySettings(
                enableTerminalSandbox = true,
                orchestrator = AgyOrchestrator(plannerModel = "pro", executorModel = "flash"),
                sandboxProxy = AgySandboxProxy(http = "http://127.0.0.1:7890", hasPassword = true),
                trustedWorkspaces = listOf("/workspace", "/tmp"),
                gcp = AgyGCP(project = "p1", location = "us-central1"),
            )
        val agySaver = nullableJsonSaver<AgySettings>()
        assertEquals(agy, agySaver.restore(with(agySaver) { saverScope.save(agy) }!!))

        val box = DateTimeBox(LocalDate.of(2026, 12, 5), LocalTime.of(9, 45, 30))
        val boxSaver = jsonSaver<DateTimeBox>()
        assertEquals(box, boxSaver.restore(with(boxSaver) { saverScope.save(box) }!!))
    }
}
