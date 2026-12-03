package com.dzshzx.zeta.devicetest.kit

import org.json.JSONArray
import org.json.JSONObject

/**
 * 测试版的 Android 设置（shared_prefs/zeta.xml），做法同 tools/vd 的 prefs-set：先 force-stop，原地改写（所有者和 SELinux
 * 标签不变），再 force-stop；改完冷启动测试版才生效。每个键第一次改时把原值记到设备上的 /data/local/tmp/<包名>-prefs-orig.json（和 vd
 * 同一份、同一种 写法），[restore] 改回去；测试进程半路没了时，tools/devicetest 收尾的 vd stop 照这份改回。
 */
object ZetaPrefs {
    val file = "${Zeta.DATA}/shared_prefs/zeta.xml"
    private val origFile = "/data/local/tmp/${Zeta.PKG}-prefs-orig.json"

    /** 设置文件里键 [key] 那一项的原文（比如 `<int name="k" value="1" />`）；没有时为 null。 */
    fun element(key: String): String? =
        read().let { text -> span(text, key)?.let { text.substring(it).trim() } }

    /** 改这几项：值是 Int、Long、Boolean 或 String。改完测试版是停着的。 */
    fun set(vararg values: Pair<String, Any>) {
        var text = read()
        val orig = readOrig()
        for ((key, value) in values) {
            if (!orig.has(key))
                orig.put(key, span(text, key)?.let { text.substring(it) } ?: JSONObject.NULL)
            text = put(text, key, element(key, value))
        }
        write(text)
        Device.writeFile(origFile, orig.toString().toByteArray())
    }

    /** 改回 [set] 改过的各项（没改过时什么也不做）。改完测试版是停着的。 */
    fun restore() {
        val orig = readOrig()
        if (orig.length() == 0) return
        var text = read()
        for (key in orig.keys()) text =
            put(text, key, orig.optString(key).takeUnless { orig.isNull(key) })
        write(text)
        Device.sh("rm -f $origFile")
    }

    private fun read(): String {
        val text = Device.run("cat $file").out
        if (!text.contains("</map>")) throw AssertionError("测试版的设置文件不完整或还没有：$file（先冷启动一次测试版）")
        return text
    }

    private fun readOrig(): JSONObject =
        Device.run("cat $origFile 2>/dev/null").out.trim().let {
            if (it.isEmpty()) JSONObject() else JSONObject(it)
        }

    // 测试版被 force-stop 后会马上被系统拉起来（通知监听重新绑定），拉起来的进程要是先读了旧设置，之后自己保存时会把这次写的冲掉；
    // 所以停、写、再停放在同一条命令里
    private fun write(text: String) {
        val tmp = "/data/local/tmp/zeta-devicetest-prefs.xml"
        Device.writeFile(tmp, text.toByteArray())
        Device.sh(
            "am force-stop ${Zeta.PKG}; cat $tmp > $file; rm -f $tmp; am force-stop ${Zeta.PKG}",
        )
    }

    private fun element(key: String, value: Any): String =
        when (value) {
            is Int -> """<int name="$key" value="$value" />"""
            is Long -> """<long name="$key" value="$value" />"""
            is Boolean -> """<boolean name="$key" value="$value" />"""
            else -> {
                val escaped =
                    value.toString().replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
                """<string name="$key">$escaped</string>"""
            }
        }

    /** 设置文件里键 [key] 那一项的范围（含前面的缩进和后面的换行；值可以跨行），同 tools/vdisplay 的 prefSpan。 */
    private fun span(text: String, key: String): IntRange? {
        val head = Regex("""[ \t]*<(\w+) name="${Regex.escape(key)}"""")
        var off = 0
        while (off < text.length) {
            val m = head.find(text, off) ?: return null
            val after = m.range.last + 1
            val end = elementEnd(text, after, m.groupValues[1])
            if (end != null)
                return m.range.first until if (text.getOrNull(end) == '\n') end + 1 else end
            off = after
        }
        return null
    }

    private fun elementEnd(text: String, p: Int, tag: String): Int? {
        val gt = text.indexOf('>', p)
        return when {
            gt > p && text[gt - 1] == '/' -> gt + 1
            gt == p ->
                text.indexOf("</$tag>", p + 1).takeIf { it >= 0 }?.let { it + "</$tag>".length }
            else -> null
        }
    }

    /** 去掉键 [key] 原来的那一项；[element] 不为 null 时放到 </map> 前。 */
    private fun put(text: String, key: String, element: String?): String {
        var t = text
        while (true) t = span(t, key)?.let { t.removeRange(it) } ?: break
        return if (element == null) t else t.replaceFirst("</map>", "    ${element.trim()}\n</map>")
    }
}

/**
 * 测试版的中枢设置（files/hub/zeta.json，每项是 `{"t": 类型, "v": 值}`），做法同 tools/vd 的 hub-prefs-set：force-stop
 * 后原地改写， 第一次改前把原文件备份到 /data/local/tmp/<包名>-hub-prefs-orig.json（原先没有这份文件时放一个 -hub-prefs-absent 记号），
 * [restore] 还原；测试进程半路没了时由 vd stop 照这两样还原。
 */
object HubPrefs {
    val file = "${Zeta.DATA}/files/hub/zeta.json"
    private val origFile = "/data/local/tmp/${Zeta.PKG}-hub-prefs-orig.json"
    private val absentFile = "/data/local/tmp/${Zeta.PKG}-hub-prefs-absent"

