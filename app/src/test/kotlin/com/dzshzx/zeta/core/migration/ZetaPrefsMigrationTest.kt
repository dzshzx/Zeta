package com.dzshzx.zeta.core.migration

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ParsedBackup
import com.dzshzx.zeta.core.SettingsBackupCore
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.schedule.Schedules
import java.io.File
import java.nio.file.Files
import java.nio.file.attribute.BasicFileAttributes
import java.nio.file.attribute.PosixFilePermissions
import java.security.MessageDigest
import javax.xml.parsers.DocumentBuilder
import javax.xml.parsers.DocumentBuilderFactory
import javax.xml.parsers.ParserConfigurationException
import javax.xml.parsers.SAXParser
import javax.xml.parsers.SAXParserFactory
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.xml.sax.EntityResolver
import org.xml.sax.InputSource
import org.xml.sax.SAXNotRecognizedException
import org.xml.sax.SAXNotSupportedException
import org.xml.sax.helpers.DefaultHandler

class ZetaPrefsMigrationTest {
    @get:Rule val tempDirRule = TestDir("zeta-prefs-migration-test")
    private val dir: File
        get() = tempDirRule.file

    private fun sha256(bytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }

    private fun sampleV1Xml(): String {
        val tasks =
            """[{"id":"t-implicit","name":"旧隐式任务","prompt":"每日巡检","rule":{"kind":"daily","time":"08:00"},"enabled":true,"newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-explicit","name":"旧显式Claude任务","prompt":"周报","rule":{"kind":"daily","time":"09:00"},"enabled":true,"harness":"claude","newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-agy","name":"AGY任务","prompt":"检查队列","rule":{"kind":"daily","time":"10:00"},"enabled":true,"harness":"agy","newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-codex","name":"Codex任务","prompt":"构建","rule":{"kind":"daily","time":"11:00"},"enabled":true,"harness":"codex","newSession":true,"created":1767225600000,"backend":"r-direct"}]"""
        val rules =
            """[{"id":"n-implicit","name":"旧隐式规则","package":"com.example.mail","appLabel":"邮件","prompt":"摘要：{text}","enabled":true,"created":1767225600000,"backend":"r-direct"},{"id":"n-agy","name":"AGY规则","package":"com.example.alert","appLabel":"告警","prompt":"排查：{title}","enabled":true,"harness":"agy","created":1767225600000,"backend":"r-direct"}]"""
        return SharedPrefsXmlCodec.encode(
                linkedMapOf(
                    "keepScreenOn" to PrefValue.BoolVal(false),
                    "interfaceScale" to PrefValue.FloatVal(0.95f),
                    "updateCheckedAt" to PrefValue.LongVal(1_767_225_600_000L),
                    "assistantHarness" to PrefValue.Str("claude"),
                    "mutedApps" to PrefValue.StringSetVal(listOf("com.example.music=allow")),
                    "scheduledTasks" to PrefValue.Str(tasks),
                    "notifyRules" to PrefValue.Str(rules),
                ),
            )
            .toString(Charsets.UTF_8)
    }

    @Test
    fun migratesRealHistoricalUpgradeV0735ZetaXml() {
        val fixture = File("../hub/settings/testdata/upgrade-v0.7.35/shared_prefs/zeta.xml")
        assertTrue("历史升级夹具不存在：${fixture.absolutePath}", fixture.isFile)
        val originalBytes = fixture.readBytes()

        val prefsDir = File(dir, "shared_prefs").apply { mkdirs() }
        val target = File(prefsDir, "zeta.xml").apply { writeBytes(originalBytes) }

        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(target))

        val backup = File(prefsDir, "zeta.xml${ZetaPrefsMigration.BACKUP_SUFFIX}")
        assertTrue("应生成不可变 .pre-v2.bak", backup.isFile)
        assertArrayEquals("备份字节必须与原文件完全一致", originalBytes, backup.readBytes())

        val parsed = SharedPrefsXmlCodec.parse(target.readBytes())
        assertEquals(PrefValue.IntVal(2), parsed[ZetaPrefsMigration.KEY_SCHEMA_VERSION])
        assertEquals(PrefValue.BoolVal(false), parsed["keepScreenOn"])

