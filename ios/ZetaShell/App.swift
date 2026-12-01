import SwiftUI
import WebKit

@main
struct ZetaShellApp: App {
    var body: some Scene {
        WindowGroup {
            WebContent()
                .ignoresSafeArea(edges: .bottom)
        }
    }
}

struct WebContent: UIViewRepresentable {
    func makeUIView(context: Context) -> WKWebView {
        let view = WKWebView()
        view.navigationDelegate = context.coordinator
        context.coordinator.start(in: view)
        return view
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    final class Coordinator: NSObject, WKNavigationDelegate {
        private let repository = ConfigurationRepository()
        private var domains: [String] = []
        private var version = 0
        private var currentOrigin: String?
        private var failures = 0
        private var loaded = false

        func start(in webView: WKWebView) {
            if let cached = repository.cached() {
                apply(cached.domains, cached.version)
                load(domains[0], in: webView)
            }
            repository.refresh(minVersion: version) { [weak self, weak webView] fresh in
                guard let self, let webView else { return }
                DispatchQueue.main.async {
                    guard let fresh else {
                        if !self.loaded { self.loadFallback(in: webView) }
                        return
                    }
                    let changed = fresh.version > self.version
                    self.apply(fresh.domains, fresh.version)
                    if !self.loaded {
                        self.load(self.domains[0], in: webView)
                    } else if changed, self.domains[0] != self.currentOrigin {
                        self.load(DomainSelection.withPath(self.domains[0], current: webView.url), in: webView)
                    }
                }
            }
        }

        private func apply(_ list: [String], _ newVersion: Int) {
            domains = list
            version = newVersion
        }

        private func loadFallback(in webView: WKWebView) {
            guard let value = Bundle.main.object(forInfoDictionaryKey: "ZetaWebURL") as? String,
                  let url = URL(string: value), url.scheme == "https", url.host != nil else {
                showError(in: webView)
                return
            }
            load(value, in: webView)
        }

        private func load(_ value: String, in webView: WKWebView) {
            guard let url = URL(string: value) else { return }
            loaded = true
            failures = 0
            webView.load(URLRequest(url: url))
        }

        private func retryNext(in webView: WKWebView) {
            guard let next = DomainSelection.next(domains, current: currentOrigin), failures < domains.count else {
                showError(in: webView)
                return
            }
            failures += 1
            load(DomainSelection.withPath(next, current: webView.url), in: webView)
        }

        private func showError(in webView: WKWebView) {
            webView.loadHTMLString(
                "<meta name=viewport content='width=device-width,initial-scale=1'><p style='font:16px sans-serif;padding:24px'>无法加载网站，请检查网络后重新打开应用。</p>",
                baseURL: nil
            )
        }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            currentOrigin = DomainSelection.origin(of: webView.url)
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            if (error as NSError).code != NSURLErrorCancelled { retryNext(in: webView) }
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            if (error as NSError).code != NSURLErrorCancelled { retryNext(in: webView) }
        }
    }
}
