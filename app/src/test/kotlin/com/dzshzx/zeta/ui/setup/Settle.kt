package com.dzshzx.zeta.ui.setup

import kotlinx.coroutines.Job

/** 等这个 [Job] 下所有已发出的协程跑完（回调里又发出的，如改动后的重读，也算）。 */
internal suspend fun Job.settle() {
    while (true) {
        val running = children.filter { it.isActive }.toList()
        if (running.isEmpty()) return
        running.forEach { it.join() }
    }
}
