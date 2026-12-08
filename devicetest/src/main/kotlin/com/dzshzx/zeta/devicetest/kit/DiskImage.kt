package com.dzshzx.zeta.devicetest.kit

/**
 * Debian 的磁盘镜像（测试版 assets 里的 zeta_image_android.sh，Zeta 把它写到
 * /data/local/zeta/image.sh）：调它、读状态、等后台的维护做完。 维护要停掉 Debian 里的全部程序，只在模拟器上跑。
 *
 * [DiskImage] 管的是模拟器上真的环境；[DiskImage.Env] 也能指向一个临时目录（镜像脚本把写死的路径换过去），在那里验转换，真的环境不动。
 */
object DiskImage {
    const val BB = "/data/adb/ksu/bin/busybox"
    const val GIB = 1L shl 30
    const val SCRIPT = "/data/local/zeta/image.sh"
    const val WORKSPACE = "/data/local/zeta/workspace"
    const val BOOT = "/data/adb/service.d/89-zeta-image.sh"

    /** 模拟器上真的环境。 */
    val real = Env("/data/local/zeta")

    /** 在全局挂载命名空间里执行（镜像都挂在那里）。 */
    fun global(cmd: String) = "$BB nsenter -t 1 -m -- $cmd"

    /** 测试版安装包里的文件 assets/[name] 输出到标准输出的命令。 */
    fun apkAsset(name: String) = "unzip -p \"${Zeta.APK}\" assets/$name"

    /** 测试版里这一份镜像脚本的 sha256（读不出时失败）。 */
    fun bundledSha(): String {
        val sha = Device.sh("${apkAsset("zeta_image_android.sh")} | sha256sum").substringBefore(' ')
        if (sha.isBlank() || sha == EMPTY_SHA)
            throw AssertionError("从测试版的安装包里读不出 zeta_image_android.sh")
        return sha
    }

    /** 磁盘上的镜像脚本换成测试版里的这一份，同 Zeta 每次调它之前做的（内容没变就不动）。 */
    fun installScript() {
        Device.sh(
            "${apkAsset("zeta_image_android.sh")} > $SCRIPT.new && " +
                "{ cmp -s $SCRIPT.new $SCRIPT && rm $SCRIPT.new || { chmod 755 $SCRIPT.new && mv $SCRIPT.new $SCRIPT; }; }",
        )
    }

    /**
     * 进 Debian 的脚本：从装着的测试版里取出它的 assets/zeta_enter.sh（Zeta 起 sshd 时写成 /data/local/zeta/debian.sh
     * 的就是它），放到 tools/vd 放的同一个位置。每个测试进程取一次，和测试版的版本一致，不靠设备上碰巧留着的那份。
     */
    val enterScript: String by lazy {
        val path = "/data/local/tmp/zeta-enter.sh"
        Device.sh(
            "${apkAsset("zeta_enter.sh")} > $path.new && [ -s $path.new ] && mv $path.new $path",
        )
        path
    }

    /** 经进入脚本（zeta_enter.sh：镜像没挂上时它先挂上）还能以 Linux 用户进 Debian，家目录还在。 */
    fun debianOk(after: String) {
        val r =
            Device.run(
                "sh $enterScript /usr/sbin/runuser -l ${Zeta.linuxUser} -c 'test -x /bin/bash && test -d \"\${HOME}\"'",
            )
        if (!r.ok) throw AssertionError("$after 后进不去 Debian 了：$r")
    }

    /**
     * 模拟维护途中挤进来的入口（Zeta 重连核心时就是这样）：现在就进一个私有挂载命名空间（复制了挂着镜像的全局挂载），等全局卸下镜像后才 chroot 进 Debian。维护开始时它还不在
     * Debian 里，停程序那一步看不到它；卸下以后它的命名空间里镜像还挂着。返回它的进程号（等它进了命名空间才返回）。
     */
    fun sneakIn(): Int {
        val pid = "/data/local/tmp/zeta-devicetest-late.pid"
        val r = real.rootfs
        Device.sh(
            """
            rm -f $pid
            setsid $BB nsenter -t 1 -m -- $BB unshare -m --propagation private $BB sh -c '
              echo ${'$'}${'$'} > $pid
              while $BB grep -q " $r " /proc/1/mounts; do $BB usleep 20000; done
              exec $BB chroot $r /bin/sleep 120' < /dev/null > /dev/null 2>&1 &
            """
                .trimIndent(),
        )
        return waitFor("挤进来的入口进了自己的命名空间", 5_000, 50) {
            Device.run("cat $pid").out.trim().toIntOrNull()
        }
    }

