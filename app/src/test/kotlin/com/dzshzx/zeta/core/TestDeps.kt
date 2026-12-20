package com.dzshzx.zeta.core

import java.io.File

object TestDeps {
    internal fun buildSearchPath(home: String?, path: String?): String =
        listOfNotNull(
                home?.takeIf { it.isNotEmpty() }?.let { "$it/.local/bin" },
                path?.takeIf { it.isNotEmpty() },
            )
            .joinToString(":")

    val searchPath: String = buildSearchPath(System.getenv("HOME"), System.getenv("PATH"))

    fun onPath(command: String): Boolean =
        searchPath.split(':').any { File(it, command).canExecute() }

    fun require(what: String, present: Boolean) {
        if (present) return
        throw AssertionError("缺 $what：测试环境必须具备该依赖，禁止静默跳过")
    }

    fun requireSshKeygen() = require("ssh-keygen", onPath("ssh-keygen"))
}
