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

    fun read(): JSONObject = jsonOrEmpty(Device.run("cat $FILE 2>/dev/null").out)

    fun starts(): Int = read().optInt("starts")

    fun failures(): Int = read().optInt("failures")

    /** 失败信息里用：累计启动、累计退出、连续启动失败。 */
    fun describe(): String =
        read().let {
            "starts=${it.optInt("starts")} exits=${it.optInt("exits")} failures=${it.optInt("failures")}"
        }

    /** 存下现在的记录。 */
    fun save(): Saved =
        Device.run("[ -f $FILE ] && cat $FILE").let { Saved(if (it.ok) it.out.trim() else null) }

    /**
     * 放回 [saved]，返回时测试版是停着的。测试版把记录留在内存里，每起一次子进程都整份写回：经 [Zeta.putFile] 停着写，写完读回来核对， 对不上（被 force-stop
     * 后系统马上又把它拉起来、赶在前面写了）就再来，三次不成失败。开跑前没有这份文件时删掉。
     */
    fun restore(saved: Saved) {
        val back =
            (1..3).any {
                Zeta.putFile(FILE, saved.text?.toByteArray())
                save().text == saved.text
            }
        if (!back) throw AssertionError("退出记录放不回开跑前的样子：现在是 ${describe()}")
    }

    /**
     * 故意弄崩子进程的测试收尾用：[restore] 之后冷启动测试版，等新的 zeta-hub 子进程起来，核对收尾后中枢照常能起， 不把起不来的环境（执行权限没放回、连续启动失败到了上限）
     * 留给后面的测试。这次正常启动会让累计启动加一，和别的测试冷启动一样，不算这个测试留下的记录。
     */
    fun restoreAndRelaunch(saved: Saved) {
        restore(saved)
        Zeta.coldStart()
        waitFor("收尾后测试版的 zeta-hub 子进程重新起来", 30_000, seen = { "退出记录 ${describe()}" }) {
            Zeta.hubPid()
        }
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
