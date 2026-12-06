package com.dzshzx.zeta.core.claude

import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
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

/** Antigravity 高级设置整页结构化草稿的序列化，以及连同打开时读到的设置经 `"core"` 透传的单元测试。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class AgySettingsPatchTest {
    @Test
    fun saveDraftSerializesStructuredFieldsAndNormalizesWorkspaces() {
        val cleared =
            AgySettingsSaveDraft(
                    enableTerminalSandbox = true,
                    trustedWorkspaces = emptyList(),
                )
                .toJsonObject()
        assertFalse("toolPermission" in cleared)
        assertEquals(JsonPrimitive(true), cleared["enableTerminalSandbox"])
        assertEquals(JsonArray(emptyList()), cleared["trustedWorkspaces"])

        val populated = AgySettingsSaveDraft(trustedWorkspaces = listOf("/a", "/b")).toJsonObject()
        assertEquals(
            listOf("/a", "/b"),
            populated["trustedWorkspaces"]?.jsonArray?.map { it.jsonPrimitive.content },
        )
    }

    @Test
    fun sandboxProxyOmitsNullPasswordAndPreservesClearFlag() {
        val regular =
            AgySettingsSaveDraft(
                    sandboxProxy =
                        AgySandboxProxyDraft(
                            http = "http://127.0.0.1:7890",
                            https = "",
                            noProxy = "localhost",
                            username = "alice",
                            password = null,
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
        assertEquals(JsonPrimitive(false), proxy["clearPassword"])

        val withPassword =
            AgySettingsSaveDraft(sandboxProxy = AgySandboxProxyDraft(password = "secret"))
                .toJsonObject()
        assertEquals(
            "secret",
            withPassword["sandboxProxy"]!!.jsonObject["password"]?.jsonPrimitive?.content,
        )
        assertEquals(
            JsonPrimitive(false),
            withPassword["sandboxProxy"]!!.jsonObject["clearPassword"],
        )

        val cleared =
            AgySettingsSaveDraft(sandboxProxy = AgySandboxProxyDraft(clearPassword = true))
                .toJsonObject()
        assertNull(cleared["sandboxProxy"]!!.jsonObject["password"])
        assertEquals(JsonPrimitive(true), cleared["sandboxProxy"]!!.jsonObject["clearPassword"])
    }

    @Test
    fun orchestratorDraftSerializesModelAndEffortDirectly() {
        val payload =
            AgySettingsSaveDraft(
                    orchestrator =
                        AgyOrchestratorDraft(
                            plannerModel = "gemini-4-neon",
                            plannerEffort = "high",
                            executorModel = "",
                            executorEffort = "",
                        ),
                )
                .toJsonObject()
        val orch = payload["orchestrator"]!!.jsonObject
        assertEquals("gemini-4-neon", orch["plannerModel"]?.jsonPrimitive?.content)
        assertEquals("high", orch["plannerEffort"]?.jsonPrimitive?.content)
        assertEquals("", orch["executorModel"]?.jsonPrimitive?.content)
        assertEquals("", orch["executorEffort"]?.jsonPrimitive?.content)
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
    fun hubExtensionsForwardConfigAgySettingsOverCore() {
        val transport =
            InMemoryHubTransport()
                .onCore("config.agy.settings.read") {
                    Json.parseToJsonElement(
                        """{"enableTerminalSandbox":false,"trustedWorkspaces":["/w"],""" +
                            """"orchestrator":{"executor":"gemini-4-neon-low","executorModel":"gemini-4-neon",""" +
                            """"executorEffort":"low"},"sandboxProxy":{"hasPassword":true}}""",
                    )
                }
                .onCore("config.agy.settings.update") {
                    Json.parseToJsonElement(
                        """{"enableTerminalSandbox":true,"trustedWorkspaces":["/w"]}""",
                    )
                }
        val bridge = HubBridge { transport }
        try {
            val initial = bridge.readAgySettings(Backends.LOCAL)
            assertFalse(initial.enableTerminalSandbox)
            assertEquals(listOf("/w"), initial.trustedWorkspaces)

            val updated =
                bridge.saveAgySettings(
                    Backends.LOCAL,
                    initial,
                    AgySettingsSaveDraft(
                        enableTerminalSandbox = true,
                        trustedWorkspaces = listOf("/w"),
                    ),
                )
            assertTrue(updated.enableTerminalSandbox)

            val coreEnvelope = transport.calls("core")
            assertEquals(
                listOf("config.agy.settings.read", "config.agy.settings.update"),
                coreEnvelope.map { it.params.str("method") },
            )
            val readParams = transport.coreCalls("config.agy.settings.read").single()
            assertEquals(Harnesses.AGY, readParams.str("harness"))
            val updateParams = transport.coreCalls("config.agy.settings.update").single()
            assertEquals(Harnesses.AGY, updateParams.str("harness"))
            val sentDraft = updateParams["draft"] as JsonObject
            assertEquals(JsonPrimitive(true), sentDraft["enableTerminalSandbox"])
            assertEquals(
                listOf("/w"),
                sentDraft["trustedWorkspaces"]?.jsonArray?.map { it.jsonPrimitive.content },
            )
            assertFalse("toolPermission" in sentDraft)
            // 打开时读到的设置原样作为 base 发出，字段名与 Go `AgySettings` 的 json tag 一致，核心据此只写改过的字段
            assertEquals(
                Json.parseToJsonElement(
                    """{"enableTerminalSandbox":false,"allowNonWorkspaceAccess":false,""" +
                        """"artifactReviewPolicy":"","useG1Credits":false,"queuedMessages":"",""" +
                        """"orchestrator":{"planner":"","executor":"gemini-4-neon-low",""" +
                        """"plannerModel":"","plannerEffort":"","executorModel":"gemini-4-neon",""" +
                        """"executorEffort":"low"},"sandboxProxy":{"http":"","https":"",""" +
                        """"noProxy":"","username":"","hasPassword":true},"trustedWorkspaces":["/w"],""" +
                        """"customModelsConfig":"","gcp":{"project":"","location":""}}""",
                ),
                updateParams["base"],
            )
        } finally {
            bridge.close()
            transport.shutdown()
        }
    }
}