        val rawTasks =
            Json.parseToJsonElement((parsed["scheduledTasks"] as PrefValue.Str).value).jsonArray
        assertEquals(2, rawTasks.size)
        for (item in rawTasks) {
            val obj = item.jsonObject
            assertEquals(
                "历史无 harness 字段任务应显式标为 claude，绝不静默改 agy",
                "claude",
                obj["harness"]!!.jsonPrimitive.content,
            )
            assertFalse("旧 Claude 任务必须禁用", obj["enabled"]!!.jsonPrimitive.boolean)
            assertTrue("旧 Claude 任务必须归档", obj["archived"]!!.jsonPrimitive.boolean)
        }
    }

    @Test
    fun migratesV1XmlExplicitlyArchivingClaudeWhilePreservingAgyAndCodex() {
        val prefsDir = File(dir, "v1-full").apply { mkdirs() }
        val target = File(prefsDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }

        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(target))

        val parsed = SharedPrefsXmlCodec.parse(target.readBytes())
        assertEquals(PrefValue.IntVal(2), parsed[ZetaPrefsMigration.KEY_SCHEMA_VERSION])
        assertNull("旧 assistantHarness=claude 应清空为跟随主机默认", parsed["assistantHarness"])
        assertEquals(PrefValue.FloatVal(0.95f), parsed["interfaceScale"])
        assertEquals(
            PrefValue.StringSetVal(listOf("com.example.music=allow")),
            parsed["mutedApps"],
        )

        val rawTasksJson = (parsed["scheduledTasks"] as PrefValue.Str).value
        val activeTasks = Schedules.decode(rawTasksJson).associateBy { it.id }
        val archivedTasks = Schedules.decodeArchivedTasks(rawTasksJson).associateBy { it.id }
        assertFalse("归档任务不得进入活跃列表", "t-implicit" in activeTasks)
        assertFalse("归档任务不得进入活跃列表", "t-explicit" in activeTasks)
        assertEquals("claude", archivedTasks.getValue("t-implicit").harness)
        assertFalse(archivedTasks.getValue("t-implicit").enabled)
        assertTrue(archivedTasks.getValue("t-implicit").archived)

        assertEquals("claude", archivedTasks.getValue("t-explicit").harness)
        assertFalse(archivedTasks.getValue("t-explicit").enabled)
        assertTrue(archivedTasks.getValue("t-explicit").archived)

        assertEquals("agy", activeTasks.getValue("t-agy").harness)
        assertTrue(activeTasks.getValue("t-agy").enabled)

        assertEquals("codex", activeTasks.getValue("t-codex").harness)
        assertTrue(activeTasks.getValue("t-codex").enabled)

        val rawRulesJson = (parsed["notifyRules"] as PrefValue.Str).value
        val activeRules = NotifyRules.decode(rawRulesJson).associateBy { it.id }
        val archivedRules = NotifyRules.decodeArchivedRules(rawRulesJson).associateBy { it.id }
        assertFalse("归档规则不得进入活跃列表", "n-implicit" in activeRules)
        assertEquals("claude", archivedRules.getValue("n-implicit").harness)
        assertFalse(archivedRules.getValue("n-implicit").enabled)
        assertTrue(archivedRules.getValue("n-implicit").archived)

        assertEquals("agy", activeRules.getValue("n-agy").harness)
        assertTrue(activeRules.getValue("n-agy").enabled)
    }

    @Test
    fun crashRecoveryAtAllFourCheckpointsIsByteEquivalentAndNeverRollsBackWindowWrites() {
        val baselineDir = File(dir, "baseline").apply { mkdirs() }
        val baselineFile =
            File(baselineDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }
        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(baselineFile))
        val expectedBytes = baselineFile.readBytes()
        val expectedBackupBytes =
            File(baselineDir, "zeta.xml${ZetaPrefsMigration.BACKUP_SUFFIX}").readBytes()

        class SimulatedCrash : RuntimeException("simulated crash")

        // 点 1、2、4：中断后重启须与基线字节完全一致
        for (checkpoint in
            listOf(
                MigrationCheckpoint.AFTER_BACKUP,
                MigrationCheckpoint.AFTER_TEMP_WRITE,
                MigrationCheckpoint.BEFORE_COMMIT_LOG,
            )) {
            val caseDir = File(dir, "crash-${checkpoint.name.lowercase()}").apply { mkdirs() }
            val target =
                File(caseDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }

            assertThrows(SimulatedCrash::class.java) {
                ZetaPrefsMigration.migratePrefsFile(target) { cp ->
                    if (cp == checkpoint) throw SimulatedCrash()
                }
            }

            val recovery = ZetaPrefsMigration.migratePrefsFile(target)
            val expectedOutcome =
                if (checkpoint == MigrationCheckpoint.BEFORE_COMMIT_LOG) {
                    MigrationResult.RecoveredCommitted
                } else {
                    MigrationResult.Migrated
                }
            assertEquals("检查点 $checkpoint 恢复结果不符", expectedOutcome, recovery)
            assertArrayEquals("检查点 $checkpoint 恢复后应与基线字节等价", expectedBytes, target.readBytes())
            val backup = File(caseDir, "zeta.xml${ZetaPrefsMigration.BACKUP_SUFFIX}")
            assertArrayEquals("不可变备份应保持原始字节", expectedBackupBytes, backup.readBytes())
            assertFalse(
                "恢复后不应残留临时文件",
                File(caseDir, "zeta.xml${ZetaPrefsMigration.TEMP_SUFFIX}").exists(),
            )
        }

        // 点 3（AFTER_COMMIT_RENAME）：提交重命名后窗口期发生新写入，恢复前先核验 schemaVersion==2，绝不回滚新写入！
        val windowDir = File(dir, "crash-after-commit-window").apply { mkdirs() }
        val windowFile =
            File(windowDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }
        assertThrows(SimulatedCrash::class.java) {
            ZetaPrefsMigration.migratePrefsFile(windowFile) { cp ->
                if (cp == MigrationCheckpoint.AFTER_COMMIT_RENAME) throw SimulatedCrash()
            }
        }
        val windowEntries = SharedPrefsXmlCodec.parse(windowFile.readBytes())
        windowEntries["keepScreenOn"] = PrefValue.BoolVal(true)
        windowEntries["windowWriteMarker"] = PrefValue.Str("preserved-after-commit")
        val afterWindowBytes = SharedPrefsXmlCodec.encode(windowEntries)
        windowFile.writeBytes(afterWindowBytes)
        val windowInodeBefore =
            Files.readAttributes(windowFile.toPath(), BasicFileAttributes::class.java).fileKey()

        assertEquals(
            MigrationResult.RecoveredCommitted,
            ZetaPrefsMigration.migratePrefsFile(windowFile),
        )
        assertArrayEquals("已提交 v2 的窗口期新写入严禁被回滚", afterWindowBytes, windowFile.readBytes())
        val windowInodeAfter =
            Files.readAttributes(windowFile.toPath(), BasicFileAttributes::class.java).fileKey()
        assertEquals("已提交 v2 不应重写 zeta.xml（inode 须不变）", windowInodeBefore, windowInodeAfter)
    }

    @Test
    fun repeatedRunsAreIdempotentWithZeroRewriteAndUnchangedInodeMtime() {
        val prefsDir = File(dir, "idempotent").apply { mkdirs() }
        val target = File(prefsDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }
        val backup = File(prefsDir, "zeta.xml${ZetaPrefsMigration.BACKUP_SUFFIX}")

        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(target))
        val firstBytes = target.readBytes()
        val firstAttr = Files.readAttributes(target.toPath(), BasicFileAttributes::class.java)
        val firstBackupAttr = Files.readAttributes(backup.toPath(), BasicFileAttributes::class.java)

        repeat(2) { runIndex ->
            assertEquals(
                "第 ${runIndex + 2} 次运行应直接命中幂等快路径",
                MigrationResult.AlreadyUpToDate,
                ZetaPrefsMigration.migratePrefsFile(target),
            )
            assertArrayEquals(firstBytes, target.readBytes())
            val nextAttr = Files.readAttributes(target.toPath(), BasicFileAttributes::class.java)
            assertEquals("重复运行不应改变 zeta.xml inode", firstAttr.fileKey(), nextAttr.fileKey())
            assertEquals(
                "重复运行不应改变 zeta.xml mtime",
                firstAttr.lastModifiedTime(),
                nextAttr.lastModifiedTime(),
            )
            val nextBackupAttr =
                Files.readAttributes(backup.toPath(), BasicFileAttributes::class.java)
            assertEquals(
                "重复运行不应触碰 .pre-v2.bak inode",
                firstBackupAttr.fileKey(),
                nextBackupAttr.fileKey(),
            )
            assertEquals(
                "重复运行不应触碰 .pre-v2.bak mtime",
                firstBackupAttr.lastModifiedTime(),
                nextBackupAttr.lastModifiedTime(),
            )
        }
    }

    @Test
    fun failClosedOnCorruptedTruncatedHigherVersionAndReadOnlyDirWithoutModifyingOriginal() {
        val cases =
            listOf(
                "empty" to ByteArray(0),
                "truncated-xml" to "<map><string name=\"a\">unclosed".toByteArray(Charsets.UTF_8),
                "wrong-root" to
                    "<?xml version='1.0' encoding='utf-8'?><other />".toByteArray(Charsets.UTF_8),
                "future-v99" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf(
                            ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.IntVal(99),
                            "keepScreenOn" to PrefValue.BoolVal(true),
                        ),
                    ),
                "invalid-v0" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf(ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.IntVal(0)),
                    ),
                "wrong-version-type" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf(ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.Str("2")),
                    ),
                "corrupt-tasks-json" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf("scheduledTasks" to PrefValue.Str("[{\"id\":")),
                    ),
                "trailing-garbage-tasks-json" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf("scheduledTasks" to PrefValue.Str("[{\"id\":\"a\"}] garbage")),
                    ),
                "extra-bracket-tasks-json" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf("scheduledTasks" to PrefValue.Str("[{\"id\":\"a\"}]]")),
                    ),
                "spliced-tasks-json" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf("scheduledTasks" to PrefValue.Str("[{\"id\":\"a\"}][{\"id\":")),
                    ),
                "null-tasks-json" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf("scheduledTasks" to PrefValue.Str("null")),
                    ),
                "object-rules-json" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf("notifyRules" to PrefValue.Str("{}")),
                    ),
            )

        for ((name, rawBytes) in cases) {
            val caseDir = File(dir, "fail-$name").apply { mkdirs() }
            val target = File(caseDir, "zeta.xml").apply { writeBytes(rawBytes) }
            val beforeSha = sha256(target.readBytes())
            val beforeAttr = Files.readAttributes(target.toPath(), BasicFileAttributes::class.java)

            assertThrows("破坏输入 $name 必须 fail-closed 报错", MigrationException::class.java) {
                ZetaPrefsMigration.migratePrefsFile(target)
            }

            assertEquals("破坏输入 $name 不得改动原文件字节", beforeSha, sha256(target.readBytes()))
            val afterAttr = Files.readAttributes(target.toPath(), BasicFileAttributes::class.java)
            assertEquals("破坏输入 $name 不得改变原文件 inode", beforeAttr.fileKey(), afterAttr.fileKey())
            assertFalse(
                "破坏输入 $name 不应生成 .pre-v2.bak",
                File(caseDir, "zeta.xml${ZetaPrefsMigration.BACKUP_SUFFIX}").exists(),
            )
            assertFalse(
                "破坏输入 $name 不应残留 .v2.tmp",
                File(caseDir, "zeta.xml${ZetaPrefsMigration.TEMP_SUFFIX}").exists(),
            )
        }

        // 只读目录（0500）fail-closed 验证
        val roDir = File(dir, "readonly-0500").apply { mkdirs() }
        val roTarget = File(roDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }
        val roShaBefore = sha256(roTarget.readBytes())
        Files.setPosixFilePermissions(roDir.toPath(), PosixFilePermissions.fromString("r-x------"))
        try {
            assertThrows("只读目录必须 fail-closed 报错", MigrationException::class.java) {
                ZetaPrefsMigration.migratePrefsFile(roTarget)
            }
            assertEquals("只读目录失败后原文件字节不变", roShaBefore, sha256(roTarget.readBytes()))
        } finally {
            Files.setPosixFilePermissions(
                roDir.toPath(),
                PosixFilePermissions.fromString("rwx------"),
            )
        }
    }

    @Test
    fun safV1BackupUsesSameMigrationPipelineAndExportUsesVersion2() {
        val v1Backup =
            """
            {
              "format": "zeta-settings",
              "version": 1,
              "app": "0.8.35",
              "exportedAt": "2026-12-01T08:00:00+08:00",
              "settings": {
                "keepScreenOn": false,
                "assistantHarness": "claude",
                "scheduledTasks": [
                  {
                    "name": "旧无harness任务",
                    "prompt": "汇总",
                    "rule": {"kind": "daily", "time": "08:00"},
                    "enabled": true,
                    "backend": "r-1",
                    "permissionMode": "auto",
                    "newSession": true
                  },
                  {
                    "name": "旧显式Claude任务",
                    "prompt": "检查",
                    "rule": {"kind": "daily", "time": "09:00"},
                    "enabled": true,
                    "backend": "r-1",
                    "harness": "claude",
                    "permissionMode": "auto",
                    "newSession": true
                  },
                  {
                    "name": "AGY任务",
                    "prompt": "巡检",
                    "rule": {"kind": "daily", "time": "10:00"},
                    "enabled": true,
                    "backend": "r-1",
                    "harness": "agy",
                    "permissionMode": "auto",
                    "newSession": true
                  }
                ],
                "notifyRules": [
                  {
                    "name": "旧通知规则",
                    "package": "com.example.chat",
                    "appLabel": "消息",
                    "prompt": "整理：{text}",
                    "enabled": true,
                    "backend": "r-1",
                    "permissionMode": "default",
                    "cooldown": 5,
                    "dailyLimit": 20
                  },
                  {
                    "name": "Codex规则",
                    "package": "com.example.ops",
                    "appLabel": "运维",
                    "prompt": "分析：{title}",
                    "enabled": true,
                    "backend": "r-1",
                    "harness": "codex",
                    "permissionMode": "default",
                    "cooldown": 5,
                    "dailyLimit": 20
                  }
                ]
              }
            }
            """
                .trimIndent()

        val parsed = SettingsBackupCore.parse(v1Backup) as ParsedBackup.Valid
        assertEquals("v1 SAF 备份应经迁移管线升至 v2", SettingsBackupCore.VERSION, parsed.version)
        assertEquals(2, SettingsBackupCore.VERSION)
        assertTrue("合法 v1 SAF 备份不应出现跳过项：${parsed.skipped}", parsed.skipped.isEmpty())
        assertEquals(JsonNull, parsed.values["assistantHarness"])

        val writes =
            SettingsBackupCore.writes(
                parsed,
                SettingsBackupCore.plan(
                    parsed,
                    mapOf<String, Any?>("assistantHarness" to Harnesses.AGY),
                ),
            )
        assertNull("v1 assistantHarness=claude 迁为 null", writes["assistantHarness"])
        assertTrue("assistantHarness 键应出现在写回集合中", "assistantHarness" in writes)

        val rawRestoredTasks = writes[Schedules.KEY] as String
        val restoredTasks = Schedules.decode(rawRestoredTasks).associateBy { it.name }
        val restoredArchivedTasks =
            Schedules.decodeArchivedTasks(rawRestoredTasks).associateBy { it.name }
        assertFalse("归档任务不得进入活跃列表", "旧无harness任务" in restoredTasks)
        assertFalse("归档任务不得进入活跃列表", "旧显式Claude任务" in restoredTasks)
        assertEquals("claude", restoredArchivedTasks.getValue("旧无harness任务").harness)
        assertFalse(restoredArchivedTasks.getValue("旧无harness任务").enabled)
        assertTrue(restoredArchivedTasks.getValue("旧无harness任务").archived)

        assertEquals("claude", restoredArchivedTasks.getValue("旧显式Claude任务").harness)
        assertFalse(restoredArchivedTasks.getValue("旧显式Claude任务").enabled)
        assertTrue(restoredArchivedTasks.getValue("旧显式Claude任务").archived)

        assertEquals(Harnesses.AGY, restoredTasks.getValue("AGY任务").harness)
        assertTrue(restoredTasks.getValue("AGY任务").enabled)

        val rawRestoredRules = writes[NotifyRules.KEY] as String
        val restoredRules = NotifyRules.decode(rawRestoredRules).associateBy { it.name }
        val restoredArchivedRules =
            NotifyRules.decodeArchivedRules(rawRestoredRules).associateBy { it.name }
        assertFalse("归档规则不得进入活跃列表", "旧通知规则" in restoredRules)
        assertEquals("claude", restoredArchivedRules.getValue("旧通知规则").harness)
        assertFalse(restoredArchivedRules.getValue("旧通知规则").enabled)
        assertTrue(restoredArchivedRules.getValue("旧通知规则").archived)

        assertEquals(Harnesses.CODEX, restoredRules.getValue("Codex规则").harness)
        assertTrue(restoredRules.getValue("Codex规则").enabled)

        // 导出版本升至 VERSION = 2 且高版本 v99 拒绝
        val exported =
            SettingsBackupCore.export(
                prefs =
                    mapOf(
                        Schedules.KEY to writes[Schedules.KEY],
                        NotifyRules.KEY to writes[NotifyRules.KEY],
                    ),
                app = "0.9.0",
                exportedAt = "2026-12-20T09:30:00+08:00",
            )
        val exportedRoot = Json.parseToJsonElement(exported).jsonObject
        assertEquals(2, exportedRoot["version"]!!.jsonPrimitive.int)
        val futureInvalid =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":99,"settings":{}}""",
            )
        assertTrue(futureInvalid is ParsedBackup.Invalid)
        assertNotEquals(SettingsBackupCore.VERSION, 1)
    }

    @Test
    fun xmlCodecToleratesUnsupportedXIncludeFactoryLikeAndroidArt() {
        val delegate = DocumentBuilderFactory.newInstance()
        val artLikeFactory =
            object : DocumentBuilderFactory() {
                override fun newDocumentBuilder(): DocumentBuilder = delegate.newDocumentBuilder()

                override fun setAttribute(name: String?, value: Any?) =
                    delegate.setAttribute(name, value)

                override fun getAttribute(name: String?): Any? = delegate.getAttribute(name)

                override fun setFeature(name: String?, value: Boolean) =
                    delegate.setFeature(name, value)

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)

                override fun setXIncludeAware(state: Boolean) {
                    throw UnsupportedOperationException(
                        "This parser does not support specification \"Unknown\" version \"0.0\"",
                    )
                }

                override fun setExpandEntityReferences(expandEntityRef: Boolean) {
                    throw UnsupportedOperationException("expandEntityReferences unsupported")
                }
            }
        val xml =
            """
            |<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
            |<map>
            |    <int name="schemaVersion" value="2" />
            |    <string name="cwd">/workspace</string>
            |</map>
            """
                .trimMargin()
                .toByteArray(Charsets.UTF_8)

        val parsed = SharedPrefsXmlCodec.parse(xml, factoryProvider = { artLikeFactory })
        assertEquals(PrefValue.IntVal(2), parsed["schemaVersion"])
        assertEquals(PrefValue.Str("/workspace"), parsed["cwd"])
    }

    @Test
    fun parseRejectsDoctypeAndExternalEntitiesWithAndWithoutDisallowDoctypeFeature() {
        val validXml =
            """
            |<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
            |<map>
            |    <!-- <!DOCTYPE comment should be allowed -->
            |    <int name="schemaVersion" value="2" />
            |    <string name="note">&lt;!DOCTYPE html&gt; &amp; 中文</string>
            |</map>
            """
                .trimMargin()
                .toByteArray(Charsets.UTF_8)

        val doctypeCases =
            listOf(
                "internal-dtd-unused" to
                    """<!DOCTYPE map [ <!ENTITY xxe "pwn"> ]><map><int name="schemaVersion" value="2" /></map>""",
                "internal-dtd-expanded" to
                    """<!DOCTYPE map [ <!ENTITY xxe "pwn"> ]><map><int name="schemaVersion" value="2" /><string name="leak">&xxe;</string></map>""",
                "external-dtd-system" to
                    """<!DOCTYPE map SYSTEM "file:///etc/hosts"><map><int name="schemaVersion" value="2" /></map>""",
                "external-entity-ref" to
                    """<!DOCTYPE map [ <!ENTITY ext SYSTEM "file:///etc/hosts"> ]><map><int name="schemaVersion" value="2" /><string name="leak">&ext;</string></map>""",
                "external-param-entity" to
                    """<!DOCTYPE map [ <!ENTITY % pe SYSTEM "file:///etc/hosts"> %pe; ]><map><int name="schemaVersion" value="2" /></map>""",
                "comment-prefixed-doctype" to
                    "\n<!-- leading -->\n<!DOCTYPE map SYSTEM \"file:///etc/hosts\"><map><int name=\"schemaVersion\" value=\"2\" /></map>",
            )

        // 1. 支持 disallow-doctype-decl 的 DOM 工厂（JVM 默认 Xerces）
        val validDefault = SharedPrefsXmlCodec.parse(validXml)
        assertEquals(PrefValue.IntVal(2), validDefault["schemaVersion"])
        assertEquals(PrefValue.Str("<!DOCTYPE html> & 中文"), validDefault["note"])
        assertEquals(2, SharedPrefsXmlCodec.scanSchemaVersionFast(validXml))
        for ((name, xml) in doctypeCases) {
            val bytes = xml.toByteArray(Charsets.UTF_8)
            assertThrows(
                "受支持 disallow-doctype-decl 时 $name 必须抛 MigrationException",
                MigrationException::class.java,
            ) {
                SharedPrefsXmlCodec.parse(bytes)
            }
            assertNull(
                "快路径扫描器对 $name 必须返回 null",
                SharedPrefsXmlCodec.scanSchemaVersionFast(bytes),
            )
        }

        // 2. 不支持 disallow-doctype-decl / load-external-dtd / external-*-entities 的 DOM 工厂
        // （模拟 Android ART org.apache.harmony.xml.parsers.DocumentBuilderFactoryImpl）
        fun artLikeDomFactory(): DocumentBuilderFactory {
            val delegate = DocumentBuilderFactory.newInstance()
            return object : DocumentBuilderFactory() {
                override fun newDocumentBuilder(): DocumentBuilder = delegate.newDocumentBuilder()

                override fun setAttribute(name: String?, value: Any?) =
                    delegate.setAttribute(name, value)

                override fun getAttribute(name: String?): Any? = delegate.getAttribute(name)

                override fun setFeature(name: String?, value: Boolean) {
                    if (
                        name in
                            setOf(
                                javax.xml.XMLConstants.FEATURE_SECURE_PROCESSING,
                                "http://apache.org/xml/features/disallow-doctype-decl",
                                "http://apache.org/xml/features/nonvalidating/load-external-dtd",
                                "http://xml.org/sax/features/external-general-entities",
                                "http://xml.org/sax/features/external-parameter-entities",
                            )
                    ) {
                        throw ParserConfigurationException(name)
                    }
                    delegate.setFeature(name, value)
                }

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)

                override fun setXIncludeAware(state: Boolean) {
                    throw UnsupportedOperationException("xinclude unsupported on ART")
                }
            }
        }

        fun artLikeSaxFactory(): SAXParserFactory {
            val delegate = SAXParserFactory.newInstance()
            return object : SAXParserFactory() {
                override fun newSAXParser(): SAXParser = delegate.newSAXParser()

                override fun setFeature(name: String?, value: Boolean) {
                    if (
                        name in
                            setOf(
                                javax.xml.XMLConstants.FEATURE_SECURE_PROCESSING,
                                "http://apache.org/xml/features/disallow-doctype-decl",
                                "http://apache.org/xml/features/nonvalidating/load-external-dtd",
                            )
                    ) {
                        throw SAXNotRecognizedException(name)
                    }
                    delegate.setFeature(name, value)
                }

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)

                override fun setXIncludeAware(state: Boolean) {
                    throw UnsupportedOperationException("xinclude unsupported on ART")
                }
            }
        }

        val validArt =
            SharedPrefsXmlCodec.parse(
                validXml,
                factoryProvider = ::artLikeDomFactory,
                saxFactoryProvider = ::artLikeSaxFactory,
            )
        assertEquals(PrefValue.IntVal(2), validArt["schemaVersion"])
        assertEquals(PrefValue.Str("<!DOCTYPE html> & 中文"), validArt["note"])

        for ((name, xml) in doctypeCases) {
            val bytes = xml.toByteArray(Charsets.UTF_8)
            assertThrows(
                "不支持 disallow-doctype-decl 的 ART 工厂对 $name 必须 fail-closed",
                MigrationException::class.java,
            ) {
                SharedPrefsXmlCodec.parse(
                    bytes,
                    factoryProvider = ::artLikeDomFactory,
                    saxFactoryProvider = ::artLikeSaxFactory,
                )
            }
        }

        // 3. DOM 不支持 disallow-doctype-decl 且 SAX 同时不支持 disallow-doctype-decl 与 lexical-handler 时直接
        // fail-closed
        fun blindSaxFactory(): SAXParserFactory {
            val delegate = SAXParserFactory.newInstance()
            return object : SAXParserFactory() {
                override fun newSAXParser(): SAXParser {
                    val inner = delegate.newSAXParser()
                    return object : SAXParser() {
                        @Deprecated("Deprecated in Java") override fun getParser() = inner.parser

                        override fun getXMLReader() = inner.xmlReader

                        override fun isNamespaceAware() = inner.isNamespaceAware

                        override fun isValidating() = inner.isValidating

                        override fun setProperty(name: String?, value: Any?) {
                            if (name == "http://xml.org/sax/properties/lexical-handler") {
                                throw SAXNotRecognizedException(name)
                            }
                            inner.setProperty(name, value)
                        }

                        override fun getProperty(name: String?) = inner.getProperty(name)
                    }
                }

                override fun setFeature(name: String?, value: Boolean) {
                    if (name == "http://apache.org/xml/features/disallow-doctype-decl") {
                        throw SAXNotSupportedException(name)
                    }
                    delegate.setFeature(name, value)
                }

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)
            }
        }
        assertThrows(
            "DOM 无 disallow-doctype-decl 且 SAX 无 DTD 防护时必须 fail-closed 拒绝",
            MigrationException::class.java,
        ) {
            SharedPrefsXmlCodec.parse(
                validXml,
                factoryProvider = ::artLikeDomFactory,
                saxFactoryProvider = ::blindSaxFactory,
            )
        }

        // 4. 即使前置 SAX 被绕过/放行，DOM 解析后的 doc.doctype != null 检查仍须独立拦截
        fun noopSaxFactory(): SAXParserFactory {
            val delegate = SAXParserFactory.newInstance()
            return object : SAXParserFactory() {
                override fun newSAXParser(): SAXParser {
                    val inner = delegate.newSAXParser()
                    return object : SAXParser() {
                        @Deprecated("Deprecated in Java") override fun getParser() = inner.parser

                        override fun getXMLReader() = inner.xmlReader

                        override fun isNamespaceAware() = inner.isNamespaceAware

                        override fun isValidating() = inner.isValidating

                        override fun setProperty(name: String?, value: Any?) {}

                        override fun getProperty(name: String?) = inner.getProperty(name)

                        override fun parse(isInput: java.io.InputStream?, dh: DefaultHandler?) {
                            // 模拟异常/损坏的 SAX 预检未抛出异常
                        }
                    }
                }

                override fun setFeature(name: String?, value: Boolean) = Unit

                override fun getFeature(name: String?): Boolean = true
            }
        }
        assertThrows(
            "SAX 预检放行时 doc.doctype != null 防线仍必须独立拒绝内部 DTD",
            MigrationException::class.java,
        ) {
            SharedPrefsXmlCodec.parse(
                doctypeCases.first().second.toByteArray(Charsets.UTF_8),
                factoryProvider = ::artLikeDomFactory,
                saxFactoryProvider = ::noopSaxFactory,
            )
        }

        // 5. EntityResolver 必须始终挂载并阻断任何外部实体解析回调
        var resolverInvoked = false
        val resolverTriggeringFactory =
            object : DocumentBuilderFactory() {
                private val delegate = DocumentBuilderFactory.newInstance()

                override fun newDocumentBuilder(): DocumentBuilder {
                    val inner = delegate.newDocumentBuilder()
                    return object : DocumentBuilder() {
                        private var resolver: EntityResolver? = null

                        override fun parse(input: InputSource?): org.w3c.dom.Document {
                            resolverInvoked = true
                            val r = resolver ?: error("EntityResolver 未挂载")
                            r.resolveEntity(null, "file:///etc/hosts")
                            error("EntityResolver 必须抛异常阻断外部实体")
                        }

                        override fun isNamespaceAware() = inner.isNamespaceAware

                        override fun isValidating() = inner.isValidating

                        override fun setEntityResolver(er: EntityResolver?) {
                            resolver = er
                            inner.setEntityResolver(er)
                        }

                        override fun setErrorHandler(eh: org.xml.sax.ErrorHandler?) =
                            inner.setErrorHandler(eh)

                        override fun newDocument() = inner.newDocument()

                        override fun getDOMImplementation() = inner.domImplementation
                    }
                }

                override fun setAttribute(name: String?, value: Any?) =
                    delegate.setAttribute(name, value)

                override fun getAttribute(name: String?): Any? = delegate.getAttribute(name)

                override fun setFeature(name: String?, value: Boolean) =
                    delegate.setFeature(name, value)

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)
            }
        assertThrows(
            "触发 EntityResolver 时必须抛 MigrationException 阻断外部 I/O",
            MigrationException::class.java,
        ) {
            SharedPrefsXmlCodec.parse(validXml, factoryProvider = { resolverTriggeringFactory })
        }
        assertTrue("DocumentBuilder 必须已挂载并触发 fail-closed EntityResolver", resolverInvoked)
    }

    @Test
    fun fastPathStreamingScannerValidatesStructureFailClosedAndToleratesArtFactory() {
        val delegate = javax.xml.parsers.SAXParserFactory.newInstance()
        val artLikeSaxFactory =
            object : javax.xml.parsers.SAXParserFactory() {
                override fun newSAXParser() = delegate.newSAXParser()

                override fun setFeature(name: String?, value: Boolean) =
                    delegate.setFeature(name, value)

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)

                override fun setXIncludeAware(state: Boolean) {
                    throw UnsupportedOperationException("xinclude unsupported on ART Expat")
                }
            }
        val validV2 =
            SharedPrefsXmlCodec.encode(
                linkedMapOf(
                    ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.IntVal(2),
                    "cwd" to PrefValue.Str("/workspace"),
                    "mutedApps" to PrefValue.StringSetVal(listOf("a=allow")),
                ),
            )
        assertEquals(
            2,
            SharedPrefsXmlCodec.scanSchemaVersionFast(validV2) { artLikeSaxFactory },
        )
        assertNull(
            "截断 XML 必须回退严格解析",
            SharedPrefsXmlCodec.scanSchemaVersionFast(
                "<map><int name=\"schemaVersion\" value=\"2\" />".toByteArray(Charsets.UTF_8),
            ),
        )
        assertNull(
            "非 <map> 根元素必须回退严格解析",
            SharedPrefsXmlCodec.scanSchemaVersionFast(
                "<other><int name=\"schemaVersion\" value=\"2\" /></other>"
                    .toByteArray(Charsets.UTF_8),
            ),
        )
        assertNull(
            "错误 schemaVersion 类型必须回退严格解析",
            SharedPrefsXmlCodec.scanSchemaVersionFast(
                SharedPrefsXmlCodec.encode(
                    linkedMapOf(ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.Str("2")),
                ),
            ),
        )
        assertNull(
            "缺失 name 属性的条目必须回退严格解析",
            SharedPrefsXmlCodec.scanSchemaVersionFast(
                "<map><int name=\"schemaVersion\" value=\"2\" /><string>oops</string></map>"
                    .toByteArray(Charsets.UTF_8),
            ),
        )
        assertNull(
            "非法 int 属性必须回退严格解析",
            SharedPrefsXmlCodec.scanSchemaVersionFast(
                "<map><int name=\"schemaVersion\" value=\"2\" /><int name=\"n\" value=\"bad\" /></map>"
                    .toByteArray(Charsets.UTF_8),
            ),
        )

        // 即使 .v2.committed 已存在，zeta.xml 损坏/截断/高版本仍必须 fail-closed 报错且字节不变
        val badCases =
            listOf(
                "truncated" to
                    "<map><int name=\"schemaVersion\" value=\"2\"".toByteArray(Charsets.UTF_8),
                "future-v99" to
                    SharedPrefsXmlCodec.encode(
                        linkedMapOf(ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.IntVal(99)),
                    ),
                "corrupt-entry" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><int name=\"n\" value=\"bad\" /></map>"
                        .toByteArray(Charsets.UTF_8),
            )
        for ((name, badBytes) in badCases) {
            val caseDir = File(dir, "committed-bad-$name").apply { mkdirs() }
            val target = File(caseDir, "zeta.xml").apply { writeBytes(badBytes) }
            File(caseDir, "zeta.xml${ZetaPrefsMigration.COMMIT_LOG_SUFFIX}")
                .writeText("schemaVersion=2\n", Charsets.UTF_8)
            val beforeSha = sha256(badBytes)

            assertThrows(
                "有 .v2.committed 时破坏输入 $name 仍须 fail-closed",
                MigrationException::class.java,
            ) {
                ZetaPrefsMigration.migratePrefsFile(target)
            }
            assertEquals(beforeSha, sha256(target.readBytes()))
        }

        // .v2.committed 内容不是 schemaVersion=2 时不走稳态快路径，应正常执行迁移/恢复
        val tamperedDir = File(dir, "committed-tampered").apply { mkdirs() }
        val tamperedTarget =
            File(tamperedDir, "zeta.xml").apply { writeText(sampleV1Xml(), Charsets.UTF_8) }
        File(tamperedDir, "zeta.xml${ZetaPrefsMigration.COMMIT_LOG_SUFFIX}")
            .writeText("schemaVersion=1\n", Charsets.UTF_8)
        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(tamperedTarget))
        assertEquals(
            PrefValue.IntVal(2),
            SharedPrefsXmlCodec.parse(tamperedTarget.readBytes())[
                    ZetaPrefsMigration.KEY_SCHEMA_VERSION,
                ],
        )
    }

    @Test
    fun fastPathStreamingScannerRejectsPiCdataScalarTextAndFallsBackWithoutSecurityFeature() {
        val rejectedXmlCases =
            listOf(
                "processing-instruction" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><?pi data?></map>",
                "cdata-in-string" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><string name=\"s\"><![CDATA[raw]]></string></map>",
                "scalar-int-text" to "<map><int name=\"schemaVersion\" value=\"2\">bad</int></map>",
                "scalar-long-text" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><long name=\"l\" value=\"1\">bad</long></map>",
                "scalar-boolean-text" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><boolean name=\"b\" value=\"true\">bad</boolean></map>",
                "scalar-null-text" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><null name=\"n\">bad</null></map>",
                "set-direct-text" to
                    "<map><int name=\"schemaVersion\" value=\"2\" /><set name=\"s\"><string>a</string>bad</set></map>",
            )
        for ((name, xml) in rejectedXmlCases) {
            assertNull(
                "快路径扫描器必须拒绝 $name 并回退严格 DOM 解析",
                SharedPrefsXmlCodec.scanSchemaVersionFast(xml.toByteArray(Charsets.UTF_8)),
            )
        }

        val validV2 =
            SharedPrefsXmlCodec.encode(
                linkedMapOf(ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.IntVal(2)),
            )
        val delegate = javax.xml.parsers.SAXParserFactory.newInstance()
        val noDoctypeFeatureFactory =
            object : javax.xml.parsers.SAXParserFactory() {
                override fun newSAXParser() = delegate.newSAXParser()

                override fun setFeature(name: String?, value: Boolean) {
                    if (name == "http://apache.org/xml/features/disallow-doctype-decl") {
                        throw org.xml.sax.SAXNotSupportedException(
                            "disallow-doctype-decl unsupported",
                        )
                    }
                    delegate.setFeature(name, value)
                }

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)
            }
        assertEquals(
            "仅 disallow-doctype-decl 失败但 lexical-handler 成功时应继续走快检",
            2,
            SharedPrefsXmlCodec.scanSchemaVersionFast(validV2) { noDoctypeFeatureFactory },
        )
        val doctypeXml =
            """<!DOCTYPE map [<!ENTITY x "y">]><map><int name="schemaVersion" value="2" /></map>"""
                .toByteArray(Charsets.UTF_8)
        assertNull(
            "即使 disallow-doctype-decl 不支持，挂载 lexical-handler 后遇 <!DOCTYPE 仍须拒绝",
            SharedPrefsXmlCodec.scanSchemaVersionFast(doctypeXml) { noDoctypeFeatureFactory },
        )

        val noLexicalHandlerFactory =
            object : javax.xml.parsers.SAXParserFactory() {
                override fun newSAXParser(): javax.xml.parsers.SAXParser {
                    val inner = delegate.newSAXParser()
                    return object : javax.xml.parsers.SAXParser() {
                        @Deprecated("Deprecated in Java") override fun getParser() = inner.parser

                        override fun getXMLReader() = inner.xmlReader

                        override fun isNamespaceAware() = inner.isNamespaceAware

                        override fun isValidating() = inner.isValidating

                        override fun setProperty(name: String?, value: Any?) {
                            if (name == "http://xml.org/sax/properties/lexical-handler") {
                                throw org.xml.sax.SAXNotRecognizedException(
                                    "lexical-handler unsupported",
                                )
                            }
                            inner.setProperty(name, value)
                        }

                        override fun getProperty(name: String?) = inner.getProperty(name)
                    }
                }

                override fun setFeature(name: String?, value: Boolean) =
                    delegate.setFeature(name, value)

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)
            }
        assertNull(
            "lexical-handler 注册失败时必须直接回退 DOM 严格解析",
            SharedPrefsXmlCodec.scanSchemaVersionFast(validV2) { noLexicalHandlerFactory },
        )

        val neitherSecurityFactory =
            object : javax.xml.parsers.SAXParserFactory() {
                override fun newSAXParser(): javax.xml.parsers.SAXParser {
                    val inner = delegate.newSAXParser()
                    return object : javax.xml.parsers.SAXParser() {
                        @Deprecated("Deprecated in Java") override fun getParser() = inner.parser

                        override fun getXMLReader() = inner.xmlReader

                        override fun isNamespaceAware() = inner.isNamespaceAware

                        override fun isValidating() = inner.isValidating

                        override fun setProperty(name: String?, value: Any?) {
                            if (name == "http://xml.org/sax/properties/lexical-handler") {
                                throw org.xml.sax.SAXNotRecognizedException(
                                    "lexical-handler unsupported",
                                )
                            }
                            inner.setProperty(name, value)
                        }

                        override fun getProperty(name: String?) = inner.getProperty(name)
                    }
                }

                override fun setFeature(name: String?, value: Boolean) {
                    if (name == "http://apache.org/xml/features/disallow-doctype-decl") {
                        throw org.xml.sax.SAXNotSupportedException(
                            "disallow-doctype-decl unsupported",
                        )
                    }
                    delegate.setFeature(name, value)
                }

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)
            }
        assertNull(
            "disallow-doctype-decl 与 lexical-handler 皆失败时必须安全回退 null",
            SharedPrefsXmlCodec.scanSchemaVersionFast(validV2) { neitherSecurityFactory },
        )
    }

    @Test
    fun migratesLegacyClaudeHarnessCaseInsensitively() {
        val prefsDir = File(dir, "case-insensitive-claude").apply { mkdirs() }
        val tasks =
            """[{"id":"t-cap","name":"大写首字母","prompt":"p","rule":{"kind":"daily","time":"08:00"},"enabled":true,"harness":"Claude","newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-upper","name":"全大写带空格","prompt":"p","rule":{"kind":"daily","time":"09:00"},"enabled":true,"harness":" CLAUDE ","newSession":true,"created":1767225600000,"backend":"r-direct"}]"""
        val rules =
            """[{"id":"n-cap","name":"规则大写","package":"com.example.mail","appLabel":"邮件","prompt":"{text}","enabled":true,"harness":"Claude","created":1767225600000,"backend":"r-direct"}]"""
        val target = File(prefsDir, "zeta.xml")
        target.writeBytes(
            SharedPrefsXmlCodec.encode(
                linkedMapOf(
                    "assistantHarness" to PrefValue.Str(" Claude "),
                    "scheduledTasks" to PrefValue.Str(tasks),
                    "notifyRules" to PrefValue.Str(rules),
                ),
            ),
        )

        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(target))
        val parsed = SharedPrefsXmlCodec.parse(target.readBytes())
        assertNull("大小写混合 assistantHarness=Claude 应清空", parsed["assistantHarness"])

        val rawMigratedTasks = (parsed["scheduledTasks"] as PrefValue.Str).value
        assertTrue(Schedules.decode(rawMigratedTasks).isEmpty())
        val migratedTasks = Schedules.decodeArchivedTasks(rawMigratedTasks).associateBy { it.id }
        for (id in listOf("t-cap", "t-upper")) {
            assertEquals("claude", migratedTasks.getValue(id).harness)
            assertFalse(migratedTasks.getValue(id).enabled)
            assertTrue(migratedTasks.getValue(id).archived)
        }
        val rawMigratedRules = (parsed["notifyRules"] as PrefValue.Str).value
        assertTrue(NotifyRules.decode(rawMigratedRules).isEmpty())
        val migratedRule = NotifyRules.decodeArchivedRules(rawMigratedRules).single()
        assertEquals("claude", migratedRule.harness)
        assertFalse(migratedRule.enabled)
        assertTrue(migratedRule.archived)

        val backupSettings =
            Json.parseToJsonElement(
                    """{"assistantHarness":"Claude","scheduledTasks":[{"id":"b1","harness":"CLAUDE","enabled":true}],"notifyRules":[{"id":"b2","harness":" Claude ","enabled":true}]}""",
                )
                .jsonObject
        val migratedBackup = ZetaPrefsMigration.migrateBackupSettingsV1ToV2(backupSettings)
        assertEquals(JsonNull, migratedBackup["assistantHarness"])
        val bTask = migratedBackup["scheduledTasks"]!!.jsonArray.single().jsonObject
        assertEquals("claude", bTask["harness"]!!.jsonPrimitive.content)
        assertFalse(bTask["enabled"]!!.jsonPrimitive.boolean)
        assertTrue(bTask["archived"]!!.jsonPrimitive.boolean)
        val bRule = migratedBackup["notifyRules"]!!.jsonArray.single().jsonObject
        assertEquals("claude", bRule["harness"]!!.jsonPrimitive.content)
        assertFalse(bRule["enabled"]!!.jsonPrimitive.boolean)
        assertTrue(bRule["archived"]!!.jsonPrimitive.boolean)
    }

    @Test
    fun blankAutomationListsNormalizeToEmptyArrayWhileInvalidJsonStillFailsClosed() {
        val prefsDir = File(dir, "blank-lists").apply { mkdirs() }
        val target = File(prefsDir, "zeta.xml")
        target.writeBytes(
            SharedPrefsXmlCodec.encode(
                linkedMapOf(
                    "scheduledTasks" to PrefValue.Str("   \n\t "),
                    "notifyRules" to PrefValue.Str(""),
                ),
            ),
        )

        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(target))
        val parsed = SharedPrefsXmlCodec.parse(target.readBytes())
        assertEquals(PrefValue.IntVal(2), parsed[ZetaPrefsMigration.KEY_SCHEMA_VERSION])
        assertEquals(PrefValue.Str("[]"), parsed["scheduledTasks"])
        assertEquals(PrefValue.Str("[]"), parsed["notifyRules"])

        // 非空非法 JSON 仍严格 fail-closed 报错
        val badDir = File(dir, "bad-nonblank").apply { mkdirs() }
        val badTarget = File(badDir, "zeta.xml")
        badTarget.writeBytes(
            SharedPrefsXmlCodec.encode(
                linkedMapOf("scheduledTasks" to PrefValue.Str("  [invalid  ")),
            ),
        )
        assertThrows(MigrationException::class.java) {
            ZetaPrefsMigration.migratePrefsFile(badTarget)
        }
    }

    @Test
    fun normalizesActiveHarnessCaseAndStripsAllowAllFromArchivedClaudeItems() {
        val prefsDir = File(dir, "normalize-and-strip-allow-all").apply { mkdirs() }
        val tasks =
            """[{"id":"t-agy","name":"AGY大写","prompt":"p","rule":{"kind":"daily","time":"08:00"},"enabled":true,"harness":"AGY","allowAll":true,"newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-codex","name":"Codex带空格","prompt":"p","rule":{"kind":"daily","time":"09:00"},"enabled":true,"harness":" Codex ","newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-claude-implicit","name":"旧隐式带allowAll","prompt":"p","rule":{"kind":"daily","time":"10:00"},"enabled":true,"allowAll":true,"newSession":true,"created":1767225600000,"backend":"r-direct"},{"id":"t-claude-upper","name":"旧显式CLAUDE带allowAll","prompt":"p","rule":{"kind":"daily","time":"11:00"},"enabled":true,"harness":"CLAUDE","allowAll":true,"newSession":true,"created":1767225600000,"backend":"r-direct"}]"""
        val rules =
            """[{"id":"n-agy","name":"AGY规则大写","package":"com.example.a","appLabel":"A","prompt":"{text}","enabled":true,"harness":"AGY","allowAll":true,"created":1767225600000,"backend":"r-direct"},{"id":"n-codex","name":"Codex规则带空格","package":"com.example.b","appLabel":"B","prompt":"{text}","enabled":true,"harness":" Codex ","created":1767225600000,"backend":"r-direct"},{"id":"n-claude","name":"旧规则带allowAll","package":"com.example.c","appLabel":"C","prompt":"{text}","enabled":true,"allowAll":true,"created":1767225600000,"backend":"r-direct"}]"""
        val target = File(prefsDir, "zeta.xml")
        target.writeBytes(
            SharedPrefsXmlCodec.encode(
                linkedMapOf(
                    "assistantHarness" to PrefValue.Str(" AGY "),
                    "scheduledTasks" to PrefValue.Str(tasks),
                    "notifyRules" to PrefValue.Str(rules),
                ),
            ),
        )

        assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(target))
        val parsed = SharedPrefsXmlCodec.parse(target.readBytes())
        assertEquals(PrefValue.Str("agy"), parsed["assistantHarness"])

        val rawTasksJson = (parsed["scheduledTasks"] as PrefValue.Str).value
        val rawTasksById =
            Json.parseToJsonElement(rawTasksJson).jsonArray.associateBy {
                it.jsonObject["id"]!!.jsonPrimitive.content
            }
        assertEquals(
            "agy",
            rawTasksById.getValue("t-agy").jsonObject["harness"]!!.jsonPrimitive.content,
        )
        assertTrue(rawTasksById.getValue("t-agy").jsonObject["allowAll"]!!.jsonPrimitive.boolean)
        assertEquals(
            "codex",
            rawTasksById.getValue("t-codex").jsonObject["harness"]!!.jsonPrimitive.content,
        )
        for (id in listOf("t-claude-implicit", "t-claude-upper")) {
            val obj = rawTasksById.getValue(id).jsonObject
            assertFalse("归档旧 Claude 任务 $id 必须剥离 allowAll", "allowAll" in obj)
            assertEquals("claude", obj["harness"]!!.jsonPrimitive.content)
            assertFalse(obj["enabled"]!!.jsonPrimitive.boolean)
            assertTrue(obj["archived"]!!.jsonPrimitive.boolean)
        }

        val activeTasks = Schedules.decode(rawTasksJson).associateBy { it.id }
        assertEquals(setOf("t-agy", "t-codex"), activeTasks.keys)
        assertEquals(Harnesses.AGY, activeTasks.getValue("t-agy").harness)
        assertEquals(Harnesses.CODEX, activeTasks.getValue("t-codex").harness)
        val archivedTasks = Schedules.decodeArchivedTasks(rawTasksJson).associateBy { it.id }
        assertEquals(setOf("t-claude-implicit", "t-claude-upper"), archivedTasks.keys)

        val rawRulesJson = (parsed["notifyRules"] as PrefValue.Str).value
        val rawRulesById =
            Json.parseToJsonElement(rawRulesJson).jsonArray.associateBy {
                it.jsonObject["id"]!!.jsonPrimitive.content
            }
        assertEquals(
            "agy",
            rawRulesById.getValue("n-agy").jsonObject["harness"]!!.jsonPrimitive.content,
        )
        assertTrue(rawRulesById.getValue("n-agy").jsonObject["allowAll"]!!.jsonPrimitive.boolean)
        assertEquals(
            "codex",
            rawRulesById.getValue("n-codex").jsonObject["harness"]!!.jsonPrimitive.content,
        )
        val archivedRuleObj = rawRulesById.getValue("n-claude").jsonObject
        assertFalse("归档旧 Claude 通知规则必须剥离 allowAll", "allowAll" in archivedRuleObj)
        assertEquals("claude", archivedRuleObj["harness"]!!.jsonPrimitive.content)
        assertFalse(archivedRuleObj["enabled"]!!.jsonPrimitive.boolean)
        assertTrue(archivedRuleObj["archived"]!!.jsonPrimitive.boolean)

        val activeRules = NotifyRules.decode(rawRulesJson).associateBy { it.id }
        assertEquals(setOf("n-agy", "n-codex"), activeRules.keys)
        assertEquals(Harnesses.AGY, activeRules.getValue("n-agy").harness)
        assertEquals(Harnesses.CODEX, activeRules.getValue("n-codex").harness)
        val archivedRules = NotifyRules.decodeArchivedRules(rawRulesJson).associateBy { it.id }
        assertEquals(setOf("n-claude"), archivedRules.keys)

        // 磁盘 v1→v2 assistantHarness 空白/空串删键，混写大写规整为小写
        for ((name, rawValue, expected) in
            listOf(
                Triple("blank", "   \t ", null),
                Triple("empty", "", null),
                Triple("mixed-codex", "Codex", PrefValue.Str("codex")),
            )) {
            val caseDir = File(dir, "assistant-harness-$name").apply { mkdirs() }
            val caseFile = File(caseDir, "zeta.xml")
            caseFile.writeBytes(
                SharedPrefsXmlCodec.encode(
                    linkedMapOf("assistantHarness" to PrefValue.Str(rawValue)),
                ),
            )
            assertEquals(MigrationResult.Migrated, ZetaPrefsMigration.migratePrefsFile(caseFile))
            val caseParsed = SharedPrefsXmlCodec.parse(caseFile.readBytes())
            if (expected == null) {
                assertFalse("assistantHarness=$name 应删除键", "assistantHarness" in caseParsed)
            } else {
                assertEquals(expected, caseParsed["assistantHarness"])
            }
        }

        // 备份转换同步规整活跃项、剥离归档 allowAll，并兼容 SettingsBackupCore
        val backupObj =
            Json.parseToJsonElement(
                    """{"assistantHarness":" AGY ","scheduledTasks":[{"id":"b1","name":"AGY任务","prompt":"p","rule":{"kind":"daily","time":"08:00"},"enabled":true,"backend":"r-1","harness":"AGY","permissionMode":"auto","newSession":true},{"id":"b2","name":"Codex任务","prompt":"p","rule":{"kind":"daily","time":"09:00"},"enabled":true,"backend":"r-1","harness":" Codex ","permissionMode":"auto","newSession":true},{"id":"b3","name":"旧Claude","prompt":"p","rule":{"kind":"daily","time":"10:00"},"enabled":true,"backend":"r-1","harness":"CLAUDE","allowAll":true,"permissionMode":"auto","newSession":true}],"notifyRules":[{"id":"r1","name":"AGY规则","package":"com.example.a","appLabel":"A","prompt":"{text}","enabled":true,"backend":"r-1","harness":"AGY","permissionMode":"default","cooldown":5,"dailyLimit":10},{"id":"r2","name":"Codex规则","package":"com.example.b","appLabel":"B","prompt":"{text}","enabled":true,"backend":"r-1","harness":" Codex ","permissionMode":"default","cooldown":5,"dailyLimit":10},{"id":"r3","name":"旧规则","package":"com.example.c","appLabel":"C","prompt":"{text}","enabled":true,"backend":"r-1","allowAll":true,"permissionMode":"default","cooldown":5,"dailyLimit":10}]}""",
                )
                .jsonObject
        val migratedBackup = ZetaPrefsMigration.migrateBackupSettingsV1ToV2(backupObj)
        assertEquals(JsonPrimitive("agy"), migratedBackup["assistantHarness"])
        assertEquals(
            "agy",
            migratedBackup["scheduledTasks"]!!
                .jsonArray[0]
                .jsonObject["harness"]!!
                .jsonPrimitive
                .content,
        )
        assertEquals(
            "codex",
            migratedBackup["scheduledTasks"]!!
                .jsonArray[1]
                .jsonObject["harness"]!!
                .jsonPrimitive
                .content,
        )
        assertFalse("allowAll" in migratedBackup["scheduledTasks"]!!.jsonArray[2].jsonObject)
        assertEquals(
            "agy",
            migratedBackup["notifyRules"]!!
                .jsonArray[0]
                .jsonObject["harness"]!!
                .jsonPrimitive
                .content,
        )
        assertEquals(
            "codex",
            migratedBackup["notifyRules"]!!
                .jsonArray[1]
                .jsonObject["harness"]!!
                .jsonPrimitive
                .content,
        )
        assertFalse("allowAll" in migratedBackup["notifyRules"]!!.jsonArray[2].jsonObject)

        val backupJson =
            """{"format":"zeta-settings","version":1,"app":"0.8.35","exportedAt":"2026-12-01T08:00:00+08:00","settings":$backupObj}"""
        val parsedBackup = SettingsBackupCore.parse(backupJson) as ParsedBackup.Valid
        assertTrue("规整后合法 v1 备份不应有跳过项：${parsedBackup.skipped}", parsedBackup.skipped.isEmpty())
        assertEquals(JsonPrimitive("agy"), parsedBackup.values["assistantHarness"])

        val writes =
            SettingsBackupCore.writes(
                parsedBackup,
                SettingsBackupCore.plan(parsedBackup, emptyMap<String, Any?>()),
            )
        assertEquals(Harnesses.AGY, writes["assistantHarness"])
        assertEquals(
            setOf("AGY任务", "Codex任务"),
            Schedules.decode(writes[Schedules.KEY] as String).map { it.name }.toSet(),
        )
        assertEquals(
            setOf("AGY规则", "Codex规则"),
            NotifyRules.decode(writes[NotifyRules.KEY] as String).map { it.name }.toSet(),
        )

        val blankBackup =
            ZetaPrefsMigration.migrateBackupSettingsV1ToV2(
                Json.parseToJsonElement("""{"assistantHarness":"   "}""").jsonObject,
            )
        assertEquals(JsonNull, blankBackup["assistantHarness"])
        val emptyBackup =
            ZetaPrefsMigration.migrateBackupSettingsV1ToV2(
                Json.parseToJsonElement("""{"assistantHarness":""}""").jsonObject,
            )
        assertEquals(JsonNull, emptyBackup["assistantHarness"])
        val blankParsed =
            SettingsBackupCore.parse(
                """{"format":"zeta-settings","version":1,"settings":{"assistantHarness":"   "}}""",
            ) as ParsedBackup.Valid
        assertTrue(blankParsed.skipped.isEmpty())
        assertEquals(JsonNull, blankParsed.values["assistantHarness"])
    }

    @Test
    fun scanSchemaVersionFastRethrowsMidStreamIoExceptionOnlyForFileOverload() {
        val validXml =
            SharedPrefsXmlCodec.encode(
                linkedMapOf(ZetaPrefsMigration.KEY_SCHEMA_VERSION to PrefValue.IntVal(2)),
            )
        val prefsFile = File(dir, "mid-stream-io.xml").apply { writeBytes(validXml) }
        val ioFailure = java.io.IOException("simulated mid-stream I/O error")
        val delegate = SAXParserFactory.newInstance()
        val failingParserFactory =
            object : SAXParserFactory() {
                override fun newSAXParser(): SAXParser {
                    val inner = delegate.newSAXParser()
                    return object : SAXParser() {
                        @Deprecated("Deprecated in Java") override fun getParser() = inner.parser

                        override fun getXMLReader() = inner.xmlReader

                        override fun isNamespaceAware() = inner.isNamespaceAware

                        override fun isValidating() = inner.isValidating

                        override fun setProperty(name: String?, value: Any?) =
                            inner.setProperty(name, value)

                        override fun getProperty(name: String?) = inner.getProperty(name)

                        override fun parse(
                            inputStream: java.io.InputStream?,
                            dh: DefaultHandler?,
                        ) {
                            inputStream?.read()
                            throw ioFailure
                        }
                    }
                }

                override fun setFeature(name: String?, value: Boolean) =
                    delegate.setFeature(name, value)

                override fun getFeature(name: String?): Boolean = delegate.getFeature(name)
            }

        val thrown =
            assertThrows(MigrationException::class.java) {
                SharedPrefsXmlCodec.scanSchemaVersionFast(prefsFile) { failingParserFactory }
            }
        assertEquals(ioFailure, thrown.cause)
        assertNull(
            "bytes 重载保持回退语义返回 null",
            SharedPrefsXmlCodec.scanSchemaVersionFast(validXml) { failingParserFactory },
        )
    }
}
