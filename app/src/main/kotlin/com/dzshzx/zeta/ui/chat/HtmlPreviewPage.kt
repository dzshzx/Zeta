package com.dzshzx.zeta.ui.chat

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.net.Uri
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.dzshzx.zeta.core.BoundedTextRead
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.resolveHtmlAssetPath
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.utf8Prefix
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.applySandboxedWebViewDefaults
import com.dzshzx.zeta.ui.components.destroySandboxedWebView
import com.dzshzx.zeta.ui.components.forbiddenWebResponse
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.markdown.safeLinkUrl
import java.io.ByteArrayInputStream
import java.io.File
import java.net.URI
import java.util.concurrent.atomic.AtomicBoolean

@Immutable
data class HtmlPreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val mtime: Long = 0L,
    val localFile: File? = null,
    val fallbackReadText: (() -> BoundedTextRead?)? = null,
)

/** 纯策略判断模块：隔离 WebView 虚拟域资源解析、外部网络请求拦截与外链跳转判定，便于 JVM 单元测试。 */
object HtmlPreviewPolicy {
    const val VIRTUAL_HOST = "zeta-preview.local"
    const val VIRTUAL_DOC_PREFIX = "/__zeta_doc__/"
    const val ENTRY_URL = "https://$VIRTUAL_HOST$VIRTUAL_DOC_PREFIX"

    /** 默认只读放行的常用公共前端库与字体 CDN 主机名白名单（仅 HTTPS GET）。 */
    val ALLOWED_CDN_HOSTS: Set<String> =
        setOf(
            "cdn.jsdelivr.net",
            "cdnjs.cloudflare.com",
            "unpkg.com",
            "www.gstatic.com",
            "fonts.googleapis.com",
            "fonts.gstatic.com",
        )

    private val ALLOWED_CDN_ORIGINS: String = ALLOWED_CDN_HOSTS.joinToString(" ") { "https://$it" }

    val strictHTMLCSP: String =
        "default-src 'self' data: blob:; " +
            "script-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "style-src 'self' 'unsafe-inline' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "img-src 'self' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "font-src 'self' data: blob: $ALLOWED_CDN_ORIGINS; " +
            "media-src 'self' data: blob:; " +
            "connect-src 'self' data: blob:; " +
            "worker-src 'self' blob:; " +
            "frame-src 'self' data: blob:; " +
            "object-src 'none'; " +
            "base-uri 'self'"

    const val relaxedHTMLCSP: String =
        "default-src 'self' http: https: data: blob:; " +
            "script-src 'self' 'unsafe-inline' 'unsafe-eval' http: https: data: blob:; " +
            "style-src 'self' 'unsafe-inline' http: https: data: blob:; " +
            "img-src 'self' http: https: data: blob:; " +
            "font-src 'self' http: https: data: blob:; " +
            "media-src 'self' http: https: data: blob:; " +
            "connect-src 'self' http: https: data: blob:; " +
            "worker-src 'self' blob:; " +
            "frame-src 'self' http: https: data: blob:; " +
            "object-src 'none'; " +
            "base-uri 'self'"

    const val strictSVGCSP: String =
        "default-src 'none'; " +
            "style-src 'self' 'unsafe-inline' data:; " +
            "img-src 'self' data: blob:; " +
            "font-src 'self' data:; " +
            "script-src 'none'; " +
            "object-src 'none'; " +
            "base-uri 'none'"

    fun htmlCsp(allowExternal: Boolean): String =
        if (allowExternal) relaxedHTMLCSP else strictHTMLCSP

