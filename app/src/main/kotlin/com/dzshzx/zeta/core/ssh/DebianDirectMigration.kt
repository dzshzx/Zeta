package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.LinuxShell
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.i18n.Strings
import java.util.TimeZone

/**
 * 从手机 Debian 的 OpenSSH 配置建立 Zeta 直连（已有主机转直连与加主机从 `~/.ssh/config` 选共用此流程）：
 * 1) 在 Debian 中跑 `ssh -G` 并交 Go 共用纯函数解析用户、地址、端口、`HostKeyAlias`、`ProxyJump`/`ProxyCommand`、 候选
 *    `IdentityFile` 与 `UserKnownHostsFile`（`none` 视作未配置，补全 `~`/`%p`/`%n`）。
 * 2) 按 `UserKnownHostsFile` 逐文件执行 `ssh-keygen -F` 汇总全部 `known_hosts` 记录，交 Go `ssh.ParseKnownHosts`
 *    解析出可信主机公钥集合（兼容散列记录 `HashKnownHosts yes`）。
 * 3) 读取存在的候选私钥进内存，在 `zeta-ssh` 内存里做直连探测（绝不提前落盘、绝不自动信任指纹不符或无记录的主机）。
 * 4) 仅在探测完全成功后，才把认证通过的那把外部私钥加密存入密钥库，并返回可立即应用的目标地址、指纹与密钥编号。
 */
object DebianDirectMigration {
    sealed interface Outcome {
        /** 探测成功，外部私钥（若有）已在此步落盘入库；调用方可直接添加主机或切换连法。 */
        data class Ready(
            val resolvedTarget: String,
            val probe: RemoteHosts.Probe.Ok,
            val keyId: String?,
        ) : Outcome

        /** 配置了 ProxyJump 或 ProxyCommand，无法转为直连，应保持经 Debian 连接。 */
        data class UnsupportedProxy(val proxy: String) : Outcome

        /** known_hosts 无记录（[mismatch] 为假）或指纹不匹配（[mismatch] 为真），停下等用户确认。 */
        data class ConfirmTrust(
            val resolvedTarget: String,
            val seenHostKey: String,
            val mismatch: Boolean,
            val knownFingerprints: List<String>,
        ) : Outcome

        /** 无口令候选均未通过，但存在带口令的候选私钥，等待用户输入口令后在内存中重试（不保存口令）。 */
        data class NeedsPassphrase(
            val candidateId: String,
            val candidateName: String,
        ) : Outcome

        data class Failed(val reason: String) : Outcome
    }

    /** 执行一次从 Debian SSH 配置建立直连的探测；阻塞，别在主线程上调用。 */
    fun probe(
        hub: ConversationHub,
        targetOrAlias: String,
        acceptHostKey: String? = null,
        passphrases: Map<String, String> = emptyMap(),
        linuxName: String = AppVariant.current.linuxName,
    ): Outcome {
        val local =
            hub.shell(Backends.LOCAL) ?: return Outcome.Failed(Strings.coreHubPhoneLinuxNotReady())
        return probeWithShell(
            local = local,
            links = hub.ssh,
            targetOrAlias = targetOrAlias,
            acceptHostKey = acceptHostKey,
            passphrases = passphrases,
            linuxName = linuxName,
        )
    }

