package com.dzshzx.zeta.ui.setup

import kotlinx.coroutines.Job
import kotlinx.coroutines.withTimeout

/** 等这个 [Job] 下所有已发出的协程跑完（回调里又发出的，如改动后的重读，也算）；10 秒还没跑完就报错，不让测试一直挂着。 */
internal suspend fun Job.settle() =
    withTimeout(10_000) {
        while (true) {
            val running = children.filter { it.isActive }.toList()
            if (running.isEmpty()) return@withTimeout
            running.forEach { it.join() }
        }
    }
