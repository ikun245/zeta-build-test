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
        if let value = Bundle.main.object(forInfoDictionaryKey: "ZetaWebURL") as? String,
           let url = URL(string: value), url.scheme == "https", url.host != nil {
            view.load(URLRequest(url: url))
        } else {
            context.coordinator.showError(in: view)
        }
        return view
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    final class Coordinator: NSObject, WKNavigationDelegate {
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            if (error as NSError).code != NSURLErrorCancelled {
                showError(in: webView)
            }
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            if (error as NSError).code != NSURLErrorCancelled {
                showError(in: webView)
            }
        }

        func showError(in webView: WKWebView) {
            webView.loadHTMLString("<p>Unable to load the website. Check the connection and restart the app.</p>", baseURL: nil)
        }
    }
}
