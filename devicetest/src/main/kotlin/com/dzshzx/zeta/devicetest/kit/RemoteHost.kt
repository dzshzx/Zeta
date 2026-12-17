package com.dzshzx.zeta.devicetest.kit

import android.util.Base64
import java.net.HttpURLConnection
import java.net.URL
import org.json.JSONArray
import org.json.JSONObject

/**
 * 隔离的远程 SSH 测试主机夹具（由 `tools/devicetest` 在宿主机拉起临时 OpenSSH `sshd` 与本地控制端点， 经 `adb reverse` 暴露到模拟器
 * `127.0.0.1`，不依赖手机 Debian）。
 *
 * 约定参数（`am instrument -e`）：
 * - `remoteHost`（默认 `127.0.0.1`）、`remotePort`、`remoteUser`、`remoteHome`、`remoteHostKey`（纯 base64）
 * - `remoteCtlUrl`、`remoteCtlToken`（控制端点，提供 `/exec` 与 `/restart-sshd`）
 * - `remoteKeyPath`（可选，设备侧临时私钥路径）、`remotePhoneBin`（可选，远端测试版 `zeta-phone-use` 路径）
 */
object RemoteHost {
    const val DEFAULT_ID = "r-devicetest"
    const val DEFAULT_NAME = "测试主机"

    private const val AUTH_BACKUP_NAME = ".zeta-devicetest-auth-bak"

    @Volatile private var preflightDone = false

    val configured: Boolean
        get() =
            !Device.arg("remotePort").isNullOrBlank() &&
                !Device.arg("remoteHome").isNullOrBlank() &&
                !Device.arg("remoteCtlUrl").isNullOrBlank()

    val host: String
        get() = Device.arg("remoteHost")?.takeIf { it.isNotBlank() } ?: "127.0.0.1"

    val port: Int
        get() =
            reqArg("remotePort").toIntOrNull()
                ?: throw AssertionError("remotePort 不是有效端口号：${Device.arg("remotePort")}")

    val user: String
        get() = reqArg("remoteUser")

    val home: String
        get() = reqArg("remoteHome")

    /** 主机 Ed25519 公钥的纯 base64（与 `remoteHosts[].hostKey` 一致；兼容带算法前缀的输入）。 */
    val hostKey: String
        get() {
            val raw = reqArg("remoteHostKey").trim()
            val parts = raw.split(Regex("\\s+"))
            return if (parts.size >= 2 && parts[0].startsWith("ssh-")) parts[1] else raw
        }

    val keyPath: String?
        get() = Device.arg("remoteKeyPath")?.takeIf { it.isNotBlank() }

    val phoneBin: String?
        get() = Device.arg("remotePhoneBin")?.takeIf { it.isNotBlank() }

    private val ctlUrl: String
        get() = reqArg("remoteCtlUrl").trimEnd('/')

    private val ctlToken: String
        get() = reqArg("remoteCtlToken")

    val target: String
        get() = "$user@$host:$port"

    val hostsDir: String
        get() = "$home/.cache/zeta-dev/hosts"

    val binDir: String
        get() = "$home/.cache/zeta-dev/bin"

    val filesDir: String
        get() = "$home/.cache/zeta-dev/files"

    /** 远端时间戳记号文件，供 [FakeLog] 与 [ToolResults] 用 `find -newer` 过滤本用例产生的托管日志。 */
    val MARK: String
        get() = "$home/.cache/zeta-dev/devicetest.mark"

    private val authBackup: String
        get() = "$home/.ssh/$AUTH_BACKUP_NAME"

    private fun reqArg(name: String): String =
        Device.arg(name)?.takeIf { it.isNotBlank() }
            ?: throw AssertionError("缺少远程测试主机参数 $name（请通过 tools/devicetest 运行）")

    /** 经宿主机控制端点在临时 [home] 中执行 bash 脚本，返回退出码与输出。 */
    fun run(script: String, timeoutSec: Int = 60): Device.Result {
        val began = android.os.SystemClock.uptimeMillis()
        val payload =
            JSONObject()
                .put("script", script)
                .put("timeoutSec", timeoutSec)
                .toString()
                .toByteArray()
        val body = postJson("/exec", payload, (timeoutSec + 15) * 1000)
        val json = JSONObject(body)
        val result =
            Device.Result(
                out = json.optString("out"),
                err = json.optString("err"),
                code = json.optInt("code", -1),
            )
        trace("remote", began, script.lineSequence().firstOrNull().orEmpty())
        return result
    }

