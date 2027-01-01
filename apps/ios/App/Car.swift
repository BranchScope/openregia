import CarPlay

/// The screen of the car. Apple shows it only after it has given the app its permission for CarPlay: see README.md.
final class Car: UIResponder, CPTemplateApplicationSceneDelegate {
    private let station = Station.mine
    private var screen: CPInterfaceController?

    func templateApplicationScene(_ scene: CPTemplateApplicationScene, didConnect c: CPInterfaceController) {
        screen = c
        let live = CPListItem(text: station.name, detailText: station.text("on_air_now"), image: UIImage(named: "AppIcon"))
        live.handler = { [weak self] _, done in
            Radio.shared.live()
            self?.playing()
            done()
        }
        let first = CPListSection(items: [live])
        let list = CPListTemplate(title: station.name, sections: [first])
        c.setRootTemplate(list, animated: false, completion: nil)
        Task { @MainActor in
            let l = (try? await station.ask("/podcasts")) as? [[String: Any]] ?? []
            guard !l.isEmpty else { return }
            list.updateSections([first, CPListSection(items: l.map(podcast), header: station.text("podcasts"), sectionIndexTitle: nil)])
        }
    }

    func templateApplicationScene(_ scene: CPTemplateApplicationScene, didDisconnectInterfaceController c: CPInterfaceController) { screen = nil }

    private func playing() {
        guard let screen, screen.topTemplate !== CPNowPlayingTemplate.shared else { return }
        screen.pushTemplate(CPNowPlayingTemplate.shared, animated: true, completion: nil)
    }

    private func podcast(_ p: [String: Any]) -> CPListItem {
        let name = p["title"] as? String ?? ""
        let row = CPListItem(text: name, detailText: p["author"] as? String)
        row.accessoryType = .disclosureIndicator
        row.handler = { [weak self] _, done in
            Task { @MainActor in
                defer { done() }
                guard let self, let id = p["id"] as? Int, let o = (try? await self.station.ask("/podcasts/\(id)")) as? [String: Any] else { return }
                let l = (o["episodes"] as? [[String: Any]] ?? []).prefix(CPListTemplate.maximumItemCount)
                let items = l.map { x in
                    let row = CPListItem(text: x["title"] as? String, detailText: nil)
                    row.handler = { [weak self] _, done in
                        Radio.shared.episode(x, of: name)
                        self?.playing()
                        done()
                    }
                    return row
                }
                self.screen?.pushTemplate(CPListTemplate(title: name, sections: [CPListSection(items: items)]), animated: true, completion: nil)
            }
        }
        return row
    }
}
