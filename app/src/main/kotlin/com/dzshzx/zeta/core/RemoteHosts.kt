package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.SshTarget
import com.dzshzx.zeta.i18n.Strings
import java.util.Base64

/**
 * 一台直连远程主机。[target] 是 `用户@主机[:端口]`（[SshTarget]），[hostKey] 是加主机时记下的主机公钥（SSH 线上格式的
 * base64），以后只认它。[home] 是连上时查到的家目录，[defaultCwd] 是在这台主机上开新对话的默认工作目录。界面上叫它 [name]：用户起的
 * [customName]，没起时是它自己报的主机名 [hostname]（`uname -n`，连上时记下），还没记下时是地址。[connected] 是主机页上的「连接」开关：关着时 Zeta
 * 不连它（[DeviceSettingsStore.setConnected]），它上面的对话在那边照样跑。
 */
data class RemoteHost(
    val id: String,
    val customName: String?,
    val target: String,
    val home: String,
    val defaultCwd: String,
    val hostKey: String? = null,
    val hostname: String? = null,
    val connected: Boolean = true,
    val key: String? = null,
) {
    /** 界面上的名字。 */
    val name: String
        get() = customName ?: hostname ?: RemoteHosts.displayTarget(target)

    /** 直连的主机指纹（SHA256）。 */
    val fingerprint: String?
        get() = hostKey?.let(RemoteHosts::fingerprint)
}

object RemoteHosts {
    /** 给设备起的名字有没有问题：太长、和别的设备（[others] 是它们现在的名字，不含它自己）重名。空的是不起名字，没问题；没问题返回 null。 */
    fun nameProblem(name: String, others: List<String>): String? {
        val clean = name.trim()
        return when {
            clean.length > 40 -> Strings.coreHostNameTooLong()
            clean.isNotEmpty() && clean in others -> Strings.coreHostNameTaken(clean)
            else -> null
        }
    }

    /** 「连接」关着的远程主机怎样（聊天页的已断开说明）。 */
    val OFF_NOTE: String
        get() = Strings.coreHostOffNote()

    /** 首次连接前获取到的主机公钥信息（零认证）。 */
    data class HostKeyInfo(
        val target: String,
        val hostKey: String,
        val fingerprint: String,
        val algorithm: String,
    )

    /** 首次获取主机指纹的结果。 */
    sealed interface HostKeyFetch {
        data class Ok(val info: HostKeyInfo) : HostKeyFetch

        data class Failed(val message: String) : HostKeyFetch
    }

    /** 连一次主机查到的情况。 */
    sealed interface Probe {
        /** 能加的主机：中枢记着查到的内容，凭 [token] 加进清单；[summary] 是一行版本与系统信息。 */
        data class Ok(val token: String, val summary: String) : Probe

        data class Failed(val reason: String) : Probe

        /** 直连时对方的主机公钥和记下的不一样；[hostKey] 是对方现在的。 */
        data class HostKeyChanged(val hostKey: String) : Probe
    }

    /** 直连地址的写法。 */
    val DIRECT_TARGET_HINT: String
        get() = Strings.coreHostDirectHint()

    /** 把用户输入解析为直连地址 `用户@主机[:端口]`（[SshTarget]）；格式不对时是 null。 */
    fun directTarget(text: String): String? = SshTarget.parse(text)?.toString()

    /** 给人看的地址：写明用户的按直连的写法（不带 ssh://），别名原样。 */
    fun displayTarget(target: String): String = SshTarget.parse(target)?.toString() ?: target

    /** base64 的主机公钥，坏的、认不得的（[SshKey.hostKeyType]）是 null。 */
    fun decodeKey(text: String): ByteArray? = runCatching {
        Base64.getDecoder().decode(text)
    }
        .getOrNull()
        ?.takeIf { SshKey.hostKeyType(it) != null }

    /** 主机公钥 [text]（base64）的指纹，坏的是 null。 */
    fun fingerprint(text: String): String? = decodeKey(text)?.let(SshKey::fingerprint)
}
