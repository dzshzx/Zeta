package com.dzshzx.zeta.ui.setup

import kotlinx.coroutines.Job
import kotlinx.coroutines.withTimeout

internal suspend fun Job.settle() =
    withTimeout(10_000) {
        while (true) {
            val running = children.filter { it.isActive }.toList()
            if (running.isEmpty()) return@withTimeout
            running.forEach { it.join() }
        }
    }
