package com.zeta.shell

import java.net.URI

object DomainSelection {
    /** Picks the first domain that is not the current one, so a switch always moves. */
    fun next(domains: List<String>, current: String?): String? =
        domains.firstOrNull { it != current } ?: domains.firstOrNull()

    /** Carries the current path and query over to the new origin; POST bodies cannot be replayed. */
    fun withPath(origin: String, currentUrl: String?): String {
        val uri = currentUrl?.let { runCatching { URI(it) }.getOrNull() } ?: return origin
        if (uri.scheme != "https" || uri.host == null) return origin
        val path = uri.rawPath ?: return origin
        if (path.isEmpty() || path == "/") return origin
        val query = uri.rawQuery?.let { "?$it" } ?: ""
        return origin + path + query
    }

    fun originOf(url: String): String? {
        val uri = runCatching { URI(url) }.getOrNull() ?: return null
        val scheme = uri.scheme ?: return null
        val host = uri.host ?: return null
        val port = if (uri.port == -1) "" else ":${uri.port}"
        return "$scheme://$host$port"
    }
}