    /** 便于单元测试直接传入自定义 [LinuxShell] 与 [SshLinks] 的核心入口。 */
    fun probeWithShell(
        local: LinuxShell,
        links: SshLinks,
        targetOrAlias: String,
        acceptHostKey: String? = null,
        passphrases: Map<String, String> = emptyMap(),
        linuxName: String = AppVariant.current.linuxName,
    ): Outcome {
        val sshG = runSshG(local, targetOrAlias)
        if (sshG.error != null) return Outcome.Failed(sshG.error)

        val parsed =
            links.parseSshConfig(
                target = targetOrAlias,
                sshGOutput = sshG.output,
                home = sshG.home,
                localUser = sshG.user,
            )
        if (parsed.problem != null) return Outcome.Failed(parsed.problem)
        val proxy = parsed.proxyJump.ifEmpty { parsed.proxyCommand }
        if (proxy.isNotEmpty()) return Outcome.UnsupportedProxy(proxy)

        val trustedKeys = queryKnownHosts(local, links, parsed.lookupKey, parsed.knownHostsFiles)
        val candidates = readExistingIdentities(local, parsed.identityFiles, passphrases)
        val reply =
            links.probeCandidates(
                target = parsed.target,
                command = RemoteHosts.ProbeScript,
                linuxName = linuxName,
                timeZone = TimeZone.getDefault().id,
                trustedHostKeys = trustedKeys,
                acceptHostKey = acceptHostKey,
                candidates = candidates,
                includeStore = true,
            )
        return handleReply(links, parsed.target, trustedKeys, reply)
    }

    private fun handleReply(
        links: SshLinks,
        resolvedTarget: String,
        trustedKeys: List<String>,
        reply: SshLinks.CandidateProbeReply,
    ): Outcome {
        if (
            (reply.trustStatus == "unknown" || reply.trustStatus == "mismatch") &&
                !reply.hostKey.isNullOrEmpty()
        ) {
            return Outcome.ConfirmTrust(
                resolvedTarget = resolvedTarget,
                seenHostKey = reply.hostKey,
                mismatch = reply.trustStatus == "mismatch",
                knownFingerprints = trustedKeys.mapNotNull(RemoteHosts::fingerprint),
            )
        }
        if (!reply.needsPassphraseId.isNullOrEmpty()) {
            return Outcome.NeedsPassphrase(
                candidateId = reply.needsPassphraseId,
                candidateName =
                    reply.needsPassphraseName ?: DebianSshKeys.defaultName(reply.needsPassphraseId),
            )
        }
        val output =
            reply.output ?: return Outcome.Failed(reply.problem ?: Strings.coreNotConnected())
        return when (val probed = RemoteHosts.parseProbe(output, reply.hostKey, reply.matchedId)) {
            is RemoteHosts.Probe.Failed -> Outcome.Failed(probed.reason)
            is RemoteHosts.Probe.HostKeyChanged ->
                Outcome.ConfirmTrust(
                    resolvedTarget = resolvedTarget,
                    seenHostKey = probed.hostKey,
                    mismatch = true,
                    knownFingerprints = trustedKeys.mapNotNull(RemoteHosts::fingerprint),
                )
            is RemoteHosts.Probe.Ok -> {
                val finalKeyId = persistMatchedCandidate(links, reply)
                Outcome.Ready(resolvedTarget, probed.copy(matchedKey = finalKeyId), finalKeyId)
            }
        }
    }

    private fun persistMatchedCandidate(
        links: SshLinks,
        reply: SshLinks.CandidateProbeReply,
    ): String? {
        if (!reply.matchedExternal) return reply.matchedId
        val pem = reply.matchedPem ?: return null
        val pub = reply.matchedPublicKey ?: return null
        val fp = reply.matchedFingerprint ?: return null
        val saved =
            links.keyStore.save(
                name = DebianSshKeys.defaultName(reply.matchedName ?: reply.matchedId.orEmpty()),
                pem = pem,
                publicKey = pub,
                fingerprint = fp,
                algorithm = reply.matchedAlgorithm.orEmpty(),
            )
        return saved.id
    }

    private data class SshGResult(
        val home: String = "",
        val user: String = "",
        val output: String = "",
        val error: String? = null,
    )

