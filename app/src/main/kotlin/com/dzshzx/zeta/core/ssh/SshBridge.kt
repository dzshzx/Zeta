package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.core.RemoteHosts

/** `parse_key` 的结果：校验并解口令后的私钥信息。 */
sealed interface KeyParseResult {
    data class Ok(
        val pem: String,
        val publicKey: String,
        val fingerprint: String,
        val algorithm: String,
    ) : KeyParseResult

    data object NeedsPassphrase : KeyParseResult

    data class Failed(val reason: String) : KeyParseResult
}

/**
 * Android 端对 SSH 密钥管理、主机探测与连接回收的统一抽象，由 Go 共用中枢子进程 [com.dzshzx.zeta.core.hub.ZetaHubClient]
 * 实现；单元测试可替换为内存假实现。
 */
interface SshBridge {
    /** Zeta 自身 Keystore 密钥（首次需要时按需取，签名不出 Keystore）。 */
    val key: SshKey

    /** 已导入的外部私钥库。 */
    val keyStore: ImportedKeyStore

    /** 校验并解开导入的 SSH 私钥（支持口令），绝不把私钥或口令写进日志。 */
    fun parseKey(keyText: String, passphrase: String = ""): KeyParseResult

    /** 仅完成 SSH 握手获取直连远程主机 [target] 的主机公钥与指纹（不做认证）。 */
    suspend fun fetchHostKey(target: String): RemoteHosts.HostKeyFetch

    /** 探测直连远程主机 [target]，须钉扎确认过的主机公钥 [expectedHostKey]。 */
    fun probe(
        target: String,
        expectedHostKey: String,
        key: String? = null,
    ): RemoteHosts.Probe

    /** 清除缓存的导入私钥并断开相关连接。 */
    fun dropKey(keyId: String)

    /** 断开所有远程连接（例如网络切换时调用）。 */
    fun dropAll()
}