    fun responseHeadersFor(
        decision: RequestDecision,
        allowExternal: Boolean,
    ): Map<String, String> {
        val csp =
            when (decision) {
                RequestDecision.ServeMainHtml -> htmlCsp(allowExternal)
                is RequestDecision.ServeAsset ->
                    if (decision.mime.startsWith("image/svg", ignoreCase = true)) strictSVGCSP
                    else htmlCsp(allowExternal)
                RequestDecision.PassThrough,
                RequestDecision.BlockForbidden -> return emptyMap()
            }
        return mapOf(
            "Content-Security-Policy" to csp,
            "X-Content-Type-Options" to "nosniff",
            "Referrer-Policy" to "no-referrer",
            "Cache-Control" to "no-store",
        )
    }

    fun isAllowedCdnRequest(url: String, method: String): Boolean {
        if (!method.equals("GET", ignoreCase = true)) return false
        val parsed = runCatching { URI(url.trim()) }.getOrNull() ?: return false
        if (!parsed.scheme.equals("https", ignoreCase = true)) return false
        if (parsed.rawUserInfo != null) return false
        if (parsed.port != -1 && parsed.port != 443) return false
        val host = parsed.host?.lowercase().orEmpty()
        return host in ALLOWED_CDN_HOSTS
    }

    sealed interface RequestDecision {
        data object ServeMainHtml : RequestDecision

        data class ServeAsset(val hostPath: String, val mime: String) : RequestDecision

        data object PassThrough : RequestDecision

        data object BlockForbidden : RequestDecision
    }

    sealed interface NavigationDecision {
        data object AllowInWebView : NavigationDecision

        data class OpenExternalBrowser(val url: String) : NavigationDecision

        data object BlockNavigation : NavigationDecision
    }

    fun decideRequest(
        url: String,
        method: String,
        htmlFilePath: String,
        allowExternal: Boolean,
    ): RequestDecision {
        val trimmed = url.trim()
        val colon = trimmed.indexOf(':')
        if (colon <= 0) return RequestDecision.BlockForbidden
        val scheme = trimmed.substring(0, colon).lowercase()
        when (scheme) {
            "data",
            "blob",
            "about" -> return RequestDecision.PassThrough
            "http",
            "https" -> Unit
            else -> return RequestDecision.BlockForbidden
        }

        val parsed =
            runCatching { URI(trimmed) }.getOrNull() ?: return RequestDecision.BlockForbidden
        val host = parsed.host?.lowercase().orEmpty()
        if (host.isEmpty()) return RequestDecision.BlockForbidden

        if (host == VIRTUAL_HOST) {
            if (
                scheme != "https" ||
                    !method.equals("GET", ignoreCase = true) ||
                    parsed.rawUserInfo != null ||
                    parsed.port != -1
            ) {
                return RequestDecision.BlockForbidden
            }
            val rawPath = parsed.rawPath ?: return RequestDecision.BlockForbidden
            if (rawPath == VIRTUAL_DOC_PREFIX || rawPath == VIRTUAL_DOC_PREFIX.trimEnd('/')) {
                return RequestDecision.ServeMainHtml
            }
            if (!rawPath.startsWith(VIRTUAL_DOC_PREFIX)) {
                return RequestDecision.BlockForbidden
            }
            val relPath = rawPath.removePrefix(VIRTUAL_DOC_PREFIX)
            if (relPath.isEmpty()) return RequestDecision.ServeMainHtml
            val resolved =
                resolveHtmlAssetPath(htmlFilePath, relPath) ?: return RequestDecision.BlockForbidden
            return RequestDecision.ServeAsset(
                hostPath = resolved,
                mime = FileExport.normalizeMimeType(null, resolved),
            )
        }

        if (allowExternal) return RequestDecision.PassThrough
        if (isAllowedCdnRequest(trimmed, method)) return RequestDecision.PassThrough
        return RequestDecision.BlockForbidden
    }

