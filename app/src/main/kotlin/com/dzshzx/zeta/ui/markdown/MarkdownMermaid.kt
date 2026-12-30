package com.dzshzx.zeta.ui.markdown

import android.annotation.SuppressLint
import android.content.Context
import android.util.Base64
import android.view.View
import android.webkit.JavascriptInterface
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.annotation.Keep
import androidx.collection.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Images
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.applySandboxedWebViewDefaults
import com.dzshzx.zeta.ui.components.destroySandboxedWebView
import com.dzshzx.zeta.ui.components.forbiddenWebResponse
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import java.security.MessageDigest
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 单张离线渲染完成的 Mermaid 图表位图与带主题底色的 PNG 导出字节。 */
@Immutable
internal class RenderedMermaidDiagram(
    val cacheKey: String,
    val bitmap: ImageBitmap,
    val exportBytes: ByteArray,
)

internal sealed interface MermaidRenderResult {
    data object Loading : MermaidRenderResult

    data class Ready(val diagram: RenderedMermaidDiagram) : MermaidRenderResult

    data class Failed(val reason: String, val transient: Boolean = false) : MermaidRenderResult
}

internal fun interface MermaidRenderer {
    suspend fun render(context: Context, code: String, dark: Boolean): MermaidRenderResult
}

/** 供离线渲染与测试替换的 Mermaid 渲染入口。 */
internal object MermaidEngine {
    internal const val VIRTUAL_HOST = "zeta-mermaid.local"
    internal const val ENTRY_URL = "https://$VIRTUAL_HOST/"
    internal const val SCRIPT_URL = "https://$VIRTUAL_HOST/mermaid.min.js"
    internal const val ASSET_PATH = "mermaid/mermaid.min.js"
    internal const val JS_BRIDGE_NAME = "ZetaMermaid"
    internal const val MIN_RASTER_EDGE_PX = 1024
    internal const val MAX_RASTER_EDGE_PX = 2048

    private const val CACHE_MAX_BYTES = 32 * 1024 * 1024
    private const val WEBVIEW_IDLE_RELEASE_MS = 30_000L

    /**
     * 按当前视口宽度计算 Mermaid SVG 栅格化边长（2x 像素密度且封顶于 [MIN_RASTER_EDGE_PX]..[MAX_RASTER_EDGE_PX]），避免窄屏过度分配
     * GPU 位图显存。
     */
    internal fun resolveRasterEdgePx(viewportWidthPx: Int): Int {
        if (viewportWidthPx <= 0) return MAX_RASTER_EDGE_PX
        return (viewportWidthPx * 2).coerceIn(MIN_RASTER_EDGE_PX, MAX_RASTER_EDGE_PX)
    }

    @Keep
    internal class ZetaMermaidBridge(
        // 使用型变签名以同时承载内部的 CompletableDeferred<String?> 与既有单测里的 CompletableDeferred<String>
        private val pending: ConcurrentHashMap<String, out CompletableDeferred<in String>>,
    ) {
        @Keep
        @JavascriptInterface
        fun onRendered(requestId: String, resultJson: String) {
            pending.remove(requestId)?.complete(resultJson)
        }
    }

    @Volatile var overrideRenderer: MermaidRenderer? = null

