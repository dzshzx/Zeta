package com.dzshzx.zeta.core

import java.io.File
import org.junit.AssumptionViolatedException

object TestDeps {
    val searchPath: String =
        listOfNotNull(
                System.getenv("HOME")?.takeIf { it.isNotEmpty() }?.let { "$it/.local/bin" },
                System.getenv("PATH")?.takeIf { it.isNotEmpty() },
                System.getProperty("user.home")
                    ?.takeIf { it.isNotEmpty() }
                    ?.let { "$it/.local/bin" },
            )
            .joinToString(":")

    fun onPath(command: String): Boolean =
        searchPath.split(':').any { File(it, command).canExecute() }

    fun require(what: String, present: Boolean) {
        if (present) return
        if (!System.getenv("CI").isNullOrEmpty()) throw AssumptionViolatedException("CI 上缺 $what")
        throw AssertionError("缺 $what：本机测试要它，装上再跑（只在 CI 里跳过）")
    }

    fun requireJq() = require("jq", onPath("jq"))

    fun requireSshKeygen() = require("ssh-keygen", onPath("ssh-keygen"))
}
