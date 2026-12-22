package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.schedule.Schedules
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
                "assistantHarness" to Harnesses.AGY,
                "rootfs" to "/data/local/zeta/debian/rootfs",
            )
        val json = SettingsBackupCore.export(sourcePrefs, app = "test", exportedAt = "2026-12-05")
        assertFalse("本机特有键不应导出", "\"rootfs\"" in json)

        val parsed = SettingsBackupCore.parse(json) as ParsedBackup.Valid
        assertEquals(JsonPrimitive(true), parsed.values["dark"])
        assertEquals(JsonPrimitive(0.9f), parsed.values["interfaceScale"])
        assertEquals(JsonPrimitive(Harnesses.AGY), parsed.values["assistantHarness"])

        val currentPrefs = mapOf<String, Any?>("dark" to true, "keepScreenOn" to true)
        val plan = SettingsBackupCore.plan(parsed, currentPrefs)
        assertTrue("dark" in plan.unchangedKeys)
        assertTrue(plan.changes.any { it.key == "keepScreenOn" })
        assertTrue(plan.changes.any { it.key == "assistantHarness" })

        val writes = SettingsBackupCore.writes(parsed, plan)
        assertEquals(false, writes["keepScreenOn"])
        assertEquals(Harnesses.AGY, writes["assistantHarness"])
        assertFalse("dark" in writes)
        assertEquals(0.9f, writes["interfaceScale"])
    }

    @Test
    fun parseRejectsBadValuesAndSkipsMachineAndUnknownKeys() {
        val raw =
            """
            {
              "format": "zeta-settings",
              "version": 2,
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
                  "version": 2,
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

    @Test
    fun backupPreservesRemoteBackendOnTasksAndRules() {
        assertFalse(
            "autoUpdateCheck 已迁回本地 zeta.xml，不应在 HUB_KEYS 中",
            "autoUpdateCheck" in SettingsBackupCore.HUB_KEYS,
        )

        val remoteTask =
            com.dzshzx.zeta.core.schedule.ScheduledTask(
                id = "t-remote",
                name = "远端巡检",
                prompt = "检查服务状态",
                rule =
                    com.dzshzx.zeta.core.schedule.ScheduleRule.Daily(java.time.LocalTime.of(9, 0)),
                enabled = true,
                backend = "r-devbox01",
                harness = Harnesses.AGY,
                cwd = "/workspace/ops",
            )
        val remoteRule =
            com.dzshzx.zeta.core.notify.NotifyRule(
                id = "n-remote",
                name = "告警转发",
                packageName = "com.example.alert",
                appLabel = "Alert",
                keywords = listOf("error"),
                window =
                    com.dzshzx.zeta.core.notify.TimeWindow(
                        java.time.LocalTime.of(9, 0),
                        java.time.LocalTime.of(22, 0),
                    ),
                prompt = "分析告警",
                enabled = true,
                backend = "r-devbox01",
                harness = Harnesses.CODEX,
                cwd = "/workspace/ops",
            )
        val exported =
            SettingsBackupCore.export(
                prefs =
                    mapOf(
                        com.dzshzx.zeta.core.schedule.Schedules.KEY to
                            com.dzshzx.zeta.core.schedule.Schedules.encode(listOf(remoteTask)),
                        com.dzshzx.zeta.core.notify.NotifyRules.KEY to
                            com.dzshzx.zeta.core.notify.NotifyRules.encode(listOf(remoteRule)),
                    ),
                app = "0.8.22-test",
                exportedAt = "2026-12-13T16:30:00+08:00",
            )
        val valid = SettingsBackupCore.parse(exported) as ParsedBackup.Valid
        assertTrue("不应跳过任何项：${valid.skipped}", valid.skipped.isEmpty())
        val plan = SettingsBackupCore.plan(valid, emptyMap<String, Any?>())
        val writes = SettingsBackupCore.writes(valid, plan)
        val restoredTasks =
            com.dzshzx.zeta.core.schedule.Schedules.decode(
                writes[com.dzshzx.zeta.core.schedule.Schedules.KEY] as String,
            )
        val restoredRules =
            com.dzshzx.zeta.core.notify.NotifyRules.decode(
                writes[com.dzshzx.zeta.core.notify.NotifyRules.KEY] as String,
            )
        assertEquals("r-devbox01", restoredTasks.single().backend)
        assertEquals("r-devbox01", restoredRules.single().backend)
    }

    @Test
    fun tasksAndRulesFromPhoneLinuxAreDroppedWithoutLosingTheRest() {
        fun lists(tasks: String, rules: String) =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[$tasks],"notifyRules":[$rules]}}""",
            ) as ParsedBackup.Valid
        fun task(name: String, backend: String) =
            """{"name":"$name","prompt":"检查","rule":{"kind":"daily","time":"09:00"},"harness":"agy"$backend}"""
        fun rule(name: String, backend: String) =
            """{"name":"$name","package":"com.example.app","prompt":"记下","harness":"agy"$backend}"""
        val old = ""
        val local = ""","backend":"local""""
        val remote = ""","backend":"r-1""""

        // 手机 Linux 的条目不写 backend 或写 local，导入时直接丢弃而不影响远程条目
        val mixed =
            lists(
                listOf(task("旧", old), task("本机", local), task("远程", remote)).joinToString(),
                listOf(rule("旧", old), rule("本机", local), rule("远程", remote)).joinToString(),
            )
        assertEquals(emptyList<BackupSkip>(), mixed.skipped)
        val writes =
            SettingsBackupCore.writes(
                mixed,
                SettingsBackupCore.plan(mixed, emptyMap<String, Any?>()),
            )
        val rawTasks = writes[Schedules.KEY] as String
        assertEquals(listOf("远程"), Schedules.decode(rawTasks).map { it.name })
        val rawRules = writes[NotifyRules.KEY] as String
        assertEquals(listOf("远程"), NotifyRules.decode(rawRules).map { it.name })

        // 一条能留的都没有时整项跳过，不拿空清单盖掉现有的
        val onlyOld = lists(task("旧", old), rule("旧", old))
        assertEquals(
            setOf(Schedules.KEY, NotifyRules.KEY),
            onlyOld.skipped.map { it.key }.toSet(),
        )
        assertTrue(onlyOld.values.isEmpty())
    }

    @Test
    fun aBackupWithoutRemotePinsLeavesTheCurrentOnesAlone() {
        val legacy = "0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e"
        fun pins(list: String) =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"pinnedSessions":[$list]}}""",
            ) as ParsedBackup.Valid

        val empty = pins("")
        assertTrue("空清单不能清空现有的置顶", empty.values.isEmpty())
        assertEquals(emptyList<BackupSkip>(), empty.skipped)
        val onlyOld = pins("\"$legacy\"")
        assertTrue(onlyOld.values.isEmpty())
        assertEquals(listOf("pinnedSessions"), onlyOld.skipped.map { it.key })
        val mixed = pins("\"$legacy\",\"r-1/$legacy\"")
        assertEquals("""["r-1/$legacy"]""", mixed.values["pinnedSessions"].toString())
        assertEquals(emptyList<BackupSkip>(), mixed.skipped)
    }

    @Test
    fun v1BackupIsRejectedFailClosed() {
        val raw =
            """
            {
              "format": "zeta-settings",
              "version": 1,
              "settings": { "dark": true }
            }
            """
                .trimIndent()
        val parsed = SettingsBackupCore.parse(raw) as ParsedBackup.Invalid
        assertEquals(Strings.settingsBackupLegacyVersion(1), parsed.reason)
    }

    @Test
    fun activeTaskWithUnknownHarnessOrModeAndArchivedEntriesInV2BackupAreRejected() {
        val unknownHarness =
            """
            {
              "format": "zeta-settings",
              "version": 2,
              "settings": {
                "scheduledTasks": [
                  {
                    "name": "非法活跃任务",
                    "prompt": "跑",
                    "rule": {"kind": "daily", "time": "08:00"},
                    "backend": "r-1",
                    "harness": "claude",
                    "enabled": true,
                    "permissionMode": "bypassPermissions"
                  }
                ]
              }
            }
            """
                .trimIndent()
        val parsedUnknown = SettingsBackupCore.parse(unknownHarness) as ParsedBackup.Valid
        assertEquals(listOf(Schedules.KEY), parsedUnknown.skipped.map { it.key })
        assertTrue(parsedUnknown.values.isEmpty())

        // 即使携带合法 harness，显式标记 archived=true 的条目也不得被当作活跃任务/规则导入
        val archivedEntries =
            """
            {
              "format": "zeta-settings",
              "version": 2,
              "settings": {
                "scheduledTasks": [
                  {
                    "name": "归档任务",
                    "prompt": "旧任务",
                    "rule": {"kind": "daily", "time": "09:00"},
                    "backend": "r-1",
                    "harness": "agy",
                    "enabled": true,
                    "archived": true
                  }
                ],
                "notifyRules": [
                  {
                    "name": "归档规则",
                    "package": "com.example.mail",
                    "prompt": "旧规则",
                    "backend": "r-1",
                    "harness": "codex",
                    "enabled": true,
                    "archived": true
                  }
                ]
              }
            }
            """
                .trimIndent()
        val parsedArchived = SettingsBackupCore.parse(archivedEntries) as ParsedBackup.Valid
        assertEquals(
            setOf(Schedules.KEY, NotifyRules.KEY),
            parsedArchived.skipped.map { it.key }.toSet(),
        )
        assertTrue(parsedArchived.values.isEmpty())
    }

    @Test
    fun fullActiveQuotaWithPhoneLocalRoundTripsAndOverLimitIsRejected() {
        val activeTasks =
            (1..Schedules.MAX_TASKS).map { i ->
                """{"id":"old-t-$i","name":"活跃任务$i","prompt":"跑$i","rule":{"kind":"daily","time":"08:00"},"backend":"r-1","harness":"agy","enabled":true,"permissionMode":"auto"}"""
            }
        val phoneLocalTask =
            """{"id":"old-local-t","name":"本地任务","prompt":"本地","rule":{"kind":"daily","time":"10:00"}}"""

        val activeRules =
            (1..NotifyRules.MAX_RULES).map { i ->
                """{"id":"old-r-$i","name":"活跃规则$i","package":"com.example.app$i","prompt":"处理$i","backend":"r-1","harness":"codex","enabled":true,"permissionMode":"default"}"""
            }
        val phoneLocalRule =
            """{"id":"old-local-r","name":"本地规则","package":"com.example.local","prompt":"本地"}"""

        val backupJson =
            """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[${(activeTasks + phoneLocalTask).joinToString(",")}],"notifyRules":[${(activeRules + phoneLocalRule).joinToString(",")}]}}"""
        val parsed = SettingsBackupCore.parse(backupJson) as ParsedBackup.Valid
        assertTrue("满额活跃 + 本地项不应被跳过：${parsed.skipped}", parsed.skipped.isEmpty())
        val writes =
            SettingsBackupCore.writes(
                parsed,
                SettingsBackupCore.plan(parsed, emptyMap<String, Any?>()),
            )
        assertEquals(Schedules.MAX_TASKS, Schedules.decode(writes[Schedules.KEY] as String).size)
        assertEquals(
            NotifyRules.MAX_RULES,
            NotifyRules.decode(writes[NotifyRules.KEY] as String).size,
        )

        // 超过活跃上限仍须拒绝
        val tooManyTasks =
            (1..(Schedules.MAX_TASKS + 1)).map { i ->
                """{"name":"超限任务$i","prompt":"跑","rule":{"kind":"daily","time":"08:00"},"backend":"r-1","harness":"agy","enabled":true,"permissionMode":"auto"}"""
            }
        val overTasks =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[${tooManyTasks.joinToString(",")}]}}""",
            ) as ParsedBackup.Valid
        assertEquals(listOf(Schedules.KEY), overTasks.skipped.map { it.key })

        val tooManyRules =
            (1..(NotifyRules.MAX_RULES + 1)).map { i ->
                """{"name":"超限规则$i","package":"com.example.app$i","prompt":"跑","backend":"r-1","harness":"codex","enabled":true,"permissionMode":"default"}"""
            }
        val overRules =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"notifyRules":[${tooManyRules.joinToString(",")}]}}""",
            ) as ParsedBackup.Valid
        assertEquals(listOf(NotifyRules.KEY), overRules.skipped.map { it.key })
    }

    @Test
    fun parseRejectsOversizedPayloadInUtf8Bytes() {
        val asciiTooLarge = "a".repeat(SettingsBackupCore.MAX_BYTES + 1)
        val asciiResult = SettingsBackupCore.parse(asciiTooLarge) as ParsedBackup.Invalid
        assertEquals(Strings.settingsBackupTooLarge(), asciiResult.reason)

        // 字符数小于 MAX_BYTES，但 UTF-8 字节数超过上限
        val chinesePadding = "中".repeat(SettingsBackupCore.MAX_BYTES / 3 + 1)
        assertTrue(chinesePadding.length <= SettingsBackupCore.MAX_BYTES)
        val utf8TooLarge =
            """{"format":"zeta-settings","version":2,"app":"$chinesePadding","settings":{}}"""
        assertTrue(utf8TooLarge.length <= SettingsBackupCore.MAX_BYTES)
        assertTrue(utf8TooLarge.toByteArray(Charsets.UTF_8).size > SettingsBackupCore.MAX_BYTES)
        val utf8Result = SettingsBackupCore.parse(utf8TooLarge) as ParsedBackup.Invalid
        assertEquals(Strings.settingsBackupTooLarge(), utf8Result.reason)
    }

    @Test
    fun tasksAndRulesEnforceTotalArrayBounds() {
        fun phoneLocalTask(i: Int) =
            """{"name":"本地$i","prompt":"p","rule":{"kind":"daily","time":"09:00"}}"""
        fun phoneLocalRule(i: Int) = """{"name":"本地$i","package":"com.a","prompt":"p"}"""

        // 海量 isPhoneLocal 条目致总数组超上限被拒
        val tooManyLocalTasks =
            (1..(SettingsBackupCore.MAX_BACKUP_ARRAY_ITEMS + 1)).joinToString(
                ",",
                transform = ::phoneLocalTask,
            )
        val overLocalTasks =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[$tooManyLocalTasks]}}""",
            ) as ParsedBackup.Valid
        assertEquals(
            listOf(
                BackupSkip(
                    Schedules.KEY,
                    Strings.settingsBackupMaxItems(SettingsBackupCore.MAX_BACKUP_ARRAY_ITEMS),
                ),
            ),
            overLocalTasks.skipped,
        )

        val tooManyLocalRules =
            (1..(SettingsBackupCore.MAX_BACKUP_ARRAY_ITEMS + 1)).joinToString(
                ",",
                transform = ::phoneLocalRule,
            )
        val overLocalRules =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"notifyRules":[$tooManyLocalRules]}}""",
            ) as ParsedBackup.Valid
        assertEquals(
            listOf(
                BackupSkip(
                    NotifyRules.KEY,
                    Strings.settingsBackupMaxEntries(SettingsBackupCore.MAX_BACKUP_ARRAY_ITEMS),
                ),
            ),
            overLocalRules.skipped,
        )
    }
}