    private val cache =
        object : LruCache<String, MermaidRenderResult>(CACHE_MAX_BYTES) {
            override fun sizeOf(key: String, value: MermaidRenderResult): Int {
                val ready = value as? MermaidRenderResult.Ready ?: return 1024
                val bmp = ready.diagram.bitmap
                val bitmapBytes = bmp.width.toLong() * bmp.height.toLong() * 4L
                val total = bitmapBytes + ready.diagram.exportBytes.size.toLong()
                return total.coerceIn(1024L, Int.MAX_VALUE.toLong()).toInt()
            }
        }
    private val renderMutex = Mutex()
    private val json = Json { ignoreUnknownKeys = true }
    private val idleScope by lazy { CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate) }
    private val pendingRenders = ConcurrentHashMap<String, CompletableDeferred<String?>>()
    private val bridge = ZetaMermaidBridge(pendingRenders)
    private val requestSeq = AtomicLong(0L)

    @Volatile private var webView: WebView? = null
    private var readyDeferred: CompletableDeferred<Boolean>? = null
    private var idleReleaseJob: Job? = null

    internal fun harnessHtmlForTest(): String = HARNESS_HTML

    fun clearCache() {
        cache.evictAll()
    }

    /** 主动销毁离屏 WebView 实例并重置就绪态，避免长时间驻留内存或超时后死锁。 */
    internal fun resetWebViewOnMain() {
        idleReleaseJob?.cancel()
        idleReleaseJob = null
        val wv = webView
        webView = null
        readyDeferred?.complete(false)
        readyDeferred = null
        val snapshot = pendingRenders.keys.toList()
        for (reqId in snapshot) {
            pendingRenders.remove(reqId)?.complete(null)
        }
        destroySandboxedWebView(wv)
    }

    private fun scheduleIdleRelease() {
        idleReleaseJob?.cancel()
        idleReleaseJob = idleScope.launch {
            delay(WEBVIEW_IDLE_RELEASE_MS)
            // 下一次渲染在锁内取消这个任务，拿到锁就说明期间没有新的渲染。
            renderMutex.withLock {
                idleReleaseJob = null
                resetWebViewOnMain()
            }
        }
    }

    private val sha256Local =
        object : ThreadLocal<MessageDigest>() {
            override fun initialValue(): MessageDigest = MessageDigest.getInstance("SHA-256")
        }

    fun cacheKey(
        code: String,
        dark: Boolean,
        backgroundArgb: Int = android.graphics.Color.WHITE,
        edgePx: Int = MAX_RASTER_EDGE_PX,
    ): String {
        val digest = sha256Local.get()!!.apply { reset() }
        digest.update(if (dark) 1 else 0)
        digest.update((backgroundArgb ushr 24).toByte())
        digest.update((backgroundArgb ushr 16).toByte())
        digest.update((backgroundArgb ushr 8).toByte())
        digest.update(backgroundArgb.toByte())
        if (edgePx != MAX_RASTER_EDGE_PX) {
            digest.update((edgePx ushr 8).toByte())
            digest.update(edgePx.toByte())
        }
        digest.update(code.toByteArray(Charsets.UTF_8))
        return "mermaid:" + digest.digest().toHexString()
    }

    internal fun cachedByKey(key: String): MermaidRenderResult? =
        if (overrideRenderer != null) null else cache.get(key)

    /** 已经渲染过的图，没有时为 null；供界面首帧直接显示。 */
    fun cached(
        code: String,
        dark: Boolean,
        backgroundArgb: Int,
        edgePx: Int = MAX_RASTER_EDGE_PX,
    ): MermaidRenderResult? =
        if (overrideRenderer != null) null
        else cache.get(cacheKey(code.trim(), dark, backgroundArgb, edgePx))

    suspend fun render(
        context: Context,
        code: String,
        dark: Boolean,
        backgroundArgb: Int = android.graphics.Color.WHITE,
        edgePx: Int = MAX_RASTER_EDGE_PX,
        precomputedKey: String? = null,
    ): MermaidRenderResult {
        val trimmed = code.trim()
        if (trimmed.isEmpty()) return MermaidRenderResult.Failed("empty")
        overrideRenderer?.let {
            return it.render(context, trimmed, dark)
        }
        val clampedEdge = edgePx.coerceIn(MIN_RASTER_EDGE_PX, MAX_RASTER_EDGE_PX)
        val key =
            if (precomputedKey != null && clampedEdge == edgePx) precomputedKey
            else cacheKey(trimmed, dark, backgroundArgb, clampedEdge)
        cache.get(key)?.let {
            return it
        }
        return renderOfflineWebView(
            context.applicationContext,
            key,
            trimmed,
            dark,
            backgroundArgb,
            clampedEdge,
        )
    }

    /** 判断沙盒 Mermaid WebView 请求的放行策略：仅放行虚拟域入口页与本地打包的 `mermaid.min.js`，其余全部 403 拦截。 */
    internal fun isAllowedAssetRequest(url: String): Boolean = url == ENTRY_URL || url == SCRIPT_URL

    internal sealed interface ParsedRenderResponse {
        data class Png(val base64: String) : ParsedRenderResponse

        data class Failed(val reason: String, val transient: Boolean) : ParsedRenderResponse
    }

    /** 将主题底色转为 Mermaid / Canvas 可用的 `#rrggbb` 色值。 */
    internal fun formatBackgroundHex(backgroundArgb: Int): String =
        String.format("#%06x", backgroundArgb and 0xFFFFFF)

    @Serializable
    private data class MermaidRenderPayloadWire(
        val ok: Boolean? = null,
        val png: String? = null,
        val error: String? = null,
        val transient: Boolean? = null,
    )

    /** 解析离屏 WebView 回调的 JSON 负载，抽取 PNG Base64 或错误原因。 */
    internal fun parseRenderResponse(resultJson: String): ParsedRenderResponse {
        val parsed =
            runCatching { json.decodeFromString<MermaidRenderPayloadWire>(resultJson) }.getOrNull()
                ?: return ParsedRenderResponse.Failed("invalid response", transient = true)
        if (parsed.ok != true) {
            val err = parsed.error ?: "syntax error"
            val transient = parsed.transient ?: false
            return ParsedRenderResponse.Failed(err, transient = transient)
        }
        val base64 = parsed.png?.trim().orEmpty().removePrefix("data:image/png;base64,")
        if (base64.isEmpty()) {
            return ParsedRenderResponse.Failed("empty png", transient = true)
        }
        return ParsedRenderResponse.Png(base64)
    }

    internal fun decodeRenderPayload(
        resultJson: String,
        cacheKey: String,
        edgePx: Int,
    ): MermaidRenderResult =
        when (val parsed = parseRenderResponse(resultJson)) {
            is ParsedRenderResponse.Failed ->
                MermaidRenderResult.Failed(parsed.reason, transient = parsed.transient)
            is ParsedRenderResponse.Png -> runCatching {
                    val pngBytes = Base64.decode(parsed.base64, Base64.DEFAULT)
                    val decoded = Images.decodeWithin(pngBytes, edgePx)
                    MermaidRenderResult.Ready(
                        RenderedMermaidDiagram(
                            cacheKey = cacheKey,
                            bitmap = decoded.bitmap.asImageBitmap(),
                            exportBytes = pngBytes,
                        ),
                    )
                }
                    .getOrElse { err ->
                        if (err is CancellationException) throw err
                        MermaidRenderResult.Failed(
                            err.message ?: "decode failed",
                            transient = true,
                        )
                    }
        }

    private suspend fun renderOfflineWebView(
        appContext: Context,
        key: String,
        code: String,
        dark: Boolean,
        backgroundArgb: Int,
        edgePx: Int,
    ): MermaidRenderResult = renderMutex.withLock {
        cache.get(key)?.let {
            return@withLock it
        }
        idleReleaseJob?.cancel()
        idleReleaseJob = null
        val reqId = "m_${requestSeq.incrementAndGet()}"
        val deferred = CompletableDeferred<String?>()
        pendingRenders[reqId] = deferred
        val bgHex = formatBackgroundHex(backgroundArgb)
        val payloadJson =
            try {
                withTimeoutOrNull(12_000L) {
                    val launched =
                        withContext(Dispatchers.Main) {
                            val wv = ensureWebView(appContext) ?: return@withContext false
                            val reqJson = JsonPrimitive(reqId).toString()
                            val codeJson = JsonPrimitive(code).toString()
                            val theme = if (dark) "dark" else "default"
                            val invokeJs =
                                "window.__zetaStartRender($reqJson, $codeJson, '$theme', '$bgHex', $edgePx);"
                            wv.evaluateJavascript(invokeJs, null)
                            true
                        }
                    if (!launched) return@withTimeoutOrNull null
                    deferred.await()
                }
            } finally {
                pendingRenders.remove(reqId)
                if (webView != null) {
                    scheduleIdleRelease()
                }
            }
        if (payloadJson == null) {
            withContext(Dispatchers.Main) { resetWebViewOnMain() }
            return@withLock MermaidRenderResult.Failed("timeout", transient = true)
        }

        val result =
            withContext(Dispatchers.Default) {
                decodeRenderPayload(resultJson = payloadJson, cacheKey = key, edgePx = edgePx)
            }
        if (result is MermaidRenderResult.Failed && result.transient) {
            withContext(Dispatchers.Main) { resetWebViewOnMain() }
        }
        // 不缓存瞬时超时与运行时栅格化/解码失败，允许后续重试成功；在锁内写入缓存以保证并发相同图表第二次进锁直接命中。
        if (
            result is MermaidRenderResult.Ready ||
                (result is MermaidRenderResult.Failed && !result.transient)
        ) {
            cache.put(key, result)
        }
        result
    }

    @SuppressLint("SetJavaScriptEnabled")
    private suspend fun ensureWebView(appContext: Context): WebView? {
        webView?.let {
            return if (readyDeferred?.await() == true) it else null
        }
        val ready = CompletableDeferred<Boolean>()
        readyDeferred = ready
        val wv = runCatching {
            WebView(appContext).apply {
                setLayerType(View.LAYER_TYPE_SOFTWARE, null)
                layout(0, 0, 1080, 1080)
                applySandboxedWebViewDefaults(this, allowMixedContent = false)
                addJavascriptInterface(bridge, JS_BRIDGE_NAME)
                webViewClient =
                    object : WebViewClient() {
                        override fun shouldInterceptRequest(
                            view: WebView?,
                            request: WebResourceRequest?,
                        ): WebResourceResponse {
                            val url = request?.url?.toString().orEmpty()
                            if (!isAllowedAssetRequest(url)) return forbiddenWebResponse()
                            val entry = url == ENTRY_URL
                            return runCatching {
                                WebResourceResponse(
                                    if (entry) "text/html" else "text/javascript",
                                    "utf-8",
                                    200,
                                    "OK",
                                    emptyMap(),
                                    if (entry) HARNESS_HTML.byteInputStream()
                                    else appContext.assets.open(ASSET_PATH),
                                )
                            }
                                .getOrElse { forbiddenWebResponse() }
                        }

                        override fun shouldOverrideUrlLoading(
                            view: WebView?,
                            request: WebResourceRequest?,
                        ): Boolean = true

                        // 不处理的话，渲染进程崩溃或被系统回收时整个应用会跟着退出
                        override fun onRenderProcessGone(
                            view: WebView,
                            detail: RenderProcessGoneDetail,
                        ): Boolean {
                            if (view === webView) resetWebViewOnMain()
                            else destroySandboxedWebView(view)
                            return true
                        }

                        override fun onPageFinished(view: WebView?, url: String?) {
                            if (url == ENTRY_URL && view === webView) {
                                ready.complete(true)
                            }
                        }
                    }
                loadUrl(ENTRY_URL)
            }
        }
            .getOrNull()
        if (wv == null) {
            ready.complete(false)
            readyDeferred = null
            return null
        }
        webView = wv
        return if (ready.await()) wv else null
    }

    private const val HARNESS_HTML =
        """<!doctype html>
<html>
<head>
<meta charset="utf-8">
<script src="https://zeta-mermaid.local/mermaid.min.js"></script>
<script>
window.__zetaSeq = 0;
function __zetaParseCssPx(raw) {
  if (!raw) return 0;
  var s = String(raw).trim();
  if (!s || s.endsWith("%")) return 0;
  var n = parseFloat(s);
  return Number.isFinite(n) && n > 0 ? n : 0;
}
function __zetaSvgSize(svgEl) {
  var vb = (svgEl.getAttribute("viewBox") || "").trim().split(/[\s,]+/).map(Number);
  var hasVb = vb.length === 4 && Number.isFinite(vb[2]) && Number.isFinite(vb[3]) && vb[2] > 0 && vb[3] > 0;
  var w = __zetaParseCssPx(svgEl.getAttribute("width"));
  var h = __zetaParseCssPx(svgEl.getAttribute("height"));
  if (hasVb) {
    if (!w) w = vb[2];
    if (!h) h = vb[3];
  }
  if (!w) w = 640;
  if (!h) h = 360;
  return { w: w, h: h, hasVb: hasVb };
}
function __zetaBase64Utf8(text) {
  var bytes = new TextEncoder().encode(text);
  var chunks = [];
  for (var i = 0; i < bytes.length; i += 0x8000) {
    chunks.push(String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000)));
  }
  return btoa(chunks.join(""));
}
window.__zetaStartRender = function(reqId, code, theme, bgHex, maxEdge) {
  var seq = ++window.__zetaSeq;
  var deliver = function(payload) {
    if (window.ZetaMermaid && window.ZetaMermaid.onRendered) {
      window.ZetaMermaid.onRendered(reqId, JSON.stringify(payload));
    }
  };
  var bg = bgHex || (theme === "dark" ? "#1a1a1a" : "#ffffff");
  if (!window.mermaid) {
    deliver({ ok: false, error: "mermaid unavailable", transient: true });
    return;
  }
  try {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      theme: theme,
      themeVariables: { background: bg },
      output: { cssVariables: false },
      htmlLabels: false,
      flowchart: { htmlLabels: false },
      class: { htmlLabels: false }
    });
    mermaid.render("zeta_m_" + seq, code).then(function(res) {
      var svgText = res && res.svg ? res.svg : "";
      if (!svgText) {
        deliver({ ok: false, error: "empty svg", transient: true });
        return;
      }
      var doc = new DOMParser().parseFromString(svgText, "image/svg+xml");
      var svgEl = doc.documentElement;
      if (!svgEl || svgEl.nodeName.toLowerCase() !== "svg") {
        deliver({ ok: false, error: "invalid svg", transient: true });
        return;
      }
      var size = __zetaSvgSize(svgEl);
      var edge = Number.isFinite(maxEdge) && maxEdge > 0 ? maxEdge : 2048;
      var scale = Math.min(3, edge / Math.max(size.w, size.h));
      if (!(scale > 0)) scale = 1;
      var cw = Math.min(edge, Math.max(1, Math.round(size.w * scale)));
      var ch = Math.min(edge, Math.max(1, Math.round(size.h * scale)));
      if (!size.hasVb) {
        svgEl.setAttribute("viewBox", "0 0 " + size.w + " " + size.h);
      }
      if (svgEl.style) svgEl.style.removeProperty("max-width");
      svgEl.setAttribute("width", String(cw));
      svgEl.setAttribute("height", String(ch));
      if (!svgEl.getAttribute("xmlns")) {
        svgEl.setAttribute("xmlns", "http://www.w3.org/2000/svg");
      }
      var serialized = new XMLSerializer().serializeToString(svgEl);
      var img = new Image();
      img.onload = function() {
        try {
          var canvas = document.createElement("canvas");
          canvas.width = cw;
          canvas.height = ch;
          var ctx = canvas.getContext("2d");
          if (!ctx) {
            deliver({ ok: false, error: "canvas unavailable", transient: true });
            return;
          }
          ctx.fillStyle = bg;
          ctx.fillRect(0, 0, cw, ch);
          ctx.drawImage(img, 0, 0, cw, ch);
          var dataUrl = canvas.toDataURL("image/png");
          var prefix = "data:image/png;base64,";
          if (!dataUrl || !dataUrl.startsWith(prefix) || dataUrl.length <= prefix.length) {
            deliver({ ok: false, error: "invalid png", transient: true });
            return;
          }
          deliver({ ok: true, png: dataUrl.slice(prefix.length) });
        } catch (err) {
          deliver({ ok: false, error: String(err && err.message || err), transient: true });
        }
      };
      img.onerror = function() {
        deliver({ ok: false, error: "svg rasterize failed", transient: true });
      };
      img.src = "data:image/svg+xml;base64," + __zetaBase64Utf8(serialized);
    }).catch(function(err) {
      var isMermaidError = !!(err && err.name === "MermaidError" && (err.code === "SYNTAX" || err.code === "SEMANTIC" || err.code === "LIMIT" || err.code === "UNSUPPORTED_DIAGRAM"));
      deliver({ ok: false, error: String(err && err.message || err), transient: !isMermaidError });
    });
  } catch (e) {
    deliver({ ok: false, error: String(e && e.message || e), transient: true });
  }
};
</script>
</head>
<body><div id="stage"></div></body>
</html>"""
}

