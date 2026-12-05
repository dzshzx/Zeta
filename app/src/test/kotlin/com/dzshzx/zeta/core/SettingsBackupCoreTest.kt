package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 单元测试：验证 `SettingsBackupCore` 的键白名单、缩放规整、校验与导入计划。 */
class SettingsBackupCoreTest {
    @Test
    fun normalizeInterfaceScaleClampsAndHandlesNonFinite() {
        assertEquals(MIN_INTERFACE_SCALE, normalizeInterfaceScale(0.5f), 0.0001f)
        assertEquals(MAX_INTERFACE_SCALE, normalizeInterfaceScale(1.5f), 0.0001f)
        assertEquals(0.95f, normalizeInterfaceScale(0.95f), 0.0001f)
        assertEquals(1f, normalizeInterfaceScale(Float.NaN), 0.0001f)
        assertEquals(1f, normalizeInterfaceScale(Float.POSITIVE_INFINITY), 0.0001f)
    }

    @Test
    fun exportParsePlanAndWritesRoundTripWithoutUiLayer() {
        val sourcePrefs =
            mapOf<String, Any?>(
                "dark" to true,
                "interfaceScale" to 0.9f,
                "keepScreenOn" to false,
                "sessionSort" to SessionSort.Created.key,
                "defaultHarness" to Harnesses.AGY,
                "autoCompactPercent" to 75,
                "rootfs" to "/data/local/zeta/debian/rootfs",
            )
        val json = SettingsBackupCore.export(sourcePrefs, app = "test", exportedAt = "2026-12-05")
        assertFalse("本机特有键不应导出", "\"rootfs\"" in json)

        val parsed = SettingsBackupCore.parse(json) as ParsedBackup.Valid
        assertEquals(JsonPrimitive(true), parsed.values["dark"])
        assertEquals(JsonPrimitive(0.9f), parsed.values["interfaceScale"])
        assertEquals(JsonPrimitive(SessionSort.Created.key), parsed.values["sessionSort"])
        assertEquals(JsonPrimitive(Harnesses.AGY), parsed.values["defaultHarness"])

        val currentPrefs = mapOf<String, Any?>("dark" to true, "keepScreenOn" to true)
        val plan =
            SettingsBackupCore.plan(
                parsed,
                currentPrefs,
                extraSkips = mapOf("interfaceScale" to "skip-reason"),
            )
        assertTrue("dark" in plan.unchangedKeys)
        assertTrue(plan.skipped.any { it.key == "interfaceScale" && it.reason == "skip-reason" })
        assertTrue(plan.changes.any { it.key == "keepScreenOn" })
        assertTrue(plan.changes.any { it.key == "sessionSort" })
        assertTrue(plan.changes.any { it.key == "defaultHarness" })

        val writes = SettingsBackupCore.writes(parsed, plan)
        assertEquals(false, writes["keepScreenOn"])
        assertEquals(SessionSort.Created.key, writes["sessionSort"])
        assertEquals(Harnesses.AGY, writes["defaultHarness"])
        assertEquals(75, writes["autoCompactPercent"])
        assertFalse("dark" in writes)
        assertFalse("interfaceScale" in writes)
    }

    @Test
    fun parseRejectsBadValuesAndSkipsMachineAndUnknownKeys() {
        val raw =
            """
            {
              "format": "zeta-settings",
              "version": 1,
              "settings": {
                "dark": null,
                "interfaceScale": 2.5,
                "autoCompactPercent": 150,
                "assistantModel": "bad model with spaces",
                "defaultHarness": "unknown-cli",
                "rootfs": "/data/local/zeta/debian/rootfs",
                "unknownKey": true
              }
            }
            """
                .trimIndent()
        val parsed = SettingsBackupCore.parse(raw) as ParsedBackup.Valid
        assertEquals(JsonNull, parsed.values["dark"])
        val skippedKeys = parsed.skipped.map { it.key }.toSet()
        assertEquals(
            setOf(
                "interfaceScale",
                "autoCompactPercent",
                "assistantModel",
                "defaultHarness",
                "rootfs",
                "unknownKey",
            ),
            skippedKeys,
        )
    }
}
