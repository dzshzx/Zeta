package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.PhoneKeepAliveController
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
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
        val phonemcpSource = File("../helper/internal/phonemcp/phonemcp.go").readText()

        // 1. 广播 Action
        assertEquals(
            PhoneBridgeReceiver.ACTION_WAKE_PHONE_TOOLS,
            requireGoStringConst(phonemcpSource, "WakeBroadcastAction"),
        )

        // 2. 接收器类名
        assertEquals(
            PhoneBridgeReceiver::class.java.name,
            requireGoStringConst(phonemcpSource, "PhoneReceiver"),
        )

        // 3. 清单安全边界：显式声明 android:exported="false"
        val manifestFile = File("src/main/AndroidManifest.xml")
        assertReceiverNotExported(manifestFile, PhoneBridgeReceiver::class.java.name)

        // 4. Extra 键名
        assertEquals(
            PhoneBridgeReceiver.EXTRA_DURATION_SEC,
            requireGoStringConst(phonemcpSource, "WakeDurationExtra"),
        )

        // 5. 唤醒时长默认 / 最小 / 最大秒数
        val durations =
            listOf(
                "DefaultWakeDurationSec" to PhoneKeepAliveController.DEFAULT_WAKE_LEASE_MS,
                "MinWakeDurationSec" to PhoneKeepAliveController.MIN_WAKE_LEASE_MS,
                "MaxWakeDurationSec" to PhoneKeepAliveController.MAX_WAKE_LEASE_MS,
            )
        for ((goConst, kotlinMs) in durations) {
            assertEquals("$goConst 对应的毫秒常量应整除 1000", 0L, kotlinMs % 1_000L)
            assertEquals(kotlinMs / 1_000L, requireGoIntConst(protoSource, goConst))
        }
    }

    private fun requireGoStringConst(source: String, name: String): String =
        Regex("""\b${Regex.escape(name)}\s*=\s*"([^"]*)"""").find(source)?.groupValues?.get(1)
            ?: error("Go 源码中找不到字符串常量 $name")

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