@Composable
internal fun MermaidBlockView(
    block: MarkdownCodeBlock,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val bgArgb = colors.surface.toArgb()
    val style = scope.style
    val openViewer = LocalOpenImageViewer.current
    var showSource by rememberSaveable(block.start, block.code.hashCode()) { mutableStateOf(false) }
    // 查到的文字在图表源码里：切到源码才看得见
    val found = currentFindLocation(remember(block) { listOf(listOf(block)) })
    LaunchedEffect(found) { if (found != null) showSource = true }

    val density = LocalDensity.current
    val containerWidthPx = LocalWindowInfo.current.containerSize.width
    val fallbackWidthPx = with(density) { LocalConfiguration.current.screenWidthDp.dp.roundToPx() }
    val rasterEdgePx =
        MermaidEngine.resolveRasterEdgePx(
            if (containerWidthPx > 0) containerWidthPx else fallbackWidthPx,
        )

    val trimmedCode = remember(block.code) { block.code.trim() }
    val clampedEdgePx =
        rasterEdgePx.coerceIn(MermaidEngine.MIN_RASTER_EDGE_PX, MermaidEngine.MAX_RASTER_EDGE_PX)
    val cacheKey =
        remember(trimmedCode, dark, bgArgb, clampedEdgePx) {
            MermaidEngine.cacheKey(trimmedCode, dark, bgArgb, clampedEdgePx)
        }
    val cached =
        remember(cacheKey, MermaidEngine.overrideRenderer) {
            MermaidEngine.cachedByKey(cacheKey)
        }
    val renderState =
        cached
            ?: produceState<MermaidRenderResult>(
                    MermaidRenderResult.Loading,
                    cacheKey,
                    trimmedCode,
                    dark,
                    bgArgb,
                    clampedEdgePx,
                ) {
                    value = MermaidRenderResult.Loading
                    value =
                        MermaidEngine.render(
                            context = context,
                            code = trimmedCode,
                            dark = dark,
                            backgroundArgb = bgArgb,
                            edgePx = clampedEdgePx,
                            precomputedKey = cacheKey,
                        )
                }
                .value

    // 语法错误或无法渲染时优雅回退为源码框
    if (renderState is MermaidRenderResult.Failed) {
        CodeBlockView(block, scope, modifier)
        return
    }

    if (showSource) {
        CodeBlockView(
            block = block,
            scope = scope,
            modifier = modifier,
            extraHeaderAction = {
                FlatIconButton(
                    icon = MiuixSymbolIcons.MindMap,
                    contentDescription = Strings.markdownMermaidShowDiagram(),
                    size = IconButtonSize.Small,
                    tint = style.secondaryColor,
                ) {
                    showSource = false
                }
            },
        )
        return
    }

    Column(modifier.fillMaxWidth().nestedBlock()) {
        NestedCodeCardHeader(
            title = Strings.markdownMermaidTitle(),
            style = style,
            icon = MiuixSymbolIcons.MindMap,
        ) {
            FlatIconButton(
                icon = ZetaIcons.Code,
                contentDescription = Strings.markdownMermaidShowSource(),
                size = IconButtonSize.Small,
                tint = style.secondaryColor,
            ) {
                showSource = true
            }
            CopyIconButton(
                text = block.code,
                size = IconButtonSize.Small,
                tint = style.secondaryColor,
                contentDescription = Strings.markdownCopyCode(),
            )
        }
        when (val current = renderState) {
            MermaidRenderResult.Loading -> {
                Box(
                    Modifier.fillMaxWidth().height(120.dp).padding(ZetaSpacing.MdPlus),
                    contentAlignment = Alignment.Center,
                ) {
                    LoadingPlaceholder(fill = false)
                }
            }
            is MermaidRenderResult.Ready -> {
                val diagram = current.diagram
                val bmp = diagram.bitmap
                val ratio =
                    (bmp.width.toFloat() / bmp.height.coerceAtLeast(1)).coerceIn(0.45f, 3.2f)
                Box(
                    modifier =
                        Modifier.fillMaxWidth()
                            .clickable(enabled = openViewer != null, role = Role.Button) {
                                openViewer?.invoke(
                                    InlineImage(
                                        key = diagram.cacheKey,
                                        base64 =
                                            Base64.encodeToString(
                                                diagram.exportBytes,
                                                Base64.NO_WRAP,
                                            ),
                                    ),
                                )
                            }
                            .padding(ZetaSpacing.Md),
                    contentAlignment = Alignment.Center,
                ) {
                    Image(
                        bitmap = bmp,
                        contentDescription = Strings.markdownMermaidTitle(),
                        contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxWidth().aspectRatio(ratio),
                    )
                }
            }
            is MermaidRenderResult.Failed -> Unit
        }
    }
}