    /** 同 [run]，退出码非 0 时立即断言失败。 */
    fun sh(script: String, timeoutSec: Int = 60): String {
        val r = run(script, timeoutSec)
        if (!r.ok) throw AssertionError("远程测试主机命令失败：${script.take(300)}\n$r")
        return r.out
    }

    /** 向远端临时主机写入文件（自动建父目录并设权限）。 */
    fun writeFile(path: String, data: ByteArray, mode: String = "644") {
        val encoded = Base64.encodeToString(data, Base64.DEFAULT)
        val dir = path.substringBeforeLast('/', "")
        val mkdir = if (dir.isNotEmpty()) "mkdir -p ${Device.q(dir)} && " else ""
        sh(
            "${mkdir}base64 -d > ${Device.q(path)} <<'@@ZETA_DATA@@'\n$encoded@@ZETA_DATA@@\nchmod $mode ${Device.q(path)}",
        )
    }

    /** 读取远端二进制文件（如录屏 MP4）。 */
    fun readFile(path: String): ByteArray {
        val b64 = sh("base64 ${Device.q(path)}")
        return if (b64.isBlank()) ByteArray(0) else Base64.decode(b64, Base64.DEFAULT)
    }

    /** 重启远端临时 `sshd`（清理 `PerSourcePenalties`，或在修改 `authorized_keys` 后生效）。 */
    fun restartSshd() {
        postJson("/restart-sshd", ByteArray(0), 20_000)
    }

    /**
     * 预检远端测试环境（每次测试运行仅执行一次）：
     * 1. 临时 `HOME` 存在且可写；
     * 2. Bash 支持数组与 `coproc`，且存在 `jq`、`flock`（`fake-claude.sh` 依赖）；
     * 3. 若传入 `remotePhoneBin`（`FAKE_CLAUDE_PHONE_BIN`），验证其指向可执行文件。
     */
    fun preflight() {
        if (preflightDone) return
        val checkPhone =
            phoneBin?.let {
                "test -x ${Device.q(it)} || { echo 'FAKE_CLAUDE_PHONE_BIN 不可执行: '${Device.q(it)} >&2; exit 1; }"
            } ?: ":"
        sh(
            """
            set -e
            [ -d ${Device.q(home)} ] && [ -w ${Device.q(home)} ] || { echo "临时 HOME 不可写: $home" >&2; exit 1; }
            bash -c 'declare -A a=([k]=v); [ "${'$'}{a[k]}" = v ]; coproc p { echo ok; }; read -r x <&"${'$'}{p[0]}"; wait "${'$'}p_PID"; [ "${'$'}x" = ok ]'
            command -v jq >/dev/null
            command -v flock >/dev/null
            $checkPhone
            """
                .trimIndent(),
        )
        preflightDone = true
    }

    /**
     * 把测试版自己的 Keystore 公钥（`${Zeta.DATA}/files/zeta_ssh.pub`）写入远端 `authorized_keys`（幂等）。
     * 若测试版尚未生成公钥文件（首次冷启动前）则跳过，冷启动后再补写。
     */
    fun authorizeZetaKey() {
        val pub = Device.run("cat ${Zeta.DATA}/files/zeta_ssh.pub 2>/dev/null").out.trim()
        if (pub.isEmpty()) return
        sh(
            """
            set -e
            mkdir -p ${Device.q("$home/.ssh")} && chmod 700 ${Device.q("$home/.ssh")}
            auth=${Device.q("$home/.ssh/authorized_keys")}
            touch "${'$'}auth" && chmod 600 "${'$'}auth"
            grep -qxF ${Device.q(pub)} "${'$'}auth" || printf '%s\n' ${Device.q(pub)} >> "${'$'}auth"
            """
                .trimIndent(),
        )
    }

    /** 构造一条直连远程主机配置（`via=direct`）。 */
    fun host(
        id: String = DEFAULT_ID,
        name: String = DEFAULT_NAME,
        key: String = "zeta",
    ): JSONObject =
        JSONObject()
            .put("id", id)
            .put("name", name)
            .put("target", target)
            .put("home", home)
            .put("cwd", home)
            .put("via", "direct")
            .put("hostKey", hostKey)
            .put("key", key)

    /** 设测试版的远程主机基准配置并切到默认远程主机（不记录 orig，跨用例复用）。 */
    fun ensureBaseline() {
        preflight()
        authorizeZetaKey()
        HubPrefs.baseline(
            "remoteHosts" to JSONArray().put(host()).toString(),
            "backend" to DEFAULT_ID,
        )
    }

