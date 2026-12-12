package com.dzshzx.zeta.core

import java.io.File

internal object HostTesting {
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

    fun alive(pid: Int): Boolean =
        runCatching { File("/proc/$pid/stat").readText() }
            .getOrNull()
            ?.substringAfterLast(") ")
            ?.split(' ')
            ?.firstOrNull()
            ?.let { it != "Z" } ?: false
}
