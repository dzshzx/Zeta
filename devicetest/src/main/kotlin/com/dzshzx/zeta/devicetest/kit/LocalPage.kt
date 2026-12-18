package com.dzshzx.zeta.devicetest.kit

import java.io.IOException
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import kotlin.concurrent.thread

/**
 * 设备自己的 127.0.0.1 上的最小网页服务，不管请求什么都回 [html]：内置浏览器只开 http / https，用它离线给一个页面。
 *
 * 每个连接各占一个线程：浏览器会先连上占着、过一阵才发请求，一个个轮着应答会卡在那条连接上。
 */
class LocalPage(html: String) : AutoCloseable {
    private val socket = ServerSocket(0, 0, InetAddress.getByName("127.0.0.1"))
    private val body = html.toByteArray()

    val url = "http://127.0.0.1:${socket.localPort}/"

    init {
        thread(isDaemon = true, name = "local-page") {
            while (true) {
                // 关掉服务时 accept 抛异常
                val client =
                    try {
                        socket.accept()
                    } catch (_: IOException) {
                        break
                    }
                thread(isDaemon = true) { runCatching { answer(client) } }
            }
        }
    }

    private fun answer(client: Socket) = client.use {
        val request = it.getInputStream().bufferedReader()
        var line = request.readLine()
        while (!line.isNullOrEmpty()) line = request.readLine()
        it.getOutputStream().run {
            write(
                "HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: ${body.size}\r\nConnection: close\r\n\r\n"
                    .toByteArray(),
            )
            write(body)
            flush()
        }
    }

    override fun close() = socket.close()
}
