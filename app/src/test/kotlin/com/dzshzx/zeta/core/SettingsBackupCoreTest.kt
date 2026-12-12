package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.settings.SettingsBackup
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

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
                "defaultHarness" to Harnesses.AGY,
                "autoCompactPercent" to 75,
                "rootfs" to "/data/local/zeta/debian/rootfs",
            )
        val json = SettingsBackupCore.export(sourcePrefs, app = "test", exportedAt = "2026-12-05")
        assertFalse("本机特有键不应导出", "\"rootfs\"" in json)

        val parsed = SettingsBackupCore.parse(json) as ParsedBackup.Valid
        assertEquals(JsonPrimitive(true), parsed.values["dark"])
        assertEquals(JsonPrimitive(0.9f), parsed.values["interfaceScale"])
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
        assertTrue(plan.changes.any { it.key == "defaultHarness" })

        val writes = SettingsBackupCore.writes(parsed, plan)
        assertEquals(false, writes["keepScreenOn"])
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

    @Test
    fun busySendModeBackupAcceptsThreeModesAndLegacyAliases() {
        fun parseMode(rawJsonValue: String): ParsedBackup.Valid {
            val raw =
                """
                {
                  "format": "zeta-settings",
                  "version": 1,
                  "settings": { "busySendMode": $rawJsonValue }
                }
                """
                    .trimIndent()
            return SettingsBackupCore.parse(raw) as ParsedBackup.Valid
        }

        assertEquals(
            JsonPrimitive(BusySendModes.AFTER_STEP),
            parseMode(""""after_step"""").values["busySendMode"],
        )
        assertEquals(
            JsonPrimitive(BusySendModes.AFTER_STEP),
            parseMode(""""queue"""").values["busySendMode"],
        )
        assertEquals(
            JsonPrimitive(BusySendModes.INTERRUPT),
            parseMode(""""interrupt"""").values["busySendMode"],
        )
        assertEquals(
            JsonPrimitive(BusySendModes.INTERRUPT),
            parseMode(""""steer"""").values["busySendMode"],
        )
        assertEquals(
            JsonPrimitive(BusySendModes.AFTER_TURN),
            parseMode(""""after_turn"""").values["busySendMode"],
        )

        val legacyQueue = parseMode(""""queue"""")
        val queuePlan = SettingsBackupCore.plan(legacyQueue, mapOf("busySendMode" to "after_step"))
        assertEquals(listOf("busySendMode"), queuePlan.unchangedKeys)
        assertTrue(queuePlan.changes.isEmpty())

        val legacySteer = parseMode(""""steer"""")
        val steerPlan = SettingsBackupCore.plan(legacySteer, mapOf("busySendMode" to "after_step"))
        assertEquals(
            mapOf("busySendMode" to BusySendModes.INTERRUPT),
            SettingsBackupCore.writes(legacySteer, steerPlan),
        )

        assertEquals(setOf("busySendMode"), parseMode(""""bogus"""").skipped.map { it.key }.toSet())
        assertEquals(setOf("busySendMode"), parseMode("123").skipped.map { it.key }.toSet())

        val item = SettingsBackup.items.first { it.key == "busySendMode" }
        assertEquals(
            Strings.settingsBusySendAfterStep(),
            item.show(JsonPrimitive(BusySendModes.AFTER_STEP)),
        )
        assertEquals(
            Strings.settingsBusySendInterrupt(),
            item.show(JsonPrimitive(BusySendModes.INTERRUPT)),
        )
        assertEquals(
            Strings.settingsBusySendAfterTurn(),
            item.show(JsonPrimitive(BusySendModes.AFTER_TURN)),
        )
        assertEquals(Strings.settingsBusySendAfterStep(), item.show(JsonPrimitive("queue")))
        assertEquals(Strings.settingsBusySendInterrupt(), item.show(JsonPrimitive("steer")))
    }
}
