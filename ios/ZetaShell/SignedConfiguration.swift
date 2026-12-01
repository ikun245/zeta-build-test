import CryptoKit
import Foundation

struct VerifiedConfiguration {
    let version: Int
    let domains: [String]
}

enum ConfigurationError: Error {
    case badKey, badEnvelope, badSignature, wrongApp, expired, rollback, badDomains
}

enum SignedConfiguration {
    static func verify(_ envelope: String, publicKey: Data, appID: String, minVersion: Int, now: Date) throws -> VerifiedConfiguration {
        guard publicKey.count == 32 else { throw ConfigurationError.badKey }
        guard let wrapper = try? JSONSerialization.jsonObject(with: Data(envelope.utf8)) as? [String: Any],
              let payloadText = wrapper["payload"] as? String,
              let signatureText = wrapper["signature"] as? String,
              let payload = Data(base64Encoded: payloadText),
              let signature = Data(base64Encoded: signatureText) else {
            throw ConfigurationError.badEnvelope
        }
        let key = try Curve25519.Signing.PublicKey(rawRepresentation: publicKey)
        guard key.isValidSignature(signature, for: payload) else { throw ConfigurationError.badSignature }

        guard let json = try? JSONSerialization.jsonObject(with: payload) as? [String: Any],
              let app = json["appId"] as? String,
              let version = json["version"] as? Int,
              let expires = json["expiresAt"] as? String,
              let domains = json["domains"] as? [String] else {
            throw ConfigurationError.badEnvelope
        }
        guard app == appID else { throw ConfigurationError.wrongApp }
        guard version > 0, version >= minVersion else { throw ConfigurationError.rollback }
        guard let expiry = ISO8601DateFormatter().date(from: expires), expiry > now else { throw ConfigurationError.expired }
        guard (1...30).contains(domains.count) else { throw ConfigurationError.badDomains }
        var seen = Set<String>()
        let cleaned = try domains.map { value -> String in
            guard value.utf8.count <= 2048, isHTTPSOrigin(value) else { throw ConfigurationError.badDomains }
            let trimmed = value.hasSuffix("/") ? String(value.dropLast()) : value
            guard seen.insert(trimmed).inserted else { throw ConfigurationError.badDomains }
            return trimmed
        }
        return VerifiedConfiguration(version: version, domains: cleaned)
    }

    static func isHTTPSOrigin(_ value: String) -> Bool {
        guard let url = URL(string: value), url.scheme == "https", url.host != nil,
              url.user == nil, url.password == nil, url.query == nil, url.fragment == nil else {
            return false
        }
        return url.path.isEmpty || url.path == "/"
    }
}
