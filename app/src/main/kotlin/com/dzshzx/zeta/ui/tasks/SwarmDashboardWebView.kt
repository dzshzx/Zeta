package com.dzshzx.zeta.ui.tasks

import android.webkit.RenderProcessGoneDetail
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.applySandboxedWebViewDefaults
import com.dzshzx.zeta.ui.components.destroySandboxedWebView
import com.dzshzx.zeta.ui.components.forbiddenWebResponse
import com.dzshzx.zeta.ui.components.isDark
import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 纯策略模块：约束 Swarm WebView 仪表盘仅放行内置单页与回跳原生子对话动作，便于纯 JVM 单测覆盖。 */
object SwarmDashboardPolicy {
    const val VIRTUAL_HOST = "zeta-swarm.local"
    const val ENTRY_URL = "https://$VIRTUAL_HOST/"
    const val ASSET_PATH = "swarmdash/index.html"
    const val ACTION_SCHEME = "zeta-action"
    const val OPEN_MEMBER_HOST = "open-member"

    const val STRICT_CSP =
        "default-src 'none'; " +
            "script-src 'unsafe-inline'; " +
            "style-src 'unsafe-inline'; " +
            "img-src data:; " +
            "base-uri 'none'; " +
            "form-action 'none'; " +
            "frame-ancestors 'none'"

    enum class RequestDecision {
        ServeDashboard,
        BlockForbidden,
    }

    fun decideRequest(url: String, method: String): RequestDecision {
        if (!method.equals("GET", ignoreCase = true)) return RequestDecision.BlockForbidden
        val uri =
            try {
                URI(url.trim())
            } catch (_: Exception) {
                return RequestDecision.BlockForbidden
            }
        if (!uri.scheme.equals("https", ignoreCase = true)) return RequestDecision.BlockForbidden
        if (!uri.host.equals(VIRTUAL_HOST, ignoreCase = true)) return RequestDecision.BlockForbidden
        if (uri.port != -1 || uri.rawUserInfo != null) return RequestDecision.BlockForbidden
        val path = uri.rawPath.orEmpty()
        return if (path.isEmpty() || path == "/") RequestDecision.ServeDashboard
        else RequestDecision.BlockForbidden
    }

    fun responseHeaders(): Map<String, String> =
        mapOf(
            "Content-Security-Policy" to STRICT_CSP,
            "Cache-Control" to "no-store",
            "X-Content-Type-Options" to "nosniff",
            "Referrer-Policy" to "no-referrer",
        )

    /** 解析 `zeta-action://open-member?id=<convID>`，无效或非白名单链接返回 null。 */
    fun parseOpenMemberAction(url: String): String? {
        val uri =
            try {
                URI(url.trim())
            } catch (_: Exception) {
                return null
            }
        if (!uri.scheme.equals(ACTION_SCHEME, ignoreCase = true)) return null
        if (!uri.host.equals(OPEN_MEMBER_HOST, ignoreCase = true)) return null
        val query = uri.rawQuery ?: return null
        for (pair in query.split('&')) {
            val idx = pair.indexOf('=')
            if (idx <= 0) continue
            val key = pair.substring(0, idx)
            if (key == "id") {
                val decoded =
                    try {
                        URLDecoder.decode(pair.substring(idx + 1), StandardCharsets.UTF_8.name())
                    } catch (_: Exception) {
                        return null
                    }
                val trimmed = decoded.trim()
                return trimmed.ifEmpty { null }
            }
        }
        return null
    }

    fun buildUpdateScript(dashboardJson: String, dark: Boolean): String {
        val safe =
            dashboardJson
                .replace("\u2028", "\\u2028")
                .replace("\u2029", "\\u2029")
                .replace("</", "<\\/")
        return "window.__zetaSwarmUpdate && window.__zetaSwarmUpdate($safe, $dark);"
    }
}

@Composable
internal fun SwarmDashboardWebView(
    dashboardJson: String,
    onOpenMember: (String) -> Unit,
    onFallbackToNative: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val dark = MiuixTheme.colorScheme.isDark
    val latestJson by rememberUpdatedState(dashboardJson)
    val latestDark by rememberUpdatedState(dark)
    val latestOpenMember by rememberUpdatedState(onOpenMember)
    var pageReady by remember { mutableStateOf(false) }
    var rendererGone by remember { mutableStateOf(false) }
    val webViewHolder = remember { arrayOfNulls<WebView>(1) }

    DisposableEffect(Unit) {
        onDispose {
            val wv = webViewHolder[0]
            webViewHolder[0] = null
            destroySandboxedWebView(wv)
        }
    }

    LaunchedEffect(pageReady, dashboardJson, dark, rendererGone) {
        if (!pageReady || rendererGone || dashboardJson.isBlank()) return@LaunchedEffect
        webViewHolder[0]?.evaluateJavascript(
            SwarmDashboardPolicy.buildUpdateScript(dashboardJson, dark),
            null,
        )
    }

    if (rendererGone) {
        Box(modifier = modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            ListNotice(
                text = Strings.swarmDashboardUnavailable(),
                tone = StatusTone.Error,
                summary = Strings.swarmModeNative(),
                onClick = onFallbackToNative,
            )
        }
        return
    }

    AndroidView(
        modifier = modifier.fillMaxSize(),
        factory = { ctx ->
            WebView(ctx).apply {
                webViewHolder[0] = this
                applySandboxedWebViewDefaults(this, allowMixedContent = false)
                settings.apply {
                    useWideViewPort = true
                    loadWithOverviewMode = true
                }
                webViewClient =
                    object : WebViewClient() {
                        override fun onRenderProcessGone(
                            view: WebView,
                            detail: RenderProcessGoneDetail,
                        ): Boolean {
                            rendererGone = true
                            return true
                        }

                        override fun onPageFinished(view: WebView, url: String?) {
                            pageReady = true
                            val payload = latestJson
                            if (payload.isNotBlank()) {
                                view.evaluateJavascript(
                                    SwarmDashboardPolicy.buildUpdateScript(payload, latestDark),
                                    null,
                                )
                            }
                        }

                        override fun shouldInterceptRequest(
                            view: WebView?,
                            request: WebResourceRequest?,
                        ): WebResourceResponse {
                            val req = request ?: return forbiddenWebResponse()
                            return when (
                                SwarmDashboardPolicy.decideRequest(
                                    url = req.url?.toString().orEmpty(),
                                    method = req.method.orEmpty(),
                                )
                            ) {
                                SwarmDashboardPolicy.RequestDecision.ServeDashboard ->
                                    try {
                                        WebResourceResponse(
                                            "text/html",
                                            "utf-8",
                                            200,
                                            "OK",
                                            SwarmDashboardPolicy.responseHeaders(),
                                            ctx.assets.open(SwarmDashboardPolicy.ASSET_PATH),
                                        )
                                    } catch (_: Throwable) {
                                        forbiddenWebResponse()
                                    }
                                SwarmDashboardPolicy.RequestDecision.BlockForbidden ->
                                    forbiddenWebResponse()
                            }
                        }

                        override fun shouldOverrideUrlLoading(
                            view: WebView?,
                            request: WebResourceRequest?,
                        ): Boolean {
                            val url = request?.url?.toString().orEmpty()
                            SwarmDashboardPolicy.parseOpenMemberAction(url)?.let {
                                latestOpenMember(it)
                            }
                            return true
                        }
                    }
                loadUrl(SwarmDashboardPolicy.ENTRY_URL)
            }
        },
    )
}