    fun decideSubframeNavigation(
        url: String,
        method: String,
        htmlFilePath: String,
        allowExternal: Boolean,
    ): NavigationDecision {
        return when (
            decideRequest(
                url = url,
                method = method,
                htmlFilePath = htmlFilePath,
                allowExternal = allowExternal,
            )
        ) {
            RequestDecision.ServeMainHtml,
            is RequestDecision.ServeAsset -> NavigationDecision.AllowInWebView
            // 放行的请求里，没开外部资源时的公共库只供页面引用，不能当子框架打开。
            RequestDecision.PassThrough ->
                if (allowExternal || !isAllowedCdnRequest(url.trim(), method)) {
                    NavigationDecision.AllowInWebView
                } else {
                    NavigationDecision.BlockNavigation
                }
            RequestDecision.BlockForbidden -> NavigationDecision.BlockNavigation
        }
    }

    fun decideNavigation(url: String, userGesture: Boolean): NavigationDecision {
        val trimmed = url.trim()
        if (trimmed.isEmpty()) return NavigationDecision.BlockNavigation
        val parsed = runCatching { URI(trimmed) }.getOrNull()
        val host = parsed?.host?.lowercase().orEmpty()
        if (host == VIRTUAL_HOST) {
            val baseOnly = trimmed.substringBefore('#')
            return if (baseOnly == ENTRY_URL || baseOnly == ENTRY_URL.trimEnd('/')) {
                NavigationDecision.AllowInWebView
            } else {
                NavigationDecision.BlockNavigation
            }
        }
        if (!userGesture) return NavigationDecision.BlockNavigation
        val safeExternal = safeLinkUrl(trimmed)
        if (safeExternal != null) {
            val scheme = safeExternal.substringBefore(':').lowercase()
            if (scheme == "http" || scheme == "https" || scheme == "mailto") {
                return NavigationDecision.OpenExternalBrowser(safeExternal)
            }
        }
        return NavigationDecision.BlockNavigation
    }
}

internal fun wrapHtmlFragmentIfNeeded(
    raw: String,
    dark: Boolean,
): String = if (hasFullHtmlDocument(raw)) raw else wrapHtmlFragment(raw, dark)

private const val FRAGMENT_THEME_ID = "zeta-theme"

