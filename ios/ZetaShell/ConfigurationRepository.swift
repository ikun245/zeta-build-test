import Foundation

/// Resolves the domain from the fixed distribution endpoint and caches the last good answer.
final class ConfigurationRepository {
    private let defaults = UserDefaults.standard
    private let session: URLSession

    init() {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 5
        config.timeoutIntervalForResource = 5
        session = URLSession(configuration: config)
    }

    struct Resolved {
        let domains: [String]
        let version: Int
    }

    // 自签包的 Bundle ID 由用户证书决定，配置按构建时写入的 ZetaAppId 查询。
    private var appID: String {
        Bundle.main.object(forInfoDictionaryKey: "ZetaAppId") as? String ?? Bundle.main.bundleIdentifier ?? ""
    }
    private var baseURL: String { Bundle.main.object(forInfoDictionaryKey: "ZetaConfigURL") as? String ?? "" }
    private var publicKey: Data {
        let text = Bundle.main.object(forInfoDictionaryKey: "ZetaPublicKey") as? String ?? ""
        return Data(base64Encoded: text) ?? Data()
    }

    func cached() -> Resolved? {
        guard let envelope = defaults.string(forKey: "envelope") else { return nil }
        let version = defaults.integer(forKey: "version")
        guard let config = try? SignedConfiguration.verify(envelope, publicKey: publicKey, appID: appID, minVersion: version, now: Date()) else {
            return nil
        }
        return Resolved(domains: config.domains, version: config.version)
    }

    func refresh(minVersion: Int, completion: @escaping (Resolved?) -> Void) {
        guard !baseURL.isEmpty, publicKey.count == 32,
              let url = URL(string: baseURL.trimmingCharacters(in: CharacterSet(charactersIn: "/")) + "/api/v1/apps/" + appID + "/config") else {
            completion(nil)
            return
        }
        var request = URLRequest(url: url)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        session.dataTask(with: request) { [weak self] data, response, _ in
            guard let self, let data,
                  (response as? HTTPURLResponse)?.statusCode == 200,
                  let envelope = String(data: data, encoding: .utf8),
                  let config = try? SignedConfiguration.verify(envelope, publicKey: self.publicKey, appID: self.appID, minVersion: minVersion, now: Date()) else {
                completion(nil)
                return
            }
            self.defaults.set(envelope, forKey: "envelope")
            self.defaults.set(config.version, forKey: "version")
            completion(Resolved(domains: config.domains, version: config.version))
        }.resume()
    }
}
