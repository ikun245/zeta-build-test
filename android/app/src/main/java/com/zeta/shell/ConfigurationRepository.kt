package com.zeta.shell

import android.content.Context
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.time.Instant
import java.util.Base64

/**
 * Resolves the domain to load from the distribution endpoint, which is fixed for the
 * lifetime of the install. The last good answer is cached so a failed refresh still starts.
 */
class ConfigurationRepository(private val context: Context) {
    private val prefs = context.getSharedPreferences("zeta_config", Context.MODE_PRIVATE)

    data class Resolved(val domains: List<String>, val version: Long, val fromCache: Boolean)

    fun cached(): Resolved? {
        val envelope = prefs.getString(KEY_ENVELOPE, null) ?: return null
        val version = prefs.getLong(KEY_VERSION, 0)
        return verify(envelope, version)?.let { Resolved(it.domains, it.version, true) }
    }

    /** Returns null when the endpoint is unreachable or answers with something unusable. */
    fun refresh(minVersion: Long): Resolved? {
        val envelope = download() ?: return null
        val config = verify(envelope, minVersion) ?: return null
        prefs.edit()
            .putString(KEY_ENVELOPE, envelope)
            .putLong(KEY_VERSION, config.version)
            .apply()
        return Resolved(config.domains, config.version, false)
    }

    private fun download(): String? {
        val base = context.getString(R.string.config_url)
        val key = context.getString(R.string.config_public_key)
        if (base.isBlank() || key.isBlank()) return null
        val url = URL(base.trimEnd('/') + "/api/v1/apps/" + context.packageName + "/config")
        val connection = (url.openConnection() as HttpURLConnection).apply {
            connectTimeout = 5000
            readTimeout = 5000
            requestMethod = "GET"
            setRequestProperty("Accept", "application/json")
            instanceFollowRedirects = false
        }
        return try {
            if (connection.responseCode != HttpURLConnection.HTTP_OK) return null
            connection.inputStream.bufferedReader().use { it.readText() }
        } catch (error: Exception) {
            null
        } finally {
            connection.disconnect()
        }
    }

    private fun verify(envelope: String, minVersion: Long): VerifiedConfiguration? = try {
        val key = Base64.getDecoder().decode(context.getString(R.string.config_public_key))
        SignedConfiguration.verify(envelope, key, context.packageName, minVersion, Instant.now())
    } catch (error: Exception) {
        null
    }

    private companion object {
        const val KEY_ENVELOPE = "envelope"
        const val KEY_VERSION = "version"
    }
}