    /**
     * 把测试版的远程主机设成只有这一台直连测试主机并切过去（经 [HubPrefs.set] 写入，[ZetaRule] 结束时自动恢复）。 改完后测试版处于停止状态，之后需调用
     * [Zeta.coldStart] 或 [Zeta.launch]。
     */
    fun use(
        id: String = DEFAULT_ID,
        name: String = DEFAULT_NAME,
        key: String = "zeta",
    ) {
        preflight()
        if (key == "zeta") authorizeZetaKey()
        HubPrefs.set(
            "remoteHosts" to JSONArray().put(host(id, name, key)).toString(),
            "backend" to id,
        )
    }

    /** 刷新远端时间戳记号文件。 */
    fun touchMark(path: String = MARK) {
        val dir = path.substringBeforeLast('/', "")
        val mkdir = if (dir.isNotEmpty()) "mkdir -p ${Device.q(dir)} && " else ""
        sh("${mkdir}touch ${Device.q(path)}")
    }

    fun alive(pid: Int): Boolean = run("kill -0 $pid 2>/dev/null").ok

    fun kill(pid: Int) {
        run("kill $pid 2>/dev/null || true")
    }

    /** 备份远端 `authorized_keys`，供 `RemoteDirectTest` 切换成仅允许导入密钥后在收尾还原。 */
    fun backupAuthorizedKeys() {
        val auth = "$home/.ssh/authorized_keys"
        sh(
            """
            set -e
            mkdir -p ${Device.q("$home/.ssh")} && chmod 700 ${Device.q("$home/.ssh")}
            touch ${Device.q(auth)} && chmod 600 ${Device.q(auth)}
            cp -a ${Device.q(auth)} ${Device.q(authBackup)}
            """
                .trimIndent(),
        )
    }

    fun hasAuthBackup(): Boolean = configured && run("[ -f ${Device.q(authBackup)} ]").ok

    fun restoreAuthorizedKeys() {
        if (!configured) return
        val auth = "$home/.ssh/authorized_keys"
        sh(
            """
            set -e
            if [ -f ${Device.q(authBackup)} ]; then
              mv ${Device.q(authBackup)} ${Device.q(auth)}
              chmod 600 ${Device.q(auth)}
            fi
            """
                .trimIndent(),
        )
        try {
            restartSshd()
        } catch (_: Throwable) {
            // 收尾阶段尽力重启 sshd，不覆盖主断言
        }
    }

    /** 结束测试版以断开全部直连 SSH 会话。 */
    fun dropConnections() {
        Zeta.forceStop()
    }

    /** 测试版进程树下是否存在外部 `ssh` 子进程（直连模式应始终为空）。 */
    fun appSshPids(): Set<Int> {
        val app = Zeta.pid() ?: return emptySet()
        val parent = mutableMapOf<Int, Int>()
        val name = mutableMapOf<Int, String>()
        for (line in Device.sh("ps -A -o PID,PPID,NAME").lines().drop(1)) {
            val f = line.trim().split(Regex("\\s+"))
            val pid = f.getOrNull(0)?.toIntOrNull() ?: continue
            parent[pid] = f.getOrNull(1)?.toIntOrNull() ?: continue
            name[pid] = f.getOrNull(2).orEmpty()
        }
        return name.filterValues { it == "ssh" }.keys.filter { descends(it, app, parent) }.toSet()
    }

    private fun descends(pid: Int, root: Int, parent: Map<Int, Int>): Boolean {
        var q = parent[pid]
        while (q != null && q > 1) {
            if (q == root) return true
            q = parent[q]
        }
        return false
    }

    private fun postJson(path: String, body: ByteArray, readTimeoutMs: Int): String {
        val conn = (URL("$ctlUrl$path").openConnection() as HttpURLConnection)
        try {
            conn.requestMethod = "POST"
            conn.connectTimeout = 10_000
            conn.readTimeout = readTimeoutMs
            conn.doOutput = true
            conn.setRequestProperty("Authorization", "Bearer $ctlToken")
            conn.setRequestProperty("Content-Type", "application/json; charset=utf-8")
            conn.outputStream.use { it.write(body) }
            val status = conn.responseCode
            val stream = if (status in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
            if (status !in 200..299) {
                throw AssertionError("远程控制端点 $path 返回 HTTP $status：$text")
            }
            return text
        } finally {
            conn.disconnect()
        }
    }
}
