package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.ssh.SSH_CONNECTION_FAILED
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
    /** 将已探测到的命令行工具版本与系统信息拼成一行摘要。 */
    fun probeSummary(
        claude: String,
        agy: String,
        system: String,
        codex: String = "",
    ): String =
        listOfNotNull(
                claude.takeIf { it.isNotBlank() }?.let { "Claude Code $it" },
                agy.takeIf { it.isNotBlank() }?.let { "Antigravity $it" },
                codex.takeIf { it.isNotBlank() }?.let { "Codex $it" },
                system.takeIf { it.isNotBlank() },
            )
            .joinToString(" · ")

    /** 给设备起的名字有没有问题：太长、和别的设备（[others] 是它们现在的名字，不含它自己）重名。空的是不起名字，没问题；没问题返回 null。 */
    fun nameProblem(name: String, others: List<String>): String? {
        val clean = name.trim()
        return when {
            clean.length > 40 -> Strings.coreHostNameTooLong()
            clean.isNotEmpty() && clean in others -> Strings.coreHostNameTaken(clean)
            else -> null
        }
    }

    /** 「连接」关着的远程主机怎样（主机页的开关下面、聊天页的已断开说明）。 */
    val OFF_NOTE: String
        get() = Strings.coreHostOffNote()

    /**
     * 连上以后在那边查的几样：家目录、claude 在不在、什么版本，系统和 CPU（zeta-helper 只有 Linux 的 arm64、amd64 两份）。 每样一行
     * `zeta_<名字> <值>`， 查不到的值是空的。登录 shell 打出来的别的行（欢迎语之类）跳过。
     */
    val ProbeScript =
        """
        PATH="${'$'}PATH:${'$'}HOME/.local/bin"
        printf 'zeta_home %s\n' "${'$'}HOME"
        printf 'zeta_claude %s\n' "${'$'}(claude --version 2>/dev/null | head -n 1)"
        printf 'zeta_agy %s\n' "${'$'}(agy --version 2>/dev/null | head -n 1)"
        printf 'zeta_codex %s\n' "${'$'}(codex --version 2>/dev/null | head -n 1)"
        printf 'zeta_system %s\n' "${'$'}(uname -sm 2>/dev/null)"
        printf 'zeta_hostname %s\n' "${'$'}(uname -n 2>/dev/null)"
        """
            .trimIndent()

    private fun extractVersion(raw: String): String =
        Regex("""\d+\.\d+[\w.-]*""").find(raw)?.value ?: raw.trim()

    /**
     * 连一次 [target] 查到的情况。直连的 [Ok.hostKey] 是对方的主机公钥（base64），加主机时记下；[Ok.hostname] 是它报的主机名，查不到时为 null。
     */
    sealed interface Probe {
        data class Ok(
            val home: String,
            val claude: String,
            val system: String,
            val hostKey: String? = null,
            val hostname: String? = null,
            val agy: String = "",
            val matchedKey: String? = null,
            val token: String? = null,
            val codex: String = "",
        ) : Probe

        data class Failed(val reason: String) : Probe

        /** 直连时对方的主机公钥和记下的不一样；[hostKey] 是对方现在的。 */
        data class HostKeyChanged(val hostKey: String) : Probe
    }

    /** 跑 [ProbeScript] 的结果（[result]）怎么看；直连时带上看到的主机公钥 [hostKey] 与试通的私钥 [matchedKey]。 */
    fun parseProbe(
        result: CommandResult,
        hostKey: String? = null,
        matchedKey: String? = null,
    ): Probe {
        val values =
            result.stdout
                .lineSequence()
                .filter { it.startsWith("zeta_") }
                .associate { line ->
                    line.substringBefore(' ').removePrefix("zeta_") to
                        line.substringAfter(' ', "").trim()
                }
        val home = values["home"].orEmpty()
        val claude = values["claude"].orEmpty().substringBefore(" (").trim()
        val agy = extractVersion(values["agy"].orEmpty())
        val codex = extractVersion(values["codex"].orEmpty())
        val system = values["system"].orEmpty()
        return when {
            result.timedOut -> Probe.Failed(Strings.coreConnectionTimeout())
            result.exitCode == SSH_CONNECTION_FAILED || home.isEmpty() ->
                Probe.Failed(sshProblem(result.stderr))
            claude.isEmpty() && agy.isEmpty() && codex.isEmpty() ->
                Probe.Failed(Strings.coreHostNoClaude())
            !helperRuns(system) ->
                Probe.Failed(
                    Strings.coreHostUnsupported(system.ifEmpty { Strings.coreHostUnknownSystem() }),
                )
            else ->
                Probe.Ok(
                    home,
                    claude,
                    system,
                    hostKey,
                    values["hostname"]?.ifEmpty { null },
                    agy,
                    matchedKey,
                    codex = codex,
                )
        }
    }

    /** `uname -m` 报的机器名换成 zeta-helper 的架构名；不支持的架构返回 null。 */
    fun archOf(machine: String): String? =
        when (machine.trim()) {
            "aarch64",
            "arm64" -> "arm64"
            "x86_64",
            "amd64" -> "amd64"
            else -> null
        }

    /** `uname -sm` 报的 [system] 上 zeta-helper 跑得起来：Linux，CPU 是 arm64 或 amd64。 */
    fun helperRuns(system: String): Boolean =
        system.startsWith("Linux ") && archOf(system.substringAfterLast(' ')) != null

    /** 直连地址的写法。 */
    val DIRECT_TARGET_HINT: String
        get() = Strings.coreHostDirectHint()

    /** 把用户输入解析为直连地址 `用户@主机[:端口]`（[SshTarget]）；格式不对时是 null。 */
    fun directTarget(text: String): String? = SshTarget.parse(text)?.toString()

    /** 给人看的地址：写明用户的按直连的写法（不带 ssh://），别名原样。 */
    fun displayTarget(target: String): String = SshTarget.parse(target)?.toString() ?: target

    fun encodeKey(blob: ByteArray): String = Base64.getEncoder().encodeToString(blob)

    /** base64 的主机公钥，坏的、认不得的（[SshKey.hostKeyType]）是 null。 */
    fun decodeKey(text: String): ByteArray? = runCatching {
        Base64.getDecoder().decode(text)
    }
        .getOrNull()
        ?.takeIf { SshKey.hostKeyType(it) != null }

    /** 主机公钥 [text]（[encodeKey] 的结果）的指纹，坏的是 null。 */
    fun fingerprint(text: String): String? = decodeKey(text)?.let(SshKey::fingerprint)

    /** ssh 连不上时它在标准错误里说的原因，翻成一句话；认不出的原样给最后一行。 */
    fun sshProblem(stderr: String): String {
        val text = stderr.trim()
        return when {
            text.contains("Permission denied") -> Strings.coreSshKeyRejected()
            text.contains("Could not resolve hostname") -> Strings.coreSshHostNotFound()
            text.contains("Host key verification failed") ||
                text.contains("REMOTE HOST IDENTIFICATION HAS CHANGED") ->
                Strings.coreSshHostKeyChanged()
            text.contains("timed out") -> Strings.coreConnectionTimeout()
            text.contains("Connection refused") -> Strings.coreSshRefused()
            text.contains("No route to host") || text.contains("Network is unreachable") ->
                Strings.coreSshUnreachable()
            text.isEmpty() -> Strings.coreNotConnected()
            else -> text.lines().last().take(200)
        }
    }
}
