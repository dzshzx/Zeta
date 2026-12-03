package com.dzshzx.zeta.devicetest.kit

import org.json.JSONObject

/**
 * 测试版 zeta-hub 子进程的退出记录（files/diag/hub-exits.json，app 的 core/diag/HubExits.kt 写）：累计启动 `starts`、累计退出
 * `exits`、 连续启动失败 `failures`。故意弄崩子进程的测试开头 [save]，结束时 [restore]，不给诊断页和后面的测试留下这次造成的记录。
 */
object HubExits {
    const val FILE = "${Zeta.DATA}/files/diag/hub-exits.json"

    /** 存下来的一份：[text] 是文件原文，开跑前没有这份文件时为 null。 */
    class Saved(val text: String?) {
        private val json = text?.let(::JSONObject) ?: JSONObject()
        val starts: Int
            get() = json.optInt("starts")

        val failures: Int
            get() = json.optInt("failures")
    }

    fun read(): JSONObject =
        Device.run("cat $FILE 2>/dev/null").out.trim().let {
            if (it.isEmpty()) JSONObject() else JSONObject(it)
        }

    fun starts(): Int = read().optInt("starts")

    fun failures(): Int = read().optInt("failures")

    /** 失败信息里用：累计启动、累计退出、连续启动失败。 */
    fun describe(): String =
        read().let {
            "starts=${it.optInt("starts")} exits=${it.optInt("exits")} failures=${it.optInt("failures")}"
        }

    /**
     * 存下现在的记录。[stopFirst] 时先 force-stop 测试版、紧接着在同一条命令里读：之后记录里累计启动次数再变，就是之后起来的进程起的子进程 （force-stop
     * 后系统可能马上又把测试版拉起来，但它的子进程就绪要几百毫秒，赶不到这次读之前）。
     */
    fun save(stopFirst: Boolean = false): Saved =
        Device.run(
                "${if (stopFirst) "am force-stop ${Zeta.PKG}; " else ""}[ -f $FILE ] && cat $FILE",
            )
            .let {
                Saved(if (it.ok) it.out.trim() else null)
            }

    /**
     * 放回 [saved]，返回时测试版是停着的。测试版把记录留在内存里，每起一次子进程都整份写回：停、写、再停放在同一条命令里（被 force-stop 后
     * 系统可能马上又把它拉起来）；写完读回来核对，对不上（拉起来的进程赶在前面写了）就再来，三次不成失败。写回原文件保住属主与 SELinux 标签， 文件没了时经 run-as
     * 以应用的身份建；开跑前没有这份文件时删掉。
     */
    fun restore(saved: Saved) {
        val tmp = "/data/local/tmp/zeta-devicetest-hub-exits.json"
        val pkg = Zeta.PKG
        val put =
            if (saved.text == null) "rm -f $FILE"
            else {
                Device.writeFile(tmp, saved.text.toByteArray())
                "if [ -f $FILE ]; then cat $tmp > $FILE; else run-as $pkg sh -c 'mkdir -p files/diag && cat > files/diag/hub-exits.json' < $tmp; fi"
            }
        val back =
            (1..3).any {
                Device.sh("am force-stop $pkg; $put; am force-stop $pkg")
                save().text == saved.text
            }
        Device.sh("rm -f $tmp")
        if (!back) throw AssertionError("退出记录放不回开跑前的样子：现在是 ${describe()}")
    }
}

/** 设备上进程 [pid] 已经起来了多少毫秒（/proc/uptime 减去 /proc/<pid>/stat 第 22 项的启动时刻）；进程不在时为 null。 */
fun processAgeMs(pid: Int): Long? =
    Device.run(
            """
            t=${'$'}(cut -d' ' -f22 /proc/$pid/stat) || exit 1
            hz=${'$'}(getconf CLK_TCK 2>/dev/null || echo 100)
            awk -v t=${'$'}t -v hz=${'$'}hz '{ printf "%d", (${'$'}1 - t / hz) * 1000 }' /proc/uptime
            """
                .trimIndent(),
        )
        .takeIf { it.ok }
        ?.out
        ?.trim()
        ?.toLongOrNull()