private fun wrapHtmlFragment(raw: String, dark: Boolean): String =
    buildString(raw.length + 420) {
        append("<!doctype html>\n<html>\n<head>\n")
        append("<meta charset=\"utf-8\">\n")
        append("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
        append("<style id=\"").append(FRAGMENT_THEME_ID).append("\">")
        append(htmlFragmentThemeCss(dark))
        append(
            "</style>\n<style>html,body{margin:0;padding:12px;font-family:system-ui,-apple-system,sans-serif;box-sizing:border-box;}img,svg,canvas{max-width:100%;height:auto;}</style>\n",
        )
        append("</head>\n<body>\n")
        append(raw)
        append("\n</body>\n</html>")
    }

/** 片段外壳里随深浅色变的那部分样式，单独放一个 style 元素，切主题时就地换掉。 */
private fun htmlFragmentThemeCss(dark: Boolean): String {
    val scheme = if (dark) "dark" else "light"
    val bg = if (dark) "#121212" else "#ffffff"
    val fg = if (dark) "#ececec" else "#1a1a1a"
    val muted = if (dark) "#a0a0a0" else "#666666"
    val border = if (dark) "#2c2c2e" else "#e5e5ea"
    return ":root{color-scheme:$scheme;--bg:$bg;--fg:$fg;--muted:$muted;--border:$border;}" +
        "html,body{background:$bg;color:$fg;}"
}

/** 给已经打开的片段换深浅色：只改外壳的样式，不重新加载，页面里的滚动位置和脚本状态都留着。 */
internal fun htmlFragmentThemeScript(dark: Boolean): String =
    "(function(){var s=document.getElementById('$FRAGMENT_THEME_ID');" +
        "if(s)s.textContent='${htmlFragmentThemeCss(dark)}';})()"

private val FullHtmlDocumentRegex =
    Regex(
        """(?i)^\uFEFF?\s*(?:<!--[\s\S]*?-->\s*)*(?:<\?xml[\s\S]*?\?>\s*)*(?:<!doctype\s+html\b|<html(?=[\s>]))""",
    )

private const val FULL_DOCUMENT_PROBE_BYTES = 16 * 1024

private fun hasFullHtmlDocument(raw: String): Boolean {
    return FullHtmlDocumentRegex.containsMatchIn(raw.take(4096))
}

internal class HtmlContent(
    private val rawBytes: ByteArray,
    /** 不是完整网页，要套上外壳再显示。 */
    val fragment: Boolean,
    val cacheFile: File,
    val sourceText: String,
    val sourceLines: List<String>,
    val sourceTruncated: Boolean,
    val totalBytes: Long,
) {
    /** 交给 WebView 的网页。完整网页用原字节，片段按 [dark] 现套外壳。 */
    fun pageBytes(dark: Boolean): ByteArray =
        if (fragment)
            wrapHtmlFragment(String(rawBytes, Charsets.UTF_8), dark).toByteArray(Charsets.UTF_8)
        else rawBytes
}

@Composable
internal fun HtmlPreviewPage(target: HtmlPreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val exporter = rememberOptionalFileExporter()
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current

    var showSource by rememberSaveable(target.backend, target.path) { mutableStateOf(false) }
    var allowExternalResources by
        rememberSaveable(target.backend, target.path) { mutableStateOf(false) }
    val allowExternalFlag = remember { AtomicBoolean(false) }
    allowExternalFlag.set(allowExternalResources)

    var webViewRef by remember { mutableStateOf<WebView?>(null) }

    val dark = top.yukonga.miuix.kmp.theme.MiuixTheme.colorScheme.isDark
    val load = rememberPreviewLoad(target) { loadHtmlPreview(context, hub, target) }
    val ready = load.ready
    var rendererGone by remember(ready) { mutableStateOf(false) }
    val listState = rememberLazyListState()
    val horizontalScrollState = rememberScrollState()
    val scrolled by
        remember(ready, showSource, listState) {
            androidx.compose.runtime.derivedStateOf {
                ready != null && showSource && listState.canScrollBackward
            }
        }

    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val name =
        remember(target.path, pageTitle) {
            FileExport.safeDownloadName(target.path.ifBlank { pageTitle }, fallback = "index.html")
                .let { if (it.contains('.')) it else "$it.html" }
        }
    val subtitle =
        when {
            ready == null -> ""
            showSource -> Strings.filePreviewModeSource()
            allowExternalResources -> Strings.filePreviewExternalAllowed()
            else -> Strings.filePreviewExternalCdnOnly()
        }

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            if (ready != null) {
                IconActionButton(
                    icon = if (showSource) ZetaIcons.Globe else ZetaIcons.Code,
                    contentDescription =
                        if (showSource) Strings.filePreviewSwitchToPreview()
                        else Strings.filePreviewSwitchToSource(),
                    onClick = { showSource = !showSource },
                )
            }
            FilePreviewMenu {
                toggle(
                    Strings.filePreviewExternalResources(),
                    ZetaIcons.Globe,
                    allowExternalResources,
                ) {
                    val next = !allowExternalResources
                    allowExternalResources = next
                    allowExternalFlag.set(next)
                    webViewRef?.let { wv ->
                        wv.settings.mixedContentMode =
                            if (next) WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
                            else WebSettings.MIXED_CONTENT_NEVER_ALLOW
                        wv.reload()
                    }
                    context.showToast(
                        if (next) Strings.filePreviewExternalAllowed()
                        else Strings.filePreviewExternalBlocked(),
                    )
                }
                if (showSource && ready != null) {
                    copyAll("html", ready.sourceText)
                    wrapToggle(wrapLines) { setWrapLines(!wrapLines) }
                }
                copyPath(target.path)
                if (ready != null) {
                    val file = ready.cacheFile
                    export(
                        onSaveLocal = { exporter?.saveLocalFile(file, name, "text/html") },
                        onOpenOther = { exporter?.openLocalWithOtherApp(file, "text/html") },
                        onShare = { exporter?.shareLocalFile(file, "text/html", pageTitle) },
                    )
                }
            }
        },
    ) { scope ->
        PreviewLoadBody(load, scope.contentPadding) { current ->
            if (showSource) {
                if (current.sourceText.isEmpty()) {
                    PageMessage(
                        message = Strings.filePreviewSourceEmpty(),
                        modifier = Modifier.padding(scope.contentPadding),
                    )
                } else {
                    val truncatedNote =
                        if (current.sourceTruncated) {
                            Strings.fileReadTruncated(
                                com.dzshzx.zeta.core.formatBytes(current.totalBytes),
                            )
                        } else {
                            null
                        }
                    ArtifactPlainTextBody(
                        lines = current.sourceLines,
                        truncated = truncatedNote,
                        scope = scope,
                        padding = documentPadding(scope.contentPadding),
                        wrapLines = wrapLines,
                        listState = listState,
                        horizontalScrollState = horizontalScrollState,
                        languageHint = "html",
                    )
                }
            } else if (rendererGone) {
                FilePreviewFailure(
                    message = Strings.filePreviewRendererGone(),
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = load.retry,
                )
            } else {
                val topOffset =
                    (scope.contentPadding.calculateTopPadding() - 12.dp).coerceAtLeast(0.dp)
                val bottomOffset = scope.contentPadding.calculateBottomPadding()
                Box(Modifier.fillMaxSize().padding(top = topOffset, bottom = bottomOffset)) {
                    SandboxedHtmlWebView(
                        content = current,
                        dark = dark,
                        htmlFilePath = target.path,
                        backend = target.backend,
                        hub = hub,
                        allowExternalFlag = allowExternalFlag,
                        onWebViewReady = { webViewRef = it },
                        onWebViewDisposed = { webViewRef = null },
                        onRendererGone = { rendererGone = true },
                    )
                }
            }
        }
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun SandboxedHtmlWebView(
    content: HtmlContent,
    dark: Boolean,
    htmlFilePath: String,
    backend: String,
    hub: HubBridge?,
    allowExternalFlag: AtomicBoolean,
    onWebViewReady: (WebView) -> Unit,
    onWebViewDisposed: () -> Unit,
    onRendererGone: () -> Unit,
) {
    val context = LocalContext.current
    val webViewHolder = remember { arrayOfNulls<WebView>(1) }
    // 拦截请求在 WebView 的后台线程上读它：之后重新加载（切外部资源）时给出当前主题的页面
    val darkFlag = remember { AtomicBoolean(dark) }
    darkFlag.set(dark)
    val nightMode = LocalConfiguration.current.uiMode and Configuration.UI_MODE_NIGHT_MASK
    val appliedTheme = remember { mutableStateOf(dark to nightMode) }
    LaunchedEffect(dark, nightMode) {
        if (appliedTheme.value == dark to nightMode) return@LaunchedEffect
        appliedTheme.value = dark to nightMode
        webViewHolder[0]?.let { applyHtmlTheme(it, content, dark) }
    }

    DisposableEffect(Unit) {
        onDispose {
            val wv = webViewHolder[0]
            webViewHolder[0] = null
            onWebViewDisposed()
            destroySandboxedWebView(wv)
        }
    }

    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            WebView(ctx).apply {
                webViewHolder[0] = this
                configureSandboxedSettings(this, allowExternalFlag.get())
                webViewClient =
                    createSandboxedClient(
                        context = ctx,
                        content = content,
                        darkFlag = darkFlag,
                        htmlFilePath = htmlFilePath,
                        backend = backend,
                        hub = hub,
                        allowExternalFlag = allowExternalFlag,
                        onRendererGone = onRendererGone,
                    )
                onWebViewReady(this)
                loadUrl(HtmlPreviewPolicy.ENTRY_URL)
            }
        },
    )
}

