import UIKit

/// The station this app belongs to. OpenRegia writes it in station.json.
struct Station {
    static let mine = Station()
    let address, id, name: String
    let color: UIColor
    private let texts: [String: String]

    private init() {
        let file = Bundle.main.url(forResource: "station", withExtension: "json")!
        let o = (try? JSONSerialization.jsonObject(with: Data(contentsOf: file))) as? [String: Any] ?? [:]
        address = o["address"] as? String ?? ""
        id = o["station"] as? String ?? ""
        name = o["name"] as? String ?? ""
        color = UIColor(hex: o["color"] as? String ?? "") ?? .black
        let all = o["texts"] as? [String: [String: String]] ?? [:]
        let mine = Locale.preferredLanguages.lazy.compactMap { all[String($0.prefix(2))] }.first
        texts = mine ?? all["en"] ?? [:]
    }

    func text(_ id: String) -> String { texts[id] ?? "" }

    var page: URL { URL(string: address + "/" + id)! }

    /// An address as the server writes it, whole.
    func whole(_ url: String) -> String { url.hasPrefix("/") ? address + url : url }

    func ask(_ path: String) async throws -> Any {
        var r = URLRequest(url: URL(string: address + "/api/public/" + id + path)!, timeoutInterval: 15)
        r.cachePolicy = .reloadIgnoringLocalCacheData
        return try JSONSerialization.jsonObject(with: try await URLSession.shared.data(for: r).0)
    }

    /// What is on air, and where to listen to it.
    func now() async throws -> [String: Any] { try await ask("/nowplaying") as? [String: Any] ?? [:] }

    func picture(_ url: String) async -> UIImage? {
        guard !url.isEmpty, let u = URL(string: whole(url)), let (b, _) = try? await URLSession.shared.data(from: u) else { return nil }
        return UIImage(data: b)
    }
}

extension UIColor {
    convenience init?(hex: String) {
        guard hex.count == 7, let n = UInt32(hex.dropFirst(), radix: 16) else { return nil }
        self.init(red: CGFloat(n >> 16 & 255) / 255, green: CGFloat(n >> 8 & 255) / 255, blue: CGFloat(n & 255) / 255, alpha: 1)
    }

    var isLight: Bool {
        var (r, g, b): (CGFloat, CGFloat, CGFloat) = (0, 0, 0)
        getRed(&r, green: &g, blue: &b, alpha: nil)
        return r * 0.299 + g * 0.587 + b * 0.114 > 0.55
    }
}