    private fun runSshG(local: LinuxShell, targetOrAlias: String): SshGResult {
        val parsedTarget = SshTarget.parse(targetOrAlias)
        val args =
            if (parsedTarget != null) {
                listOf(
                    "-G",
                    "-l",
                    parsedTarget.user,
                    "-p",
                    parsedTarget.port.toString(),
                    "--",
                    parsedTarget.host,
                )
            } else {
                listOf("-G", "--", targetOrAlias.trim())
            }
        val quotedArgs = args.joinToString(" ") { LinuxEnv.quote(it) }
        val script =
            """
            printf '__ZETA_HOME__=%s\n' "${'$'}HOME"
            printf '__ZETA_USER__=%s\n' "${'$'}(id -un 2>/dev/null || printf '%s' "${'$'}USER")"
            printf '__ZETA_SSHG__\n'
            if [ -f "${'$'}HOME/.ssh/config" ]; then
              ssh -F "${'$'}HOME/.ssh/config" $quotedArgs
            else
              ssh $quotedArgs
            fi
            """
                .trimIndent()
        val result = local.run(script, timeoutMs = 15_000, plain = true)
        if (result.exitCode != 0) {
            val msg =
                if (result.timedOut) Strings.coreHostDebianTimeout()
                else result.stderr.trim().takeLast(200).ifEmpty { Strings.coreNotConnected() }
            return SshGResult(error = msg)
        }
        val lines = result.stdout.lines()
        val markerIdx = lines.indexOf("__ZETA_SSHG__")
        if (markerIdx < 0) return SshGResult(error = Strings.coreNotConnected())
        var home = local.home
        var user = ""
        for (i in 0 until markerIdx) {
            val line = lines[i]
            if (line.startsWith("__ZETA_HOME__=")) home = line.removePrefix("__ZETA_HOME__=")
            if (line.startsWith("__ZETA_USER__=")) user = line.removePrefix("__ZETA_USER__=")
        }
        val body = lines.drop(markerIdx + 1).joinToString("\n")
        return SshGResult(home = home, user = user, output = body)
    }

    /**
     * 按 `userknownhostsfile` 逐文件执行 `ssh-keygen -F <lookupKey> -f <file>`，经 Go `ssh.ParseKnownHosts`
     * 解析散列与普通记录。
     */
    private fun queryKnownHosts(
        local: LinuxShell,
        links: SshLinks,
        lookupKey: String,
        files: List<String>,
    ): List<String> {
        if (lookupKey.isEmpty() || files.isEmpty()) return emptyList()
        val lookupQ = LinuxEnv.quote(lookupKey)
        val fileArgs = files.joinToString(" ") { LinuxEnv.quote(it) }
        val script =
            """
            for f in $fileArgs; do
              [ -f "${'$'}f" ] && [ -r "${'$'}f" ] || continue
              ssh-keygen -F $lookupQ -f "${'$'}f" 2>/dev/null || true
            done
            exit 0
            """
                .trimIndent()
        val res = local.run(script, timeoutMs = 15_000, plain = true)
        if (res.exitCode != 0 || res.stdout.isBlank()) return emptyList()
        return links
            .parseSshConfig(target = lookupKey, knownHostsOutput = res.stdout)
            .trustedHostKeys
    }

    /** 过滤存在的候选私钥文件并读取明文到内存（不写入密钥库，忽略超大或不可读文件）。 */
    private fun readExistingIdentities(
        local: LinuxShell,
        files: List<String>,
        passphrases: Map<String, String>,
    ): List<SshLinks.MemoryKeyCandidate> {
        val out = ArrayList<SshLinks.MemoryKeyCandidate>()
        val limit = ImportedKeyStore.MAX_KEY_BYTES
        for (path in files) {
            val q = LinuxEnv.quote(path)
            val script =
                """
                f=$q
                [ -f "${'$'}f" ] && [ -r "${'$'}f" ] || exit 2
                sz=${'$'}(wc -c < "${'$'}f" 2>/dev/null || echo 0)
                [ "${'$'}sz" -gt 0 ] && [ "${'$'}sz" -le $limit ] || exit 3
                cat -- "${'$'}f"
                """
                    .trimIndent()
            val res = local.run(script, timeoutMs = 10_000, plain = true)
            if (res.exitCode == 0 && res.stdout.contains("PRIVATE KEY")) {
                out +=
                    SshLinks.MemoryKeyCandidate(
                        id = path,
                        name = DebianSshKeys.defaultName(path),
                        pem = res.stdout,
                        passphrase = passphrases[path].orEmpty(),
                    )
            }
        }
        return out
    }
}