@SuppressLint("SetJavaScriptEnabled")
private fun configureSandboxedSettings(webView: WebView, allowExternal: Boolean) {
    applySandboxedWebViewDefaults(webView, allowMixedContent = allowExternal)
    webView.settings.apply {
        setSupportZoom(true)
        builtInZoomControls = true
        displayZoomControls = false
        useWideViewPort = true
        loadWithOverviewMode = true
        isAlgorithmicDarkeningAllowed = true
    }
}

/** 给开着的页面换深浅色，不重新加载。 */
private fun applyHtmlTheme(webView: WebView, content: HtmlContent, dark: Boolean) {
    // 改一次设置，让 WebView 按新的系统主题重算 prefers-color-scheme 与自动压暗
    webView.settings.isAlgorithmicDarkeningAllowed = false
    webView.settings.isAlgorithmicDarkeningAllowed = true
    if (content.fragment) webView.evaluateJavascript(htmlFragmentThemeScript(dark), null)
}

private fun createSandboxedClient(
    context: Context,
    content: HtmlContent,
    darkFlag: AtomicBoolean,
    htmlFilePath: String,
    backend: String,
    hub: HubBridge?,
    allowExternalFlag: AtomicBoolean,
    onRendererGone: () -> Unit,
): WebViewClient =
    object : WebViewClient() {
        // 不处理的话，渲染进程崩溃或被系统回收时整个应用会跟着退出；WebView 随页面换成失败提示一起销毁
        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            onRendererGone()
            return true
        }

        // 加载途中切了主题时，外壳还是按旧主题给出的
        override fun onPageFinished(view: WebView, url: String?) {
            if (content.fragment)
                view.evaluateJavascript(htmlFragmentThemeScript(darkFlag.get()), null)
        }

        override fun shouldInterceptRequest(
            view: WebView?,
            request: WebResourceRequest?,
        ): WebResourceResponse? {
            val req = request ?: return forbiddenWebResponse()
            val allowExternal = allowExternalFlag.get()
            val decision =
                HtmlPreviewPolicy.decideRequest(
                    url = req.url?.toString().orEmpty(),
                    method = req.method.orEmpty(),
                    htmlFilePath = htmlFilePath,
                    allowExternal = allowExternal,
                )
            return when (decision) {
                HtmlPreviewPolicy.RequestDecision.ServeMainHtml ->
                    WebResourceResponse(
                        "text/html",
                        "utf-8",
                        200,
                        "OK",
                        HtmlPreviewPolicy.responseHeadersFor(decision, allowExternal),
                        ByteArrayInputStream(content.pageBytes(darkFlag.get())),
                    )
                is HtmlPreviewPolicy.RequestDecision.ServeAsset -> {
                    val files = hub?.files ?: return notFoundResponse()
                    val stream =
                        runCatching {
                            val dir = PreviewFileCache.cacheDir(context).apply { mkdirs() }
                            val file = File.createTempFile("asset-", ".tmp", dir)
                            try {
                                val bytes =
                                    files
                                        .download(
                                            backend,
                                            decision.hostPath,
                                            file,
                                            MAX_PREVIEW_FILE_BYTES,
                                            document = htmlFilePath,
                                        )
                                        .getOrThrow()
                                check(file.length() == bytes)
                                file.inputStream().buffered()
                            } finally {
                                // 打开的文件描述符保持有效，流关闭时回收文件。
                                file.delete()
                            }
                        }
                            .getOrNull() ?: return notFoundResponse()
                    val encoding = if (isTextualMime(decision.mime)) "utf-8" else null
                    WebResourceResponse(
                        decision.mime,
                        encoding,
                        200,
                        "OK",
                        HtmlPreviewPolicy.responseHeadersFor(decision, allowExternal),
                        stream,
                    )
                }
                HtmlPreviewPolicy.RequestDecision.PassThrough -> null
                HtmlPreviewPolicy.RequestDecision.BlockForbidden -> forbiddenWebResponse()
            }
        }

        override fun shouldOverrideUrlLoading(
            view: WebView?,
            request: WebResourceRequest?,
        ): Boolean {
            val req = request ?: return true
            val url = req.url?.toString().orEmpty()
            if (!req.isForMainFrame) {
                return HtmlPreviewPolicy.decideSubframeNavigation(
                    url = url,
                    method = req.method.orEmpty(),
                    htmlFilePath = htmlFilePath,
                    allowExternal = allowExternalFlag.get(),
                ) == HtmlPreviewPolicy.NavigationDecision.BlockNavigation
            }
            return when (val nav = HtmlPreviewPolicy.decideNavigation(url, req.hasGesture())) {
                HtmlPreviewPolicy.NavigationDecision.AllowInWebView -> false
                is HtmlPreviewPolicy.NavigationDecision.OpenExternalBrowser -> {
                    try {
                        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(nav.url))
                        if (context !is android.app.Activity) {
                            intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        context.startActivity(intent)
                    } catch (_: Throwable) {}
                    true
                }
                HtmlPreviewPolicy.NavigationDecision.BlockNavigation -> true
            }
        }
    }

