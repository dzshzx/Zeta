package com.dzshzx.zeta.phone.tools

import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.str
import java.io.ByteArrayOutputStream
import java.io.File
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class ProviderHelperTest {
    @get:Rule val tempDir = TestDir("provider-helper")

    private class FakeHistoricalNotification(
        private val pkg: String,
        private val postedTimeMs: Long,
        private val title: String?,
        private val text: String?,
    ) {
        fun getPackage(): String = pkg

        fun getPostedTimeMs(): Long = postedTimeMs

        fun getTitle(): String? = title

        fun getText(): String? = text
    }

    /** 模拟跨 Binder 反序列化后的 Android NotificationHistory：getNotificationsToWrite 为空，靠迭代器读取。 */
    private class FakeBinderNotificationHistory(items: List<FakeHistoricalNotification>) {
        private val queue = ArrayDeque(items)

        fun getNotificationsToWrite(): List<Any> = emptyList()

        fun hasNextNotification(): Boolean = queue.isNotEmpty()

        fun getNextNotification(): Any? = queue.removeFirstOrNull()
    }

    @Test
    fun drainNotificationHistoryReadsIteratorInsteadOfNotificationsToWrite() {
        val fake =
            FakeBinderNotificationHistory(
                listOf(
                    FakeHistoricalNotification("com.old.app", 900L, "太旧", "应被过滤"),
                    FakeHistoricalNotification("com.sf.express", 1_000L, "顺丰速运", "您的快件已签收，请查收"),
                    FakeHistoricalNotification("com.bank.app", 2_000L, null, "尾号1234支出50元"),
                ),
            )

        val items = ProviderHelper.drainNotificationHistory(fake, since = 1_000L, maxChars = 10)
        assertEquals(2, items.size)

        assertEquals("com.sf.express", items[0].str("pkg"))
        assertEquals(1_000L, (items[0]["time"] as JsonPrimitive).long)
        assertEquals("history", items[0].str("state"))
        assertEquals("顺丰速运", items[0].str("title"))
        assertEquals("您的快件已签收，请查", items[0].str("text"))

        assertEquals("com.bank.app", items[1].str("pkg"))
        assertEquals(2_000L, (items[1]["time"] as JsonPrimitive).long)
        assertNull(items[1]["title"])
        assertEquals("尾号1234支出50", items[1].str("text"))
    }

    @Test
    fun parseNotificationHistoryProtoResolvesStringPoolAndDirectPackageAndSkipsUnknownFields() {
        val pool = protoBytes {
            writeVarintField(1, 2) // size = 2
            writeStringField(2, "com.tencent.mm")
            writeStringField(2, "com.eg.android.AlipayGphone")
        }
        val n1 = protoBytes {
            writeVarintField(2, 1) // package_index = 1 (1-based -> com.tencent.mm)
            writeStringField(3, "聊天消息") // channel_name (skipped)
            writeVarintField(7, 10200) // uid (skipped)
            writeVarintField(9, 1_700_000_100_000L) // posted_time_ms
            writeStringField(10, "张三")
            writeStringField(11, "晚上七点见")
            writeBytesField(12, byteArrayOf(0x08, 0x02)) // icon submessage (skipped)
        }
        val n2 = protoBytes {
            writeStringField(1, "com.direct.pkg") // direct package string
            writeVarintField(9, 1_700_000_200_000L)
            writeStringField(10, "快递提醒")
            writeStringField(11, "包裹已放入丰巢柜")
        }
        val nOld = protoBytes {
            writeVarintField(2, 2) // Alipay
            writeVarintField(9, 1_600_000_000_000L) // before since
            writeStringField(10, "旧通知")
        }
        // 故意将 notification 放在 string_pool 之前，验证不依赖字段顺序
        val payload = protoBytes {
            writeBytesField(3, n1)
            writeBytesField(3, n2)
            writeBytesField(3, nOld)
            writeVarintField(2, 1) // major_version
            writeFixed64Field(99, 0x1122334455667788L) // unknown fixed64
            writeFixed32Field(100, 0x12345678) // unknown fixed32
            writeBytesField(1, pool)
        }

        val parsed =
            ProviderHelper.parseNotificationHistoryProto(
                payload,
                since = 1_700_000_000_000L,
                maxChars = 100,
            )
        assertEquals(2, parsed.size)
        assertEquals("com.tencent.mm", parsed[0].str("pkg"))
        assertEquals(1_700_000_100_000L, (parsed[0]["time"] as JsonPrimitive).long)
        assertEquals("history", parsed[0].str("state"))
        assertEquals("张三", parsed[0].str("title"))
        assertEquals("晚上七点见", parsed[0].str("text"))

        assertEquals("com.direct.pkg", parsed[1].str("pkg"))
        assertEquals(1_700_000_200_000L, (parsed[1]["time"] as JsonPrimitive).long)
        assertEquals("快递提醒", parsed[1].str("title"))
        assertEquals("包裹已放入丰巢柜", parsed[1].str("text"))
    }

    @Test
    fun readNotificationHistoryProtoDirReadsValidFilesSkipsBackupsAndHandlesCorruption() {
        val dir = File(tempDir.file, "history").apply { mkdirs() }
        val validProto = protoBytes {
            writeBytesField(
                1,
                protoBytes { writeStringField(2, "com.meituan.retail") },
            )
            writeBytesField(
                3,
                protoBytes {
                    writeVarintField(2, 1)
                    writeVarintField(9, 1_700_000_500_000L)
                    writeStringField(10, "美团外卖")
                    writeStringField(11, "骑手已接单")
                },
            )
        }
        File(dir, "1700000500000").writeBytes(validProto)
        File(dir, "1700000500000.bak").writeBytes(validProto)
        File(dir, "1700000500000.tmp").writeBytes(validProto)
        File(dir, "1700000400000").writeBytes(byteArrayOf(0x1a, 0x7f, 0x01)) // truncated/corrupt
        File(dir, "subdir").mkdirs()

        val items = ProviderHelper.readNotificationHistoryProtoDir(dir, since = 0L, maxChars = 200)
        assertEquals(1, items.size)
        assertEquals("com.meituan.retail", items[0].str("pkg"))
        assertEquals("美团外卖", items[0].str("title"))
        assertEquals("骑手已接单", items[0].str("text"))
        assertTrue(
            "目录文件集合未被修改",
            File(dir, "1700000500000.bak").exists() && File(dir, "1700000400000").exists(),
        )
    }

    private class ProtoWriter {
        private val out = ByteArrayOutputStream()

        fun writeVarint(value: Long) {
            var v = value
            while (true) {
                if ((v and 0x7fL.inv()) == 0L) {
                    out.write(v.toInt())
                    return
                }
                out.write(((v and 0x7fL) or 0x80L).toInt())
                v = v ushr 7
            }
        }

        fun writeVarintField(field: Int, value: Long) {
            writeVarint(((field shl 3) or 0).toLong())
            writeVarint(value)
        }

        fun writeFixed64Field(field: Int, value: Long) {
            writeVarint(((field shl 3) or 1).toLong())
            for (i in 0 until 8) out.write(((value ushr (i * 8)) and 0xffL).toInt())
        }

        fun writeFixed32Field(field: Int, value: Int) {
            writeVarint(((field shl 3) or 5).toLong())
            for (i in 0 until 4) out.write((value ushr (i * 8)) and 0xff)
        }

        fun writeBytesField(field: Int, bytes: ByteArray) {
            writeVarint(((field shl 3) or 2).toLong())
            writeVarint(bytes.size.toLong())
            out.write(bytes)
        }

        fun writeStringField(field: Int, value: String) {
            writeBytesField(field, value.toByteArray(Charsets.UTF_8))
        }

        fun toByteArray(): ByteArray = out.toByteArray()
    }

    private fun protoBytes(block: ProtoWriter.() -> Unit): ByteArray =
        ProtoWriter().apply(block).toByteArray()
}
