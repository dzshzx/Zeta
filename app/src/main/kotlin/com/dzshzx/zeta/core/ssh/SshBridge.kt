package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts

/** 连不上、连接断了时的退出码，和 OpenSSH 一样。 */
const val SSH_CONNECTION_FAILED = 255

/** 连不上的原因写进标准错误时的开头，后面是一句给人看的话。 */
const val SSH_PROBLEM_PREFIX = "zeta-ssh: "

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

/** 仅驻留内存的候选私钥（探测成功前不写入密钥库）。 */
data class MemoryKeyCandidate(
    val id: String,
    val name: String,
    val pem: String,
    val passphrase: String = "",
)

/** `parse_ssh_config` 的解析结果。 */
data class SshConfigParsed(
    val target: String = "",
    val host: String = "",
    val user: String = "",
    val port: Int = 22,
    val hostKeyAlias: String = "",
    val lookupKey: String = "",
    val proxyJump: String = "",
    val proxyCommand: String = "",
    val identityFiles: List<String> = emptyList(),
    val knownHostsFiles: List<String> = emptyList(),
    val trustedHostKeys: List<String> = emptyList(),
    val problem: String? = null,
)

/** `probe_candidates` 的返回结果。 */
data class CandidateProbeReply(
    val hostKey: String? = null,
    val trustStatus: String = "",
    val matchedId: String? = null,
    val matchedName: String? = null,
    val matchedExternal: Boolean = false,
    val matchedPem: String? = null,
    val matchedPublicKey: String? = null,
    val matchedFingerprint: String? = null,
    val matchedAlgorithm: String? = null,
    val needsPassphraseId: String? = null,
    val needsPassphraseName: String? = null,
    val output: CommandResult? = null,
    val problem: String? = null,
)

/**
 * Android 端对 SSH 密钥管理、主机探测、配置解析与连接回收的统一抽象，由 Go 共用中枢子进程 [com.dzshzx.zeta.core.hub.ZetaHubClient]
 * 实现；单元测试可替换为内存假实现。
 */
interface SshBridge {
    /** Zeta 自身 Keystore 密钥（首次需要时按需取，签名不出 Keystore）。 */
    val key: SshKey

    /** 已导入的外部私钥库。 */
    val keyStore: ImportedKeyStore

    /** 设备未指定密钥时自动试通某把私钥后的回调。 */
    var onKeyMatched: ((hostId: String, keyId: String) -> Unit)?

    /** 校验并解开导入的 SSH 私钥（支持口令），绝不把私钥或口令写进日志。 */
    fun parseKey(keyText: String, passphrase: String = ""): KeyParseResult

    /** 交由 Go 共用纯函数解析 `ssh -G` 与 `ssh-keygen -F` 输出。 */
    fun parseSshConfig(
        target: String,
        sshGOutput: String = "",
        home: String = "",
        localUser: String = "",
        knownHostsOutput: String = "",
    ): SshConfigParsed

    /** 在内存里用候选私钥（加可选密钥库与 Zeta 密钥）探测主机并校验指纹。 */
    fun probeCandidates(
        target: String,
        command: String,
        linuxName: String,
        timeZone: String,
        trustedHostKeys: List<String>,
        acceptHostKey: String? = null,
        candidates: List<MemoryKeyCandidate> = emptyList(),
        includeStore: Boolean = true,
        timeoutMs: Long = 45_000L,
    ): CandidateProbeReply

    /** 按连法探测远程主机 [target]。 */
    fun probe(
        target: String,
        via: RemoteHost.Via,
        expectedHostKey: String? = null,
        key: String? = null,
    ): RemoteHosts.Probe

    /** 清除缓存的导入私钥并断开相关连接。 */
    fun dropKey(keyId: String)

    /** 断开所有远程连接（例如网络切换时调用）。 */
    fun dropAll()
}
