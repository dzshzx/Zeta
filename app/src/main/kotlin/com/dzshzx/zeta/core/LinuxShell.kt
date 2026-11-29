package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.diag.DiagEvents
import com.dzshzx.zeta.i18n.Strings
import java.security.MessageDigest

/**
 * 以普通用户身份跑命令的本机 Linux 环境：手机里的 Debian（[EnvShell]）。 本机文件浏览、共享文件夹管理与环境检查经它单次进 Debian 执行；远程主机与常驻会话由 Go
 * 共用中枢 `zeta-hub` 接管。 测试里可替换为对着临时 HOME 的假 shell。
 */
interface LinuxShell {
    /** 这个用户的家目录。 */
    val home: String

    /** 起一个进程跑 [command]（交给登录 shell 的一段命令），调用方负责读写和收尾。 */
    fun start(command: String): Process

    /** 同 [start]，只用 bash、coreutils 和按绝对路径执行的 zeta-helper。 */
    fun startPlain(command: String): Process = start(command)

    /** 结束 [start] 起的进程，连同它派生的子进程。 */
    fun kill(process: Process)

    /**
     * 跑完 [command] 收齐输出；[stdin] 写进标准输入后关掉。到 [timeoutMs] 还没结束就结束它，结果标成超时（[CommandResult.timedOut]）。
     * [plain] 为真时经 [startPlain] 起。
     */
    fun run(
        command: String,
        stdin: String? = null,
        timeoutMs: Long = 30_000,
        plain: Boolean = false,
    ): CommandResult = run(command, stdin?.toByteArray(), timeoutMs, plain)

    /** 同上，标准输入是原样的字节。 */
    fun run(
        command: String,
        stdin: ByteArray?,
        timeoutMs: Long,
        plain: Boolean = false,
    ): CommandResult =
        RootExec.capture(
                if (plain) startPlain(command) else start(command),
                stdin,
                timeoutMs,
                ::kill,
            )
            .also { DiagEvents.linuxRun(command, it) }
}

/** 手机里的 Debian：经 su 进去（[LinuxEnv]）。 */
class EnvShell(private val config: LinuxEnvConfig) : LinuxShell {
    override val home: String
        get() = config.home

    override fun start(command: String): Process = LinuxEnv.start(config, command)

    override fun kill(process: Process) = RootExec.kill(process)
}

/** 跑本机 Debian 里 zeta-helper 的一个子命令（子命令、参数）。 */
typealias HelperRun = (subcommand: String, arguments: List<String>) -> HelperResult

/** zeta-helper 跑一个子命令的结果：退出码 0 才算跑成，命令里的出错写在输出的 JSON 里；非 0 时原因在标准错误。 */
sealed interface HelperResult {
    class Ok(val output: String) : HelperResult

    class Failed(val reason: String) : HelperResult

    val outputOrNull: String?
        get() = (this as? Ok)?.output

    companion object {
        fun of(result: CommandResult?): HelperResult =
            when {
                result == null -> Failed(Strings.coreCantEnterLinuxEnv())
                result.exitCode == 0 -> Ok(result.stdout)
                result.timedOut -> Failed(Strings.coreHelperTimeout())
                else ->
                    Failed(
                        result.stderr.trim().takeLast(300).ifEmpty {
                            Strings.coreHelperExit(result.exitCode.toString())
                        },
                    )
            }
    }
}

/**
 * 手机本机 Debian 单次执行 `zeta-helper` 子命令（`ls`、`read`、`mounts`、`core-takeover`、`file-image`）： 仅服务本机
 * Debian（[EnvShell]），与 Go `client/hostlink.Program` 共用同一安装路径
 * `~/.cache/<linuxName>/bin/zeta-helper-<hash>`。
 */
class LocalHelper(
    private val readAsset: (String) -> ByteArray,
    private val linuxName: String,
) {
    private val binaries: Map<String, ByteArray> by lazy {
        ARCHES.associateWith { readAsset("zeta-helper/linux-$it") }
    }

    private val version: String by lazy {
        val digest = MessageDigest.getInstance("SHA-256")
        ARCHES.forEach { digest.update(binaries.getValue(it)) }
        digest.digest().joinToString("") { "%02x".format(it) }.take(16)
    }

    private val fileExpr: String
        get() = "\"\$HOME/.cache/$linuxName/bin/zeta-helper-$version\""

    private val dirExpr: String
        get() = "\"\$HOME/.cache/$linuxName/bin\""

    /** 在本机 Debian [shell] 里跑 [subcommand]，未安装时自动从 APK 资产写入一次再执行。 */
    fun run(
        shell: LinuxShell,
        subcommand: String,
        arguments: List<String> = emptyList(),
        timeoutMs: Long = 30_000,
    ): CommandResult {
        val cmd = command(subcommand, arguments)
        val first = shell.run(cmd, timeoutMs = timeoutMs, plain = true)
        val machine = missingMachine(first) ?: return first
        val installed = install(shell, machine, timeoutMs)
        if (installed.exitCode != 0) return installed
        return shell.run(cmd, timeoutMs = timeoutMs, plain = true)
    }

    private fun command(subcommand: String, arguments: List<String>): String =
        "f=$fileExpr; [ -x \"\$f\" ] || { echo \"$MISSING_MARK \$(uname -m)\" >&2; exit $MISSING_CODE; }; " +
            "exec \"\$f\" $subcommand" +
            arguments.joinToString("") { " " + LinuxEnv.quote(it) }

    private fun missingMachine(result: CommandResult): String? {
        if (result.exitCode != MISSING_CODE) return null
        val line =
            result.stderr.lineSequence().firstOrNull { it.startsWith("$MISSING_MARK ") }
                ?: return null
        return line.removePrefix("$MISSING_MARK ").trim().ifEmpty { null }
    }

    private fun install(shell: LinuxShell, machine: String, timeoutMs: Long): CommandResult {
        val arch =
            RemoteHosts.archOf(machine)
                ?: return CommandResult(
                    MISSING_CODE,
                    "",
                    Strings.coreHostUnsupported("Linux $machine"),
                )
        val data = binaries.getValue(arch)
        val script =
            "d=$dirExpr; f=$fileExpr; mkdir -p \"\$d\" || exit 1; " +
                "t=\"\$d/.zeta-helper.\$\$.tmp\"; cat > \"\$t\" || { rm -f \"\$t\"; exit 1; }; " +
                "chmod 755 \"\$t\" && mv -f \"\$t\" \"\$f\""
        return shell.run(script, data, maxOf(timeoutMs, 60_000L), plain = true)
    }

    companion object {
        private val ARCHES = listOf("arm64", "amd64")
        private const val MISSING_CODE = 127
        private const val MISSING_MARK = "zeta-helper-missing"
    }
}
