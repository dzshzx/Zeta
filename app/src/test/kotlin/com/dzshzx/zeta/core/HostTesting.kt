package com.dzshzx.zeta.core

import java.io.File

/** 以临时目录作 HOME 起进程、看进程在不在：[removeTestDir] 的测试用。 */
internal object HostTesting {
    /** 以 [home] 作 HOME 和当前目录的进程：环境只有 HOME、PATH（[home]/bin 排最前）、LANG 和 [env]，标准错误丢掉。 */
    fun builder(
        home: File,
        command: List<String>,
        env: Map<String, String> = emptyMap(),
    ): ProcessBuilder =
        ProcessBuilder(command).directory(home).redirectError(File("/dev/null")).apply {
            environment().apply {
                clear()
                put("HOME", home.path)
                put("PATH", "${home.path}/bin:" + System.getenv("PATH"))
                put("LANG", "C.UTF-8")
                putAll(env)
            }
        }

    /** 进程 [pid] 还在跑。僵尸不算：结束了的进程什么时候被收尸，看它的父进程或祖先里收养孤儿的进程，测试管不着。 */
    fun alive(pid: Int): Boolean =
        runCatching { File("/proc/$pid/stat").readText() }
            .getOrNull()
            ?.substringAfterLast(") ")
            ?.split(' ')
            ?.firstOrNull()
            ?.let { it != "Z" } ?: false
}
