package com.zeta.shell

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.security.KeyPairGenerator
import java.security.Signature
import java.time.Instant
import java.util.Base64

class SignedConfigurationTest {
    private val now = Instant.parse("2026-01-01T00:00:00Z")
    private val keys = KeyPairGenerator.getInstance("Ed25519").generateKeyPair()
    private val publicKey = keys.public.encoded.takeLast(32).toByteArray()

    private fun envelope(app: String = "com.example.app", version: Long = 2,
                         expires: String = "2026-01-02T00:00:00Z",
                         domains: List<String> = listOf("https://first.example", "https://second.example")): String {
        val payload = JSONObject()
            .put("appId", app).put("version", version).put("expiresAt", expires)
            .put("domains", JSONArray(domains)).toString().toByteArray()
        val signer = Signature.getInstance("Ed25519")
        signer.initSign(keys.private)
        signer.update(payload)
        return JSONObject().put("payload", Base64.getEncoder().encodeToString(payload))
            .put("signature", Base64.getEncoder().encodeToString(signer.sign())).toString()
    }

    @Test fun acceptsValidSignedConfiguration() {
        val config = SignedConfiguration.verify(envelope(), publicKey, "com.example.app", 2, now)
        assertEquals(2L, config.version)
        assertEquals(listOf("https://first.example", "https://second.example"), config.domains)
    }

    @Test fun rejectsTamperingWrongAppExpiredAndRollback() {
        val original = JSONObject(envelope())
        original.put("payload", Base64.getEncoder().encodeToString("{}".toByteArray()))
        assertThrows(Exception::class.java) {
            SignedConfiguration.verify(original.toString(), publicKey, "com.example.app", 0, now)
        }
        assertThrows(IllegalArgumentException::class.java) {
            SignedConfiguration.verify(envelope(app = "com.example.other"), publicKey, "com.example.app", 0, now)
        }
        assertThrows(IllegalArgumentException::class.java) {
            SignedConfiguration.verify(envelope(expires = "2026-01-01T00:00:00Z"), publicKey, "com.example.app", 0, now)
        }
        assertThrows(IllegalArgumentException::class.java) {
            SignedConfiguration.verify(envelope(version = 1), publicKey, "com.example.app", 2, now)
        }
    }

    @Test fun rejectsUnsafeDomains() {
        for (domain in listOf("http://example.com", "https://user@example.com", "https://example.com/path")) {
            assertThrows(IllegalArgumentException::class.java) {
                SignedConfiguration.verify(envelope(domains = listOf(domain)), publicKey, "com.example.app", 0, now)
            }
        }
    }
}
