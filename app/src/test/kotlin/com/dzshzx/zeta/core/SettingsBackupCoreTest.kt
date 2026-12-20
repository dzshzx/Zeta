package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.settings.SettingsBackup
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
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
                """{"format":"zeta-settings","version":1,"settings":{"scheduledTasks":[$tasks],"notifyRules":[$rules]}}""",
            ) as ParsedBackup.Valid
        fun task(name: String, backend: String) =
            """{"name":"$name","prompt":"检查","rule":{"kind":"daily","time":"09:00"}$backend}"""
        fun rule(name: String, backend: String) =
            """{"name":"$name","package":"com.example.app","prompt":"记下"$backend}"""
        val old = ""
        val local = ""","backend":"local""""
        val remote = ""","backend":"r-1""""

        // v0.8.33 的备份里，手机 Linux 的条目不写 backend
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
        // v1 备份无 harness 字段，迁入后以只读归档保留且不进活跃列表
        val rawTasks = writes[com.dzshzx.zeta.core.schedule.Schedules.KEY] as String
        assertTrue(com.dzshzx.zeta.core.schedule.Schedules.decode(rawTasks).isEmpty())
        assertEquals(
            listOf("远程"),
            com.dzshzx.zeta.core.schedule.Schedules.decodeArchivedTasks(rawTasks).map { it.name },
        )
        val rawRules = writes[com.dzshzx.zeta.core.notify.NotifyRules.KEY] as String
        assertTrue(com.dzshzx.zeta.core.notify.NotifyRules.decode(rawRules).isEmpty())
        assertEquals(
            listOf("远程"),
            com.dzshzx.zeta.core.notify.NotifyRules.decodeArchivedRules(rawRules).map { it.name },
        )

        // 一条能留的都没有时整项跳过，不拿空清单盖掉现有的
        val onlyOld = lists(task("旧", old), rule("旧", old))
        assertEquals(
            setOf(
                com.dzshzx.zeta.core.schedule.Schedules.KEY,
                com.dzshzx.zeta.core.notify.NotifyRules.KEY,
            ),
            onlyOld.skipped.map { it.key }.toSet(),
        )
        assertTrue(onlyOld.values.isEmpty())
    }

    @Test
    fun aBackupWithoutRemotePinsLeavesTheCurrentOnesAlone() {
        val legacy = "0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e"
        fun pins(list: String) =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":1,"settings":{"pinnedSessions":[$list]}}""",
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
    fun safV1ClaudeTasksAndRulesMigrateToArchivedReadOnlyWithoutPermissionRejection() {
        val raw =
            """
            {
              "format": "zeta-settings",
              "version": 1,
              "settings": {
                "scheduledTasks": [
                  {
                    "name": "历史 Claude 日报",
                    "prompt": "写日报",
                    "rule": {"kind": "daily", "time": "08:00"},
                    "backend": "r-1",
                    "enabled": true,
                    "permissionMode": "bypassPermissions"
                  }
                ],
                "notifyRules": [
                  {
                    "name": "历史 Claude 通知",
                    "package": "com.example.chat",
                    "prompt": "总结通知",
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
        val parsed = SettingsBackupCore.parse(raw) as ParsedBackup.Valid
        assertEquals(SettingsBackupCore.VERSION, parsed.version)
        assertEquals(emptyList<BackupSkip>(), parsed.skipped)
        val writes =
            SettingsBackupCore.writes(
                parsed,
                SettingsBackupCore.plan(parsed, emptyMap<String, Any?>()),
            )
        val rawTasks = writes[com.dzshzx.zeta.core.schedule.Schedules.KEY] as String
        assertTrue(
            "归档定时任务不得进入活跃列表",
            com.dzshzx.zeta.core.schedule.Schedules.decode(rawTasks).isEmpty(),
        )
        val task = com.dzshzx.zeta.core.schedule.Schedules.decodeArchivedTasks(rawTasks).single()
        assertEquals("claude", task.harness)
        assertTrue(task.archived)
        assertFalse(task.enabled)
        assertEquals("bypassPermissions", task.permissionMode)

        val rawRules = writes[com.dzshzx.zeta.core.notify.NotifyRules.KEY] as String
        assertTrue(
            "归档通知规则不得进入活跃列表",
            com.dzshzx.zeta.core.notify.NotifyRules.decode(rawRules).isEmpty(),
        )
        val rule = com.dzshzx.zeta.core.notify.NotifyRules.decodeArchivedRules(rawRules).single()
        assertEquals("claude", rule.harness)
        assertTrue(rule.archived)
        assertFalse(rule.enabled)
        assertEquals("bypassPermissions", rule.permissionMode)

        // v2 导出/再导入归档条目完整只读往返（不丢失、不激活）
        val reexported =
            SettingsBackupCore.export(
                prefs =
                    mapOf(
                        com.dzshzx.zeta.core.schedule.Schedules.KEY to rawTasks,
                        com.dzshzx.zeta.core.notify.NotifyRules.KEY to rawRules,
                    ),
                app = "test",
                exportedAt = "2026-12-20T10:00:00+08:00",
            )
        val reparsed = SettingsBackupCore.parse(reexported) as ParsedBackup.Valid
        assertEquals(emptyList<BackupSkip>(), reparsed.skipped)
        val rewrites =
            SettingsBackupCore.writes(
                reparsed,
                SettingsBackupCore.plan(reparsed, emptyMap<String, Any?>()),
            )
        val roundTripTask =
            com.dzshzx.zeta.core.schedule.Schedules.decodeArchivedTasks(
                    rewrites[com.dzshzx.zeta.core.schedule.Schedules.KEY] as String,
                )
                .single()
        assertEquals("claude", roundTripTask.harness)
        assertEquals("bypassPermissions", roundTripTask.permissionMode)
        assertTrue(roundTripTask.archived)
        assertFalse(roundTripTask.enabled)
        val roundTripRule =
            com.dzshzx.zeta.core.notify.NotifyRules.decodeArchivedRules(
                    rewrites[com.dzshzx.zeta.core.notify.NotifyRules.KEY] as String,
                )
                .single()
        assertEquals("claude", roundTripRule.harness)
        assertEquals("bypassPermissions", roundTripRule.permissionMode)
        assertTrue(roundTripRule.archived)
        assertFalse(roundTripRule.enabled)
    }

    @Test
    fun activeTaskWithUnknownHarnessOrModeInV2BackupIsRejected() {
        val raw =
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
        val parsed = SettingsBackupCore.parse(raw) as ParsedBackup.Valid
        assertEquals(
            listOf(com.dzshzx.zeta.core.schedule.Schedules.KEY),
            parsed.skipped.map { it.key },
        )
        assertTrue(parsed.values.isEmpty())
    }

    @Test
    fun fullActiveQuotaWithArchivedAndPhoneLocalRoundTripsAndReassignsArchivedRaw() {
        val activeTasks =
            (1..Schedules.MAX_TASKS).map { i ->
                """{"id":"old-t-$i","name":"活跃任务$i","prompt":"跑$i","rule":{"kind":"daily","time":"08:00"},"backend":"r-1","harness":"agy","enabled":true,"permissionMode":"auto"}"""
            }
        val archivedTask =
            """{"id":"old-arch-t","name":"归档任务","prompt":"旧任务","rule":{"kind":"daily","time":"09:00"},"backend":"r-1","harness":"claude","enabled":true,"archived":true,"allowAll":true,"permissionMode":"bypassPermissions","cwd":"/workspace/demo","model":"claude-opus-4-6"}"""
        val phoneLocalTask =
            """{"id":"old-local-t","name":"本地任务","prompt":"本地","rule":{"kind":"daily","time":"10:00"}}"""

        val activeRules =
            (1..NotifyRules.MAX_RULES).map { i ->
                """{"id":"old-r-$i","name":"活跃规则$i","package":"com.example.app$i","prompt":"处理$i","backend":"r-1","harness":"codex","enabled":true,"permissionMode":"default"}"""
            }
        val archivedRule =
            """{"id":"old-arch-r","name":"归档规则","package":"com.example.mail","prompt":"旧规则","backend":"r-1","harness":"claude","enabled":true,"archived":true,"allowAll":true,"permissionMode":"bypassPermissions","cwd":null,"model":null}"""
        val phoneLocalRule =
            """{"id":"old-local-r","name":"本地规则","package":"com.example.local","prompt":"本地"}"""

        val backupJson =
            """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[${(activeTasks + archivedTask + phoneLocalTask).joinToString(",")}],"notifyRules":[${(activeRules + archivedRule + phoneLocalRule).joinToString(",")}]}}"""
        val parsed = SettingsBackupCore.parse(backupJson) as ParsedBackup.Valid
        assertTrue("满额活跃 + 归档/本地项不应被跳过：${parsed.skipped}", parsed.skipped.isEmpty())
        val writes =
            SettingsBackupCore.writes(
                parsed,
                SettingsBackupCore.plan(parsed, emptyMap<String, Any?>()),
            )
        val rawTasks = writes[Schedules.KEY] as String
        assertEquals(Schedules.MAX_TASKS, Schedules.decode(rawTasks).size)
        val restoredArchTask = Schedules.decodeArchivedTasks(rawTasks).single()
        assertNotEquals("old-arch-t", restoredArchTask.id)
        assertEquals(JsonPrimitive(restoredArchTask.id), restoredArchTask.raw["id"])
        assertEquals(JsonPrimitive(false), restoredArchTask.raw["enabled"])
        assertEquals(JsonPrimitive(true), restoredArchTask.raw["archived"])
        assertFalse("归档 raw 必须剥离 allowAll", "allowAll" in restoredArchTask.raw)
        assertTrue(
            "归档 raw 应写入新 created 时间戳",
            (restoredArchTask.raw["created"] as JsonPrimitive).content.toLong() > 0L,
        )

        val rawRules = writes[NotifyRules.KEY] as String
        assertEquals(NotifyRules.MAX_RULES, NotifyRules.decode(rawRules).size)
        val restoredArchRule = NotifyRules.decodeArchivedRules(rawRules).single()
        assertNotEquals("old-arch-r", restoredArchRule.id)
        assertEquals(JsonPrimitive(restoredArchRule.id), restoredArchRule.raw["id"])
        assertEquals(JsonPrimitive(false), restoredArchRule.raw["enabled"])
        assertEquals(JsonPrimitive(true), restoredArchRule.raw["archived"])
        assertFalse("归档 raw 必须剥离 allowAll", "allowAll" in restoredArchRule.raw)
        assertTrue(
            "归档 raw 应写入新 created 时间戳",
            (restoredArchRule.raw["created"] as JsonPrimitive).content.toLong() > 0L,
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
    fun archivedItemValidationRejectsNonStringCwdModelAndBadFields() {
        fun parseTask(extraFields: String): ParsedBackup.Valid =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[{"name":"归档任务","prompt":"旧任务","rule":{"kind":"daily","time":"09:00"},"backend":"r-1","harness":"claude","archived":true,"enabled":false$extraFields}]}}""",
            ) as ParsedBackup.Valid

        fun parseRule(extraFields: String): ParsedBackup.Valid =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"notifyRules":[{"name":"归档规则","package":"com.example.mail","prompt":"旧规则","backend":"r-1","harness":"claude","archived":true,"enabled":false$extraFields}]}}""",
            ) as ParsedBackup.Valid

        val badCwdCases =
            listOf(
                ""","cwd":123""",
                ""","cwd":true""",
                ""","cwd":[]""",
                ""","cwd":"relative/path"""",
                ""","cwd":"/ok\nbad"""",
            )
        for (extra in badCwdCases) {
            val taskParsed = parseTask(extra)
            assertEquals(
                "task $extra 应被拒绝",
                listOf(Schedules.KEY),
                taskParsed.skipped.map { it.key },
            )
            assertTrue(
                taskParsed.skipped.single().reason.contains(Strings.scheduleCwdNotAbsolute()),
            )
            val ruleParsed = parseRule(extra)
            assertEquals(
                "rule $extra 应被拒绝",
                listOf(NotifyRules.KEY),
                ruleParsed.skipped.map { it.key },
            )
            assertTrue(
                ruleParsed.skipped.single().reason.contains(Strings.notifyProblemCwd()),
            )
        }

        val badModelCases =
            listOf(
                ""","model":456""",
                ""","model":false""",
                ""","model":{}""",
                ""","model":"bad model with space"""",
            )
        for (extra in badModelCases) {
            val taskParsed = parseTask(extra)
            assertEquals(
                "task $extra 应被拒绝",
                listOf(Schedules.KEY),
                taskParsed.skipped.map { it.key },
            )
            assertTrue(
                taskParsed.skipped.single().reason.contains(Strings.settingsBackupBadModel()),
            )
            val ruleParsed = parseRule(extra)
            assertEquals(
                "rule $extra 应被拒绝",
                listOf(NotifyRules.KEY),
                ruleParsed.skipped.map { it.key },
            )
            assertTrue(
                ruleParsed.skipped.single().reason.contains(Strings.settingsBackupBadModel()),
            )
        }

        val longName = "名".repeat(Schedules.MAX_NAME + 1)
        val longNameParsed =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[{"name":"$longName","prompt":"旧任务","rule":{"kind":"daily","time":"09:00"},"backend":"r-1","harness":"claude","archived":true,"enabled":false}]}}""",
            ) as ParsedBackup.Valid
        assertEquals(listOf(Schedules.KEY), longNameParsed.skipped.map { it.key })

        // null cwd/model 仍合法，且导出时 raw 字段剥离 allowAll
        val nullFieldsParsed = parseTask(""","cwd":null,"model":null,"allowAll":true""")
        assertTrue(nullFieldsParsed.skipped.isEmpty())
        val rawStr =
            SettingsBackupCore.writes(
                    nullFieldsParsed,
                    SettingsBackupCore.plan(nullFieldsParsed, emptyMap<String, Any?>()),
                )[Schedules.KEY]
                as String
        val encodedObj = Json.parseToJsonElement(rawStr)
        val firstObj = (encodedObj as kotlinx.serialization.json.JsonArray).single().jsonObject
        assertFalse("allowAll" in firstObj)
        assertEquals(false, firstObj["enabled"]!!.jsonPrimitive.boolean)
        assertEquals(true, firstObj["archived"]!!.jsonPrimitive.boolean)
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
    fun tasksAndRulesEnforceArchivedAndTotalArrayBoundsAndAllowMaxQuotaRoundTrip() {
        fun archivedTask(i: Int) =
            """{"name":"归档$i","prompt":"p","rule":{"kind":"daily","time":"09:00"},"backend":"r-1","harness":"claude","archived":true,"enabled":false}"""
        fun archivedRule(i: Int) =
            """{"name":"归档$i","package":"com.a","prompt":"p","backend":"r-1","harness":"claude","archived":true,"enabled":false}"""
        fun phoneLocalTask(i: Int) =
            """{"name":"本地$i","prompt":"p","rule":{"kind":"daily","time":"09:00"}}"""
        fun phoneLocalRule(i: Int) = """{"name":"本地$i","package":"com.a","prompt":"p"}"""

        // 归档条目超上限被拒
        val tooManyArchTasks =
            (1..(SettingsBackupCore.MAX_ARCHIVED_ITEMS + 1)).joinToString(
                ",",
                transform = ::archivedTask,
            )
        val overArchTasks =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[$tooManyArchTasks]}}""",
            ) as ParsedBackup.Valid
        assertEquals(
            listOf(
                BackupSkip(
                    Schedules.KEY,
                    Strings.settingsBackupMaxItems(SettingsBackupCore.MAX_ARCHIVED_ITEMS),
                ),
            ),
            overArchTasks.skipped,
        )

        val tooManyArchRules =
            (1..(SettingsBackupCore.MAX_ARCHIVED_ITEMS + 1)).joinToString(
                ",",
                transform = ::archivedRule,
            )
        val overArchRules =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":2,"settings":{"notifyRules":[$tooManyArchRules]}}""",
            ) as ParsedBackup.Valid
        assertEquals(
            listOf(
                BackupSkip(
                    NotifyRules.KEY,
                    Strings.settingsBackupMaxEntries(SettingsBackupCore.MAX_ARCHIVED_ITEMS),
                ),
            ),
            overArchRules.skipped,
        )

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

        // 满额活跃项 + 满额归档项仍可正常往返导入
        val activeTasks =
            (1..Schedules.MAX_TASKS).joinToString(",") { i ->
                """{"name":"活跃$i","prompt":"p","rule":{"kind":"daily","time":"08:00"},"backend":"r-1","harness":"agy","enabled":true,"permissionMode":"auto"}"""
            }
        val maxArchTasks =
            (1..SettingsBackupCore.MAX_ARCHIVED_ITEMS).joinToString(",", transform = ::archivedTask)
        val activeRules =
            (1..NotifyRules.MAX_RULES).joinToString(",") { i ->
                """{"name":"活跃$i","package":"com.a","prompt":"p","backend":"r-1","harness":"codex","enabled":true,"permissionMode":"default"}"""
            }
        val maxArchRules =
            (1..SettingsBackupCore.MAX_ARCHIVED_ITEMS).joinToString(",", transform = ::archivedRule)
        val fullBackup =
            """{"format":"zeta-settings","version":2,"settings":{"scheduledTasks":[$activeTasks,$maxArchTasks],"notifyRules":[$activeRules,$maxArchRules]}}"""
        assertTrue(fullBackup.toByteArray(Charsets.UTF_8).size <= SettingsBackupCore.MAX_BYTES)
        val parsed = SettingsBackupCore.parse(fullBackup) as ParsedBackup.Valid
        assertTrue("满额活跃 + 满额归档不应跳过：${parsed.skipped}", parsed.skipped.isEmpty())
        val writes =
            SettingsBackupCore.writes(
                parsed,
                SettingsBackupCore.plan(parsed, emptyMap<String, Any?>()),
            )
        val rawTasks = writes[Schedules.KEY] as String
        assertEquals(Schedules.MAX_TASKS, Schedules.decode(rawTasks).size)
        assertEquals(
            SettingsBackupCore.MAX_ARCHIVED_ITEMS,
            Schedules.decodeArchivedTasks(rawTasks).size,
        )
        val rawRules = writes[NotifyRules.KEY] as String
        assertEquals(NotifyRules.MAX_RULES, NotifyRules.decode(rawRules).size)
        assertEquals(
            SettingsBackupCore.MAX_ARCHIVED_ITEMS,
            NotifyRules.decodeArchivedRules(rawRules).size,
        )
    }
}