    /** 文件（或目录）[path] 的 SELinux 标签。 */
    fun label(path: String): String = Device.sh("ls -Zd $path").trim().substringBefore(' ')

    /** 目录 [dir] 下同一个文件系统里的文件数。 */
    fun files(dir: String): Int = Device.sh("find $dir -xdev | wc -l").trim().toInt()

    /** 镜像脚本在 [base]/image.sh，它管的环境在 [base]/debian 下。 */
    class Env(val base: String) {
        val debian = "$base/debian"
        val rootfs = "$debian/rootfs"
        val boot: String
            get() = if (this === real) BOOT else "$base/89-zeta-image.sh"

        /** 以 root 调镜像脚本，失败即断言失败；返回标准输出。 */
        fun image(vararg args: String): String =
            Device.sh("$BB sh $base/image.sh $BB ${args.joinToString(" ")}")

        /** 状态（每行 键=值，同一个键只取第一行）。 */
        fun status(): Map<String, String> {
            val map = LinkedHashMap<String, String>()
            for (line in image("status").lines()) {
                val at = line.indexOf('=')
                if (at > 0) map.putIfAbsent(line.substring(0, at), line.substring(at + 1).trim())
            }
            return map
        }

        /** 状态，并核对环境已经是挂着的镜像。 */
        fun requireImage(): Map<String, String> {
            val s = status()
            if (s["image"] != "1" || s["mounted"] != "1") {
                throw AssertionError("模拟器上的 Debian 还不是挂着的磁盘镜像，先在测试版的「设置 → Linux 环境 → 磁盘镜像」里转换一次：$s")
            }
            return s
        }

        /** 在后台开始一项维护，等它做完（[await]）。 */
        fun maintain(vararg op: String, want: String = "ok"): Map<String, String> {
            image("start", *op)
            return await(op[0], want)
        }

        /**
         * 等后台的维护 [op] 做完，结果要是 [want]；返回做完时的状态。界面拿 started、step 显示已用时间：开始时刻要从 start 传到后台进程，步骤时刻
         * 不晚于最后更新。
         */
        fun await(op: String, want: String = "ok"): Map<String, String> {
            val s =
                waitFor("$op 做完", OP_MS, 300) {
                    val s = status()
                    if (s["op"] != op) throw AssertionError("状态里的操作不是 $op：$s")
                    s.takeIf { it["phase"] != "running" || it["interrupted"] != null }
                }
            if (s["phase"] != want) {
                val log = Device.run("tail -n 20 $debian/image.log").out
                throw AssertionError("$op 的结果不是 $want：${s["phase"]} ${s["msg"]}\n$log")
            }
            val started = s["started"]?.toLongOrNull()
            val step = s["step"]?.toLongOrNull()
            val time = s["time"]?.toLongOrNull()
            if (started == null || step == null || time == null)
                throw AssertionError("状态里没有开始时刻：$s")
            if (started > step || step > time)
                throw AssertionError("时刻不对：started=$started step=$step time=$time")
            return s
        }
    }

    /** 跑 [body]，之后把真的环境改回原样：镜像上限、挂载、状态文件（「磁盘镜像」页显示的上一项维护）。改回时出的错附在 [body] 的失败上，[body] 成功时照常失败。 */
    fun restoringReal(body: (Map<String, String>) -> Unit) {
        val orig = real.requireImage()
        val state = "${real.debian}/image.state"
        val saved = "/data/local/tmp/zeta-devicetest-image.state"
        Device.sh("rm -f $saved; [ ! -f $state ] || cp $state $saved")
        val size = orig.getValue("size")
        try {
            body(orig)
        } catch (failure: Throwable) {
            runCatching { restore(size, state, saved) }
                .exceptionOrNull()
                ?.let(failure::addSuppressed)
            throw failure
        }
        restore(size, state, saved)
    }

    private fun restore(size: String, state: String, saved: String) {
        waitUntil("手上的维护做完", OP_MS, 300) {
            real.status().let { it["phase"] != "running" || it["interrupted"] != null }
        }
        if (real.status()["size"] != size) real.maintain("resize", (size.toLong() / GIB).toString())
        real.image("mount")
        Device.sh("if [ -f $saved ]; then cp $saved $state && rm $saved; else rm -f $state; fi")
    }

    private const val OP_MS = 90_000L
    private const val EMPTY_SHA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
}
