package com.zeta.shell

import com.google.crypto.tink.subtle.Ed25519Verify
import org.json.JSONObject
import java.net.URI
import java.time.Instant
import java.util.Base64

data class VerifiedConfiguration(
    val version: Long,
    val expiresAt: Instant,
    val domains: List<String>,
)

object SignedConfiguration {
    fun verify(envelope: String, publicKey: ByteArray, appId: String, minVersion: Long, now: Instant): VerifiedConfiguration {
        require(publicKey.size == 32) { "Invalid public key" }
        val wrapper = JSONObject(envelope)
        val payload = Base64.getDecoder().decode(wrapper.getString("payload"))
        val signature = Base64.getDecoder().decode(wrapper.getString("signature"))
        Ed25519Verify(publicKey).verify(signature, payload)

        val json = JSONObject(String(payload, Charsets.UTF_8))
        require(json.getString("appId") == appId) { "Configuration belongs to another app" }
        val version = json.getLong("version")
        require(version > 0 && version >= minVersion) { "Configuration rollback rejected" }
        val expiresAt = Instant.parse(json.getString("expiresAt"))
        require(expiresAt.isAfter(now)) { "Configuration has expired" }
        val array = json.getJSONArray("domains")
        require(array.length() in 1..30) { "Invalid domain count" }
        val domains = (0 until array.length()).map {
            val domain = array.getString(it)
            require(domain.length <= 2048 && isHttpsOrigin(domain)) { "Invalid HTTPS origin" }
            domain.trimEnd('/')
        }
        require(domains.size == domains.toSet().size) { "Duplicate domains" }
        return VerifiedConfiguration(version, expiresAt, domains)
    }

    fun isHttpsOrigin(value: String): Boolean {
        val uri = URI(value)
        return uri.scheme == "https" && uri.host != null && uri.userInfo == null &&
            uri.port != 0 && uri.port <= 65535 && (uri.rawPath.isNullOrEmpty() || uri.rawPath == "/") &&
            uri.rawQuery == null && uri.rawFragment == null
    }
}
