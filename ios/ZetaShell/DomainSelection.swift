import Foundation

enum DomainSelection {
    /// Picks the first domain that is not the current one, so a switch always moves.
    static func next(_ domains: [String], current: String?) -> String? {
        domains.first { $0 != current } ?? domains.first
    }

    /// Carries the current path and query over to the new origin; POST bodies cannot be replayed.
    static func withPath(_ origin: String, current: URL?) -> String {
        guard let current, current.scheme == "https", current.host != nil else { return origin }
        let path = current.path
        guard !path.isEmpty, path != "/" else { return origin }
        let query = current.query.map { "?\($0)" } ?? ""
        return origin + path + query
    }

    static func origin(of url: URL?) -> String? {
        guard let url, let scheme = url.scheme, let host = url.host else { return nil }
        let port = url.port.map { ":\($0)" } ?? ""
        return "\(scheme)://\(host)\(port)"
    }
}
