package com.zeta.shell

import android.annotation.SuppressLint
import android.app.Activity
import android.graphics.Bitmap
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import android.view.View
import android.view.WindowInsets
import android.view.WindowInsetsController
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import java.util.concurrent.Executors

class MainActivity : Activity() {
    private lateinit var webView: WebView
    private val repository by lazy { ConfigurationRepository(this) }
    private val worker = Executors.newSingleThreadExecutor()

    private var domains: List<String> = emptyList()
    private var version = 0L
    private var currentOrigin: String? = null
    private var failures = 0
    private var loaded = false

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        webView = WebView(this)
        webView.settings.javaScriptEnabled = true
        webView.settings.domStorageEnabled = true
        webView.webViewClient = Client()
        val root = FrameLayout(this)
        root.setBackgroundColor(Color.WHITE)
        root.addView(webView, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        setContentView(root)
        applyFullScreen(root)
        if (savedInstanceState == null || webView.restoreState(savedInstanceState) == null) {
            start()
        } else {
            loaded = true
            currentOrigin = webView.url?.let(DomainSelection::originOf)
        }
    }

    // 内容铺满全屏；仅在状态栏/刘海和三键导航栏处留出空白，避免网页被遮挡。
    private fun applyFullScreen(root: View) {
        window.statusBarColor = Color.TRANSPARENT
        window.navigationBarColor = Color.TRANSPARENT
        if (Build.VERSION.SDK_INT >= 30) {
            window.setDecorFitsSystemWindows(false)
            window.insetsController?.setSystemBarsAppearance(
                WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS,
                WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS,
            )
            root.setOnApplyWindowInsetsListener { view, insets ->
                val top = insets.getInsets(WindowInsets.Type.statusBars() or WindowInsets.Type.displayCutout())
                val bottom = insets.getInsets(WindowInsets.Type.tappableElement())
                view.setPadding(top.left, top.top, top.right, bottom.bottom)
                WindowInsets.CONSUMED
            }
        } else {
            var flags = View.SYSTEM_UI_FLAG_LAYOUT_STABLE or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
            if (Build.VERSION.SDK_INT >= 23) flags = flags or View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR
            window.decorView.systemUiVisibility = flags
            @Suppress("DEPRECATION")
            root.setOnApplyWindowInsetsListener { view, insets ->
                view.setPadding(insets.systemWindowInsetLeft, insets.systemWindowInsetTop, insets.systemWindowInsetRight, 0)
                insets
            }
        }
        root.requestApplyInsets()
    }

    private fun start() {
        val cached = repository.cached()
        if (cached != null) {
            apply(cached.domains, cached.version)
            load(domains.first())
        }
        worker.execute {
            val fresh = repository.refresh(version)
            runOnUiThread {
                if (fresh == null) {
                    if (!loaded) loadFallback()
                    return@runOnUiThread
                }
                val changed = fresh.version > version
                apply(fresh.domains, fresh.version)
                if (!loaded) {
                    load(domains.first())
                } else if (changed && domains.first() != currentOrigin) {
                    load(DomainSelection.withPath(domains.first(), webView.url))
                }
            }
        }
    }

    private fun apply(list: List<String>, newVersion: Long) {
        domains = list
        version = newVersion
    }

    private fun loadFallback() {
        val fallback = getString(R.string.app_url)
        if (fallback.isNotBlank()) load(fallback)
    }

    private fun load(url: String) {
        loaded = true
        failures = 0
        webView.loadUrl(url)
    }

    private fun retryNext() {
        val next = DomainSelection.next(domains, currentOrigin)
        if (next == null || failures >= domains.size) {
            showError()
            return
        }
        failures++
        load(DomainSelection.withPath(next, webView.url))
    }

    private fun showError() {
        webView.loadDataWithBaseURL(
            null,
            "<meta name=viewport content='width=device-width,initial-scale=1'>" +
                "<p style='font:16px sans-serif;padding:24px'>无法加载网站，请检查网络后重新打开应用。</p>",
            "text/html", "utf-8", null,
        )
    }

    private inner class Client : WebViewClient() {
        override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {
            currentOrigin = DomainSelection.originOf(url)
        }

        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (request.isForMainFrame) retryNext()
        }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        webView.saveState(outState)
        super.onSaveInstanceState(outState)
    }

    @Deprecated("Deprecated in Android")
    override fun onBackPressed() {
        if (webView.canGoBack()) webView.goBack() else super.onBackPressed()
    }

    override fun onDestroy() {
        worker.shutdown()
        super.onDestroy()
    }
}
