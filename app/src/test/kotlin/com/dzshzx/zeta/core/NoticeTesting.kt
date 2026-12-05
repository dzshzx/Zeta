package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.app.Service
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.robolectric.Robolectric
import org.robolectric.Shadows.shadowOf
import org.robolectric.android.controller.ServiceController

/**
 * 通知测试共用驱动：在 Robolectric 下按队列驱动真实 [AgentService]
 * 启停，并读取当前前台服务通知（[Notifier.ID_STATUS]）与完成通知（[Notifier.ID_ALERT]）。
 */
internal class NoticeTestDriver(private val app: Application) {
    val manager: NotificationManager
        get() = app.getSystemService(NotificationManager::class.java)

    private var controller: ServiceController<AgentService>? = null

    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        Notifier.forgetRings(emptySet())
        AgentService.forgetState()
    }

    fun tearDown() {
        controller?.destroy()
        controller = null
        AgentService.forgetState()
    }

    fun driveService() {
        while (true) {
            val stopped = shadowOf(app).nextStoppedService
            if (stopped != null) {
                controller?.get()?.stopForeground(Service.STOP_FOREGROUND_REMOVE)
                controller?.destroy()
                controller = null
                continue
            }
            val started = shadowOf(app).nextStartedService ?: break
            if (controller == null) {
                controller =
                    Robolectric.buildService(AgentService::class.java, started)
                        .create()
                        .startCommand(0, 1)
            }
        }
    }

    fun statusNotification(): Notification? {
        driveService()
        val service = controller?.get() ?: return null
        val shadow = shadowOf(service)
        return if (shadow.isForegroundStopped) null else shadow.lastForegroundNotification
    }

    fun completedNotification(): Notification? {
        driveService()
        return shadowOf(manager).getNotification(Notifier.ID_ALERT)
    }

    fun allNotifications(): List<Notification> {
        driveService()
        return shadowOf(manager).allNotifications
    }

    fun clear() = manager.cancelAll()
}

internal fun notificationText(n: Notification?): String? =
    n?.extras?.getCharSequence(Notification.EXTRA_TEXT)?.toString()

internal fun focusParamV2(n: Notification): JsonObject =
    Json.parseToJsonElement(n.extras.getString(FocusParam.EXTRA)!!)
        .jsonObject["param_v2"]!!
        .jsonObject

internal fun bashPermissionRequest(id: String): PermissionRequest =
    PermissionRequest(
        requestId = id,
        toolName = "Bash",
        input =
            buildJsonObject {
                put("command", "ls")
                put("description", "列出文件")
            },
        notice = "Claude 想用 Bash",
        look = ToolLook(icon = "terminal", title = "列出文件"),
    )
