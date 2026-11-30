package com.dzshzx.zeta.core.claude

import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Antigravity 高级设置类型化补丁的序列化与中枢桥接单元测试。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class AgySettingsPatchTest {
    @Test
    fun trustedWorkspacesNullIsOmittedAndEmptyListSerializesAsEmptyArray() {
        val omitted = AgySettingsPatch(enableTerminalSandbox = true).toJsonObject()
        assertFalse("trustedWorkspaces" in omitted)
        assertEquals(JsonPrimitive(true), omitted["enableTerminalSandbox"])

        val cleared = AgySettingsPatch(trustedWorkspaces = emptyList()).toJsonObject()
        assertTrue("trustedWorkspaces" in cleared)
        assertEquals(JsonArray(emptyList()), cleared["trustedWorkspaces"])

        val populated = AgySettingsPatch(trustedWorkspaces = listOf("/a", "/b")).toJsonObject()
        assertEquals(
            listOf("/a", "/b"),
            populated["trustedWorkspaces"]?.jsonArray?.map { it.jsonPrimitive.content },
        )
    }

    @Test
    fun sandboxProxyOmitsBlankPasswordAndOnlyEmitsClearPasswordWhenTrue() {
        val regular =
            AgySettingsPatch(
                    sandboxProxy =
                        AgySandboxProxyPatch(
                            http = "http://127.0.0.1:7890",
                            https = "",
                            noProxy = "localhost",
                            username = "alice",
                            password = "",
                            clearPassword = false,
                        ),
                )
                .toJsonObject()
        val proxy = regular["sandboxProxy"]!!.jsonObject
        assertEquals("http://127.0.0.1:7890", proxy["http"]?.jsonPrimitive?.content)
        assertEquals("", proxy["https"]?.jsonPrimitive?.content)
        assertEquals("localhost", proxy["noProxy"]?.jsonPrimitive?.content)
        assertEquals("alice", proxy["username"]?.jsonPrimitive?.content)
        assertNull(proxy["password"])
        assertNull(proxy["clearPassword"])

        val withPassword =
            AgySettingsPatch(sandboxProxy = AgySandboxProxyPatch(password = "secret"))
                .toJsonObject()
        assertEquals(
            "secret",
            withPassword["sandboxProxy"]!!.jsonObject["password"]?.jsonPrimitive?.content,
        )
        assertNull(withPassword["sandboxProxy"]!!.jsonObject["clearPassword"])

        val cleared =
            AgySettingsPatch(sandboxProxy = AgySandboxProxyPatch(clearPassword = true))
                .toJsonObject()
        assertEquals(
            setOf("clearPassword"),
            cleared["sandboxProxy"]!!.jsonObject.keys,
        )
        assertEquals(JsonPrimitive(true), cleared["sandboxProxy"]!!.jsonObject["clearPassword"])
    }

    @Test
    fun orchestratorPatchPairsModelAndEffortAndPreservesEmptyModelClear() {
        val plannerWithEffort =
            AgySettingsPatch(
                    orchestrator = AgyOrchestratorPatch.planner("gemini-4-neon", "high"),
                )
                .toJsonObject()
        val orch = plannerWithEffort["orchestrator"]!!.jsonObject
        assertEquals("gemini-4-neon", orch["plannerModel"]?.jsonPrimitive?.content)
        assertEquals("high", orch["plannerEffort"]?.jsonPrimitive?.content)
        assertFalse("executorModel" in orch)

        val executorClear =
            AgySettingsPatch(orchestrator = AgyOrchestratorPatch.executor("")).toJsonObject()
        val execOrch = executorClear["orchestrator"]!!.jsonObject
        assertEquals("", execOrch["executorModel"]?.jsonPrimitive?.content)
        assertFalse("executorEffort" in execOrch)
    }

    @Test
    fun parseAgySettingsHandlesMissingWorkspacesAndStructuredFields() {
        val raw =
            Json.parseToJsonElement(
                    """
                    {
                      "enableTerminalSandbox": true,
                      "allowNonWorkspaceAccess": true,
                      "artifactReviewPolicy": "agent-decides",
                      "useG1Credits": true,
                      "queuedMessages": "queue",
                      "sandboxProxy": {"http": "http://127.0.0.1:7890", "hasPassword": true},
                      "customModelsConfig": "/etc/models.json",
                      "gcp": {"project": "my-proj", "location": "us-central1"}
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        val parsed = parseAgySettings(raw)
        assertTrue(parsed.enableTerminalSandbox)
        assertTrue(parsed.allowNonWorkspaceAccess)
        assertEquals("agent-decides", parsed.artifactReviewPolicy)
        assertTrue(parsed.useG1Credits)
        assertEquals("queue", parsed.queuedMessages)
        assertEquals("http://127.0.0.1:7890", parsed.sandboxProxy.http)
        assertTrue(parsed.sandboxProxy.hasPassword)
        assertEquals(emptyList<String>(), parsed.trustedWorkspaces)
        assertEquals("/etc/models.json", parsed.customModelsConfig)
        assertEquals(AgyGCP("my-proj", "us-central1"), parsed.gcp)
    }

    @Test
    fun hubExtensionsCallTypedClaudecfgAgyRoutes() {
        val app =
            androidx.test.core.app.ApplicationProvider.getApplicationContext<
                android.app.Application,
            >()
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            when (call.method) {
                "claudecfg.agy.read" ->
                    """{"enableTerminalSandbox":false,"trustedWorkspaces":["/w"]}"""
                "claudecfg.agy.update" ->
                    """{"enableTerminalSandbox":true,"trustedWorkspaces":["/w"]}"""
                else -> core.defaultReply(call)
            }
        }

        val initial = hub.readAgySettings(Backends.LOCAL)
        assertFalse(initial.enableTerminalSandbox)
        assertEquals(listOf("/w"), initial.trustedWorkspaces)

        val updated =
            hub.updateAgySettings(
                Backends.LOCAL,
                AgySettingsPatch(enableTerminalSandbox = true),
            )
        assertTrue(updated.enableTerminalSandbox)

        val calls = core.calls.toList()
        assertEquals("claudecfg.agy.read", calls[0].method)
        assertEquals(Backends.LOCAL, calls[0].str("backend"))
        assertEquals("claudecfg.agy.update", calls[1].method)
        assertEquals(Backends.LOCAL, calls[1].str("backend"))
        val sentPatch = calls[1].params["patch"] as JsonObject
        assertEquals(JsonPrimitive(true), sentPatch["enableTerminalSandbox"])
        assertFalse("trustedWorkspaces" in sentPatch)
    }
}
