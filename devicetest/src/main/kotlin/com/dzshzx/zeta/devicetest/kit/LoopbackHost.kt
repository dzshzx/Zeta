package com.dzshzx.zeta.devicetest.kit

import org.json.JSONArray
import org.json.JSONObject

/**
 * 把设备自己的 Debian 当远程主机：那里的 sshd 只听 127.0.0.1:8022，测试版连 ssh://<Linux 用户>@127.0.0.1:8022 就是连回自己。
 *
 * 设备上要先准备好（一次）：在测试版的设置 › Linux 环境 › SSH 服务里装上 sshd，Linux 用户有一把密钥、它的公钥在自己的 authorized_keys 里。
 * 模拟器重启过、sshd 没在听时，[ensureSshd] 用测试版的进入脚本把它起上。只在模拟器上用（tools/devicetest 只连模拟器）：手机 Debian 的 sshd 和
 * authorized_keys 是用户在用的。
 */
object LoopbackHost {
    val target: String
        get() = "ssh://${Zeta.linuxUser}@127.0.0.1:8022"

    /**
     * 进 Debian 的脚本：从装着的测试版里取出它的 assets/zeta_enter.sh（Zeta 起 sshd 时写成 /data/local/zeta/debian.sh
     * 的就是它），放到 tools/vd 放的同一个位置。每个测试进程取一次，和测试版的版本一致，不靠设备上碰巧留着的那份。
     */
    private val enter: String by lazy {
        val path = "/data/local/tmp/zeta-enter.sh"
        Device.sh(
            """
            apk=${'$'}(pm path ${Zeta.PKG} | sed -n 's/^package://p' | head -n 1)
            unzip -p "${'$'}apk" assets/zeta_enter.sh > $path.new && [ -s $path.new ] && mv $path.new $path
            """
                .trimIndent(),
        )
        path
    }

    /** 以 Linux 用户在 Debian 里跑 [script]（同 vd debian），失败即断言失败；返回标准输出。 */
    fun debian(script: String): String =
        Device.sh(
            "sh $enter /usr/sbin/runuser -l ${Zeta.linuxUser} -c ${Device.q(script)} </dev/null",
        )

    /** 127.0.0.1:8022 上有 sshd 在听（设备上的 netstat 加了 -l 也列已经连上的：列全部、只认 LISTEN）。 */
    fun listening(): Boolean =
        Device.run("netstat -atn 2>/dev/null | grep -q '127.0.0.1:8022 .*LISTEN'").ok

    /** sshd 没在听就用进入脚本起上（它自己转到后台），等它听上。 */
    fun ensureSshd() {
        if (listening()) return
        if (!Device.run("[ -x ${Zeta.ROOTFS}/usr/sbin/sshd ]").ok)
            throw AssertionError("设备的 Debian 里没装 sshd：在测试版的设置 › Linux 环境 › SSH 服务里装上")
        Device.sh(
            "sh $enter /bin/bash -c 'mkdir -p /run/sshd && /usr/sbin/sshd' </dev/null >/dev/null 2>&1",
        )
        waitUntil("Debian 的 sshd 听上 127.0.0.1:8022", 15_000) { listening() }
    }

    /**
     * 重启 Debian 里的 sshd：OpenSSH 会记下认证失败过的来源，一阵子不让它连（PerSourcePenalties），重启就清掉；改了 authorized_keys
     * 后也用它。结束根目录是 Debian 的全部 sshd 进程（监听的和各个会话），等它们都没了、端口不听了再起新的。
     */
    fun restartSshd() {
        val pids = sshdPids()
        if (pids.isNotEmpty()) {
            Device.run("kill ${pids.joinToString(" ")}")
            waitUntil("Debian 的 sshd 进程 $pids 结束", 5_000) { pids.none(Zeta::alive) }
        }
        waitUntil("旧的 sshd 不再听 127.0.0.1:8022", 10_000) { !listening() }
        ensureSshd()
    }

    // 先用 ps 按进程名（comm）挑出 sshd，再逐个看根目录：逐个进程读 /proc 要两秒。OpenSSH 改了进程标题，pidof 认不出
    private fun sshdPids(): List<Int> =
        Device.run(
                """
                for p in ${'$'}(ps -A -o PID,NAME | awk '${'$'}2 == "sshd" { print ${'$'}1 }'); do
                  [ "${'$'}(readlink /proc/${'$'}p/root)" = ${Zeta.ROOTFS} ] && echo ${'$'}p
                done
                true
                """
                    .trimIndent(),
            )
            .out
            .lines()
            .mapNotNull { it.trim().toIntOrNull() }

    /** 一台远程主机的设置（设备清单 remoteHosts 里的一项），家目录和工作目录都是 Linux 用户的家目录。 */
    fun host(id: String, name: String, target: String, via: String? = null): JSONObject {
        val home = "/home/${Zeta.linuxUser}"
        return JSONObject()
            .put("id", id)
            .put("name", name)
            .put("target", target)
            .put("home", home)
            .put("cwd", home)
            .apply { if (via != null) put("via", via) }
    }

    /**
     * 起好 sshd，把测试版的远程主机设成只有这一台「回环」（[via] 给了就写进连法），侧栏切到它。改完测试版是停着的，之后要 [Zeta.launch]；[ZetaRule]
     * 结束时改回 remoteHosts、backend。
     */
    fun use(id: String, via: String? = null) {
        ensureSshd()
        HubPrefs.set(
            "remoteHosts" to JSONArray().put(host(id, "回环", target, via)).toString(),
            "backend" to id,
        )
    }

    /**
     * Debian 里 Zeta 的 ssh 主连接（ControlMaster）：OpenSSH 把它的进程标题改成「ssh: <ControlPath> [mux]」。用 CMDLINE
     * 列：ARGS 列会去掉第一个参数里最后一个 / 之前的部分，标题只剩「zeta-… [mux]」。
     */
    fun controlMasters(): List<Int> =
        Device.sh("ps -A -w -o PID,CMDLINE").lines().mapNotNull { line ->
            val pid = line.trim().substringBefore(' ').toIntOrNull()
            pid.takeIf { MASTER.containsMatchIn(line.trim().substringAfter(' ')) }
        }

    private val MASTER = Regex("""^\s*ssh: .*/\.ssh/zeta-.* \[mux]""")

    /** 收掉测试连远程主机留下的进程（测试结束前调）：结束测试版，它底下的 ssh 跟着没了；ssh 主连接自己转到了后台、不随测试版结束，另外结束它们。 */
    fun dropConnections() {
        Zeta.forceStop()
        val masters = controlMasters()
        if (masters.isEmpty()) return
        Device.run("kill ${masters.joinToString(" ")}")
        waitUntil("ssh 主连接 $masters 结束", 5_000) { masters.none(Zeta::alive) }
    }

    /** 测试版主进程底下名字是 ssh 的子孙进程（经 Debian 的 OpenSSH 连远程主机时才有）。 */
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
}
