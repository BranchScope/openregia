import UIKit
import WebKit

/// The page of the station, full screen. What it plays is played by `Radio`, which goes on when the phone is locked.
final class Page: UIViewController, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    private let station = Station.mine
    private var web: WKWebView!
    private var lost: UIStackView!

    override func viewDidLoad() {
        super.viewDidLoad()
        let c = WKWebViewConfiguration()
        c.allowsInlineMediaPlayback = true
        c.mediaTypesRequiringUserActionForPlayback = []
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
        let bought = Bundle.main.appStoreReceiptURL?.lastPathComponent == "receipt"
        c.applicationNameForUserAgent = "Version/18.0 Mobile/15E148 Safari/604.1 OpenRegiaApp/\(version)\(bought ? " store" : "")"
        c.userContentController.add(self, contentWorld: .page, name: "openregia")
        web = WKWebView(frame: .zero, configuration: c)
        web.navigationDelegate = self
        web.uiDelegate = self
        web.allowsBackForwardNavigationGestures = true
        web.isOpaque = false
        web.backgroundColor = .clear
        web.scrollView.contentInsetAdjustmentBehavior = .never
        lost = noConnection()
        for v in [web!, lost!] {
            v.translatesAutoresizingMaskIntoConstraints = false
            view.addSubview(v)
        }
        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            web.topAnchor.constraint(equalTo: safe.topAnchor), web.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            web.leadingAnchor.constraint(equalTo: safe.leadingAnchor), web.trailingAnchor.constraint(equalTo: safe.trailingAnchor),
            lost.centerYAnchor.constraint(equalTo: safe.centerYAnchor), lost.leadingAnchor.constraint(equalTo: safe.leadingAnchor, constant: 24),
            lost.trailingAnchor.constraint(equalTo: safe.trailingAnchor, constant: -24),
        ])
        paint(station.color)
        Radio.shared.ear = { [weak self] in self?.hear($0) }
        web.load(URLRequest(url: station.page))
    }

    override var preferredStatusBarStyle: UIStatusBarStyle { view.backgroundColor?.isLight == true ? .darkContent : .lightContent }

    private func paint(_ color: UIColor) {
        view.backgroundColor = color
        setNeedsStatusBarAppearanceUpdate()
    }

    private func noConnection() -> UIStackView {
        let text = UILabel()
        text.text = station.text("the_station_does_not_answer_check_the_connection")
        text.numberOfLines = 0
        text.textAlignment = .center
        text.font = .preferredFont(forTextStyle: .title3)
        let button = UIButton(configuration: .filled(), primaryAction: UIAction(title: station.text("try_again")) { [weak self] _ in
            guard let self else { return }
            web.load(URLRequest(url: station.page))
        })
        let s = UIStackView(arrangedSubviews: [text, button])
        s.axis = .vertical
        s.alignment = .center
        s.spacing = 20
        s.isHidden = true
        return s
    }

    private func show(lost no: Bool) {
        lost.isHidden = !no
        web.isHidden = no
        (lost.arrangedSubviews.first as? UILabel)?.textColor = view.backgroundColor?.isLight == true ? .black : .white
    }

    // MARK: the page and the player

    /// Tells the page how the player is doing.
    private func hear(_ o: [String: Any]) {
        guard let b = try? JSONSerialization.data(withJSONObject: o), let s = String(data: b, encoding: .utf8) else { return }
        web.evaluateJavaScript("window.openregia && window.openregia(\(s))")
    }

    func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) {
        guard m.frameInfo.isMainFrame, mine(m.frameInfo.request.url), let o = m.body as? [String: Any] else { return }
        if o["do"] as? String == "color" {
            if let c = UIColor(hex: o["color"] as? String ?? "") { paint(c) }
        } else {
            Radio.shared.obey(o)
        }
    }

    private func mine(_ u: URL?) -> Bool {
        let a = station.page
        return u?.host == a.host && u?.port == a.port
    }

    // MARK: where the page goes

    func webView(_ v: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let u = a.request.url, a.targetFrame?.isMainFrame != false, !mine(u), u.scheme != "about" else { return decisionHandler(a.shouldPerformDownload ? .cancel : .allow) }
        UIApplication.shared.open(u)
        decisionHandler(.cancel)
    }

    func webView(_ v: WKWebView, createWebViewWith c: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = a.request.url { mine(u) ? _ = v.load(a.request) : UIApplication.shared.open(u) }
        return nil
    }

    func webView(_ v: WKWebView, didFinish n: WKNavigation!) {
        show(lost: false)
        if let o = Radio.shared.last { hear(o) }
    }

    func webView(_ v: WKWebView, didFailProvisionalNavigation n: WKNavigation!, withError e: Error) {
        if (e as NSError).code != NSURLErrorCancelled { show(lost: true) }
    }

    func webViewWebContentProcessDidTerminate(_ v: WKWebView) { v.reload() }

    func webView(_ v: WKWebView, requestMediaCapturePermissionFor o: WKSecurityOrigin, initiatedByFrame f: WKFrameInfo, type: WKMediaCaptureType, decisionHandler: @escaping (WKPermissionDecision) -> Void) {
        decisionHandler(type == .microphone && o.host == station.page.host ? .grant : .deny) // the phone still asks the person
    }

    func webView(_ v: WKWebView, runJavaScriptAlertPanelWithMessage s: String, initiatedByFrame f: WKFrameInfo, completionHandler: @escaping () -> Void) {
        let a = UIAlertController(title: nil, message: s, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "OK", style: .default) { _ in completionHandler() })
        present(a, animated: true)
    }
}