    private fun read(): JSONObject =
        Device.run("cat $file 2>/dev/null").out.trim().let {
            if (it.isEmpty()) JSONObject() else JSONObject(it)
        }

    /** 键 [key] 的值（字符串、数、布尔或字符串列表）；没有时为 null。 */
    fun get(key: String): Any? =
        read().optJSONObject(key)?.opt("v")?.takeUnless { it == JSONObject.NULL }

    /** 改这几项：String、Int、Long、Boolean 或 List<String>（中枢的 s、i、l、b、set）。改完测试版是停着的。 */
    fun set(vararg values: Pair<String, Any>) {
        val json = read()
        for ((key, value) in values) json.put(key, entry(value))
        Device.sh(
            "[ -f $origFile ] || [ -f $absentFile ] || { if [ -f $file ]; then cp $file $origFile; else touch $absentFile; fi; }",
        )
        write(json.toString().toByteArray())
    }

    /**
     * 把这几项定成测试的基准值，不记原值、不改回（[restore] 和 vd stop 都不管）：给模拟器上的测试版定整次运行都要的状态用，比如主机切到手机本机。
     * 已经是这个值时什么也不做；改了的话测试版是停着的。
     */
    fun baseline(vararg values: Pair<String, Any>) {
        val json = read()
        val changed = values.filter { (key, value) -> json.optJSONObject(key)?.opt("v") != value }
        if (changed.isEmpty()) return
        for ((key, value) in changed) json.put(key, entry(value))
        write(json.toString().toByteArray())
    }

    /** 还原 [set] 改过的文件（没改过时什么也不做）。改完测试版是停着的。 */
    fun restore() {
        val pkg = Zeta.PKG
        Device.sh(
            """
            if [ -f $origFile ]; then
              am force-stop $pkg; cat $origFile > $file; am force-stop $pkg
            elif [ -f $absentFile ]; then
              am force-stop $pkg; rm -f $file; am force-stop $pkg
            fi
            rm -f $origFile $absentFile
            """
                .trimIndent(),
        )
    }

    private fun entry(value: Any): JSONObject {
        val (t, v) =
            when (value) {
                is Int -> "i" to value
                is Long -> "l" to value
                is Boolean -> "b" to value
                is List<*> -> "set" to JSONArray(value)
                else -> "s" to value.toString()
            }
        return JSONObject().put("t", t).put("v", v)
    }

    // 文件已在时原地写，保住属主与 SELinux 标签；还没有时经 run-as 以应用的身份建
    private fun write(data: ByteArray) {
        val tmp = "/data/local/tmp/zeta-devicetest-hub.json"
        val pkg = Zeta.PKG
        Device.writeFile(tmp, data)
        Device.sh(
            """
            am force-stop $pkg
            if [ -f $file ]; then cat $tmp > $file; else run-as $pkg sh -c 'mkdir -p files/hub && cat > files/hub/zeta.json' < $tmp; fi
            rm -f $tmp
            am force-stop $pkg
            """
                .trimIndent(),
        )
    }
}

/**
 * 测试版才认的计时器调短（app 的 core/TestTimers.kt）：设置里的整数项，毫秒。经 [ZetaPrefs] 写，测试结束时随 [ZetaPrefs.restore] 改回；
 * 设完冷启动测试版才生效。名字和 app 的 TestTimer 一一对应。
 */
enum class TestTimer(val key: String) {
    /** 外部入口的胶囊在最后一个调用结束后停留多久（正式版 30 秒）。 */
    BridgeLinger("testTimerBridgeLingerMs"),

    /** zeta-hub 子进程运行满多久算稳定、连续启动失败归零（正式版 30 秒）。 */
    HubStable("testTimerHubStableMs"),

    /** 一轮结束后后台屏幕闲置多久睡下（正式版 10 分钟）。 */
    AgentDisplayIdle("testTimerAgentDisplayIdleMs"),
}

/** 调短这几个计时器（毫秒），见 [TestTimer]。 */
fun shortenTimers(vararg timers: Pair<TestTimer, Int>) {
    ZetaPrefs.set(*timers.map { (timer, ms) -> timer.key to ms }.toTypedArray())
}