private fun notFoundResponse(): WebResourceResponse =
    WebResourceResponse(
        "text/plain",
        "utf-8",
        404,
        "Not Found",
        emptyMap(),
        ByteArrayInputStream(ByteArray(0)),
    )

private fun isTextualMime(mime: String): Boolean =
    mime.startsWith("text/") ||
        mime == "image/svg+xml" ||
        mime == "application/json" ||
        mime == "application/javascript"

private fun loadHtmlPreview(
    context: Context,
    hub: HubBridge?,
    target: HtmlPreviewTarget,
): PreviewState<HtmlContent> {
    var downloadError: Throwable? = null
    val downloadedFile =
        PreviewFileCache.localOrDownload(
                context = context,
                files = hub?.files?.takeIf { target.path.isNotBlank() },
                localFile = target.localFile,
                backend = target.backend,
                path = target.path,
                mtime = target.mtime,
                size = target.size,
            )
            ?.onFailure { downloadError = it }
            ?.getOrNull()

    val downloaded = downloadedFile?.let { file ->
        runCatching { file.readBytes() }.onFailure { downloadError = it }.getOrNull()
    }
    val rawHtmlBytes: ByteArray
    val cacheFile: File
    if (downloaded != null) {
        rawHtmlBytes = downloaded
        cacheFile = downloadedFile
    } else {
        val fallback =
            target.fallbackReadText?.let { runCatching(it).getOrNull() }
                ?: return previewLoadFailed(downloadError)
        rawHtmlBytes = fallback.text.toByteArray(Charsets.UTF_8)
        cacheFile =
            PreviewFileCache.newFile(PreviewFileCache.cacheDir(context), "preview-", ".html") {
                    it.writeBytes(rawHtmlBytes)
                }
                .getOrElse {
                    return PreviewState.Failed(
                        Strings.filePreviewLoadFailed(it.message ?: Strings.chatSaveFailed()),
                    )
                }
    }
    val sourceLimit = HubFileOps.DEFAULT_TEXT_READ_BYTES.toInt()
    val truncated = rawHtmlBytes.size > sourceLimit
    val sourceText = utf8Prefix(rawHtmlBytes, sourceLimit)
    // 判断只看开头 4096 个字符，最多占 12 KiB。
    val fragment = !hasFullHtmlDocument(utf8Prefix(rawHtmlBytes, FULL_DOCUMENT_PROBE_BYTES))
    val lines = sourceText.lines()
    return PreviewState.Ready(
        HtmlContent(
            rawBytes = rawHtmlBytes,
            fragment = fragment,
            cacheFile = cacheFile,
            sourceText = sourceText,
            sourceLines = lines,
            sourceTruncated = truncated,
            totalBytes = rawHtmlBytes.size.toLong(),
        ),
    )
}
