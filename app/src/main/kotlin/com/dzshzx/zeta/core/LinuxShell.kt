package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.diag.DiagEvents
import com.dzshzx.zeta.i18n.Strings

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
 * 手机本机 Debian 单次执行 `zeta-helper` 子命令（`ls`、`read`、`mounts`、`core-takeover`、`file-image`）：仅服务本机
 * Debian（[EnvShell]）。程序由中枢装（[ensure]，即 `local.ensure_helper`，和会话列表、对话起 serve 时装的是同一套
 * `client/hostlink.Program.Ensure`：留最近两份、`zeta-helper` 链接指向新装的），返回装好的那一份相对家目录的路径。
 * 第一次用时要一次；之后那一份被别的版本的客户端清掉了（跑的时候报没装）再要一次。
 */
class LocalHelper(private val ensure: () -> Result<String>) {
    @Volatile private var path: String? = null

    /** 在本机 Debian [shell] 里跑 [subcommand]；还没装、或装的那份不在了时先经中枢装上。 */
    fun run(
        shell: LinuxShell,
        subcommand: String,
        arguments: List<String> = emptyList(),
        timeoutMs: Long = 30_000,
    ): CommandResult {
        val known =
            path
                ?: install().getOrElse {
                    return failed(it)
                }
        val first =
            shell.run(command(known, subcommand, arguments), timeoutMs = timeoutMs, plain = true)
        if (!missing(first)) return first
        path = null
        val again =
            install().getOrElse {
                return failed(it)
            }
        return shell.run(command(again, subcommand, arguments), timeoutMs = timeoutMs, plain = true)
    }

    private fun install(): Result<String> = ensure().onSuccess { path = it }

    private fun failed(error: Throwable) =
        CommandResult(MISSING_CODE, "", error.message ?: Strings.coreCantEnterLinuxEnv())

    private fun command(path: String, subcommand: String, arguments: List<String>): String =
        "f=\"\$HOME\"/${LinuxEnv.quote(path)}; [ -x \"\$f\" ] || { echo $MISSING_MARK >&2; exit $MISSING_CODE; }; " +
            "exec \"\$f\" $subcommand" +
            arguments.joinToString("") { " " + LinuxEnv.quote(it) }

    private fun missing(result: CommandResult): Boolean =
        result.exitCode == MISSING_CODE && result.stderr.lineSequence().any { it == MISSING_MARK }

    companion object {
        private const val MISSING_CODE = 127
        private const val MISSING_MARK = "zeta-helper-missing"
    }
}
