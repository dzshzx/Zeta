package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.SaverScope
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LocalDateSerializer
import com.dzshzx.zeta.core.LocalTimeSerializer
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.harness.AgyGCP
import com.dzshzx.zeta.core.harness.AgyOrchestrator
import com.dzshzx.zeta.core.harness.AgySandboxProxy
import com.dzshzx.zeta.core.harness.AgySettings
import com.dzshzx.zeta.core.notify.RuleDraft
import com.dzshzx.zeta.core.notify.TimeWindow
import com.dzshzx.zeta.ui.components.SaverJson
import com.dzshzx.zeta.ui.components.nullableJsonSaver
import java.time.LocalDate
import java.time.LocalTime
import kotlinx.serialization.Serializable
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class RunParamsAndJsonSaverTest {
    private val saverScope = SaverScope { true }

    @Serializable
    private data class DateTimeBox(
        @Serializable(with = LocalDateSerializer::class) val date: LocalDate,
        @Serializable(with = LocalTimeSerializer::class) val time: LocalTime,
    )

    @Test
    fun runParamsWithHarnessClearsModelAndMigratesPermissionMode() {
        val agyAll =
            RunParams(
                harness = Harnesses.AGY,
                cwd = "/workspace",
                model = "gemini-4-neon",
                mode = "auto",
                allowAll = true,
            )
        assertSame(agyAll, agyAll.withHarness(Harnesses.AGY))

        val toCodex = agyAll.withHarness(Harnesses.CODEX)
        assertEquals(Harnesses.CODEX, toCodex.harness)
        assertEquals("/workspace", toCodex.cwd)
        assertNull(toCodex.model)
        assertFalse(toCodex.allowAll)

        val backToAgy = toCodex.copy(model = "gpt-5").withHarness(Harnesses.AGY)
        assertEquals(Harnesses.AGY, backToAgy.harness)
        assertNull(backToAgy.model)
        assertEquals("auto", backToAgy.mode)
        assertFalse(backToAgy.allowAll)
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

    private inline fun <reified T : Any> jsonSaver(): Saver<T, String> =
        Saver(
            save = { value -> SaverJson.encodeToString(value) },
            restore = { saved -> runCatching { SaverJson.decodeFromString<T>(saved) }.getOrNull() },
        )
}
