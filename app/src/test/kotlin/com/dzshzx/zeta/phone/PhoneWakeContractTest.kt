package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.PhoneKeepAliveController
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * 守卫 Go（phonewake / phonemcp）与 Android（PhoneBridgeReceiver / 清单 / PhoneKeepAliveController）的跨端唤醒契约。
 */
class PhoneWakeContractTest {
    @Test
    fun goAndKotlinWakeBroadcastContractMatches() {
        val protoSource = File("../helper/internal/phonewake/proto.go").readText()
        val agentSource = File("../helper/internal/phonewake/agent.go").readText()
        val phonemcpSource = File("../helper/internal/phonemcp/phonemcp.go").readText()

        // 1. 广播 Action
        val goAction = requireGoStringConst(protoSource, "wakeBroadcastAct")
        assertEquals(PhoneBridgeReceiver.ACTION_WAKE_PHONE_TOOLS, goAction)

        // 2. 接收器类名（兼容导出名 PhoneReceiver 与未导出名 phoneReceiver）
        val goReceiver =
            goStringConst(phonemcpSource, "PhoneReceiver")
                ?: goStringConst(phonemcpSource, "phoneReceiver")
        assertNotNull("phonemcp.go 应定义 PhoneReceiver 或 phoneReceiver", goReceiver)
        assertEquals(PhoneBridgeReceiver::class.java.name, goReceiver)

        // 3. 清单安全边界：显式声明 android:exported="false"
        val manifestFile = File("src/main/AndroidManifest.xml")
        assertReceiverNotExported(manifestFile, PhoneBridgeReceiver::class.java.name)

        // 4. Extra 键名（优先匹配 proto.go 的 wakeDurationExtra，兼容 agent.go 内联字面量）
        val goExtra =
            goStringConst(protoSource, "wakeDurationExtra")
                ?: Regex(""""--ei"\s*,\s*"([^"]+)"""").find(agentSource)?.groupValues?.get(1)
        assertNotNull("应能从 proto.go 或 agent.go 解析出 duration extra 键名", goExtra)
        assertEquals(PhoneBridgeReceiver.EXTRA_DURATION_SEC, goExtra)

        // 5. 唤醒时长默认 / 最小 / 最大秒数
        assertEquals(0L, PhoneKeepAliveController.DEFAULT_WAKE_LEASE_MS % 1_000L)
        assertEquals(0L, PhoneKeepAliveController.MIN_WAKE_LEASE_MS % 1_000L)
        assertEquals(0L, PhoneKeepAliveController.MAX_WAKE_LEASE_MS % 1_000L)

        assertEquals(
            PhoneKeepAliveController.DEFAULT_WAKE_LEASE_MS / 1_000L,
            requireGoIntConst(protoSource, "DefaultWakeDurationSec"),
        )
        assertEquals(
            PhoneKeepAliveController.MIN_WAKE_LEASE_MS / 1_000L,
            requireGoIntConst(protoSource, "MinWakeDurationSec"),
        )
        assertEquals(
            PhoneKeepAliveController.MAX_WAKE_LEASE_MS / 1_000L,
            requireGoIntConst(protoSource, "MaxWakeDurationSec"),
        )
    }

    private fun goStringConst(source: String, name: String): String? =
        Regex("""\b${Regex.escape(name)}\s*=\s*"([^"]*)"""").find(source)?.groupValues?.get(1)

    private fun requireGoStringConst(source: String, name: String): String =
        goStringConst(source, name) ?: error("Go 源码中找不到字符串常量 $name")

    private fun requireGoIntConst(source: String, name: String): Long =
        Regex("""\b${Regex.escape(name)}\s*=\s*(\d+)\b""")
            .find(source)
            ?.groupValues
            ?.get(1)
            ?.toLong() ?: error("Go 源码中找不到整数常量 $name")

    private fun assertReceiverNotExported(manifestFile: File, fullClassName: String) {
        val factory = DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }
        val doc = factory.newDocumentBuilder().parse(manifestFile)
        val receivers = doc.getElementsByTagName("receiver")
        val matches = mutableListOf<Element>()
        val shortName =
            if (fullClassName.startsWith(APP_NAMESPACE)) {
                fullClassName.removePrefix(APP_NAMESPACE)
            } else {
                fullClassName
            }
        for (i in 0 until receivers.length) {
            val el = receivers.item(i) as Element
            val name = el.getAttributeNS(ANDROID_NS, "name")
            if (name == fullClassName || name == shortName) {
                matches += el
            }
        }
        assertTrue(
            "AndroidManifest.xml 中应注册唯一 $fullClassName，实际匹配 ${matches.size} 处",
            matches.size == 1,
        )
        val exported = matches.single().getAttributeNS(ANDROID_NS, "exported")
        assertEquals("$fullClassName 必须显式声明 android:exported=\"false\"", "false", exported)
    }

    private companion object {
        const val ANDROID_NS = "http://schemas.android.com/apk/res/android"
        const val APP_NAMESPACE = "com.dzshzx.zeta"
    }
}
