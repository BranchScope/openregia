import AVFoundation
import MediaPlayer
import Network

/// Plays the station: with the phone locked, from the headphones, from the lock screen and in the car.
final class Radio: NSObject {
    static let shared = Radio()

    private enum State: String {
        case off, waiting, playing, pause
    }

    /// What plays: the live stream, or a file.
    private struct Piece {
        var url = "", title = "", artist = "", art = ""
        var live = true
        /// The number that the page gave it. Zero: nobody asked from the page.
        var id: Int64 = 0
        /// Seconds heard before the line dropped, for what begins at a moment of the past.
        var before = 0.0
    }

    /// Who wants to know how it goes, and the last thing said.
    var ear: (([String: Any]) -> Void)?
    private(set) var last: [String: Any]?

    private let station = Station.mine
    private let player = AVPlayer()
    private var watching: [NSKeyValueObservation] = []
    private var item: NSKeyValueObservation?
    private var state = State.off
    private var piece = Piece()
    /// The address of the server that steps in, if there is one.
    private var standby = ""
    private var tries = 0
    private var seen = 0.0, seenAt = Date()
    private var volume: Float = 1
    /// A call took the sound for a moment.
    private var held = false
    private var again: Timer?, look: Timer?, asking: Timer?, sleep: Timer?
    private var shown = ""
    private let net = NWPathMonitor()

    func begin() {
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .default, policy: .longFormAudio)
        player.automaticallyWaitsToMinimizeStalling = true
        watching.append(player.observe(\.timeControlStatus) { [weak self] p, _ in DispatchQueue.main.async { self?.changed(p.timeControlStatus) } })
        let n = NotificationCenter.default
        n.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { [weak self] in self?.interrupted($0) }
        n.addObserver(forName: AVAudioSession.routeChangeNotification, object: nil, queue: .main) { [weak self] in
            let why = $0.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt
            if why == AVAudioSession.RouteChangeReason.oldDeviceUnavailable.rawValue { self?.pause() }
        }
        n.addObserver(forName: AVPlayerItem.didPlayToEndTimeNotification, object: nil, queue: .main) { [weak self] in self?.ended($0) }
        n.addObserver(forName: AVPlayerItem.failedToPlayToEndTimeNotification, object: nil, queue: .main) { [weak self] in
            if let self, $0.object as? AVPlayerItem === player.currentItem { fell() }
        }
        net.pathUpdateHandler = { [weak self] p in
            guard p.status == .satisfied else { return }
            DispatchQueue.main.async { if let self, self.tries > 0, self.state == .waiting { self.open() } }
        }
        net.start(queue: .global())
        let c = MPRemoteCommandCenter.shared()
        let on = { (c: MPRemoteCommand, f: @escaping () -> Void) in _ = c.addTarget { _ in f(); return .success } }
        on(c.playCommand) { [weak self] in self?.go() }
        on(c.pauseCommand) { [weak self] in self?.pause() }
        on(c.stopCommand) { [weak self] in self?.stop() }
        on(c.togglePlayPauseCommand) { [weak self] in
            guard let self else { return }
            state == .playing || state == .waiting ? pause() : go()
        }
        c.changePlaybackPositionCommand.addTarget { [weak self] e in
            guard let self, !piece.live, let e = e as? MPChangePlaybackPositionCommandEvent else { return .commandFailed }
            seek(e.positionTime)
            return .success
        }
        for x in [c.nextTrackCommand, c.previousTrackCommand, c.skipForwardCommand, c.skipBackwardCommand] { x.isEnabled = false }
    }

    /// Does what the page asks.
    func obey(_ o: [String: Any]) {
        let text = { (k: String) in o[k] as? String ?? "" }
        switch text("do") {
        case "play":
            var p = Piece()
            p.url = station.whole(text("url"))
            p.live = o["live"] as? Bool ?? true
            p.id = (o["id"] as? NSNumber)?.int64Value ?? 0
            (p.title, p.artist, p.art) = (text("title"), text("artist"), text("art"))
            standby = text("standby")
            play(p)
        case "pause": pause()
        case "resume": go()
        case "stop": stop()
        case "seek": seek((o["at"] as? NSNumber)?.doubleValue ?? 0)
        case "volume":
            volume = (o["volume"] as? NSNumber)?.floatValue ?? 1
            player.volume = volume
        case "sleep":
            sleep?.invalidate()
            guard let at = o["at"] as? NSNumber else { return }
            sleep = Timer.scheduledTimer(withTimeInterval: max(0, at.doubleValue / 1000 - Date().timeIntervalSince1970), repeats: false) { [weak self] _ in self?.fade() }
        default: break // the page is newer than the app
        }
    }

    // MARK: playing

    private func play(_ p: Piece) {
        piece = p
        tries = 0
        held = false
        shown = ""
        try? AVAudioSession.sharedInstance().setActive(true)
        title(p.title.isEmpty ? station.name : p.title, p.artist.isEmpty ? station.name : p.artist, p.art)
        tell(.waiting)
        open()
        look?.invalidate()
        look = Timer.scheduledTimer(withTimeInterval: p.live ? 3 : 1, repeats: true) { [weak self] _ in self?.watch() }
        asking?.invalidate()
        guard p.live else { return }
        ask()
        asking = Timer.scheduledTimer(withTimeInterval: 15, repeats: true) { [weak self] _ in self?.ask() }
    }

    /// Plays what is on air, asking the server where it is: nobody opened the page yet.
    func live() {
        if piece.live, !piece.url.isEmpty {
            var p = Piece()
            p.url = piece.url
            return play(p)
        }
        tell(.waiting)
        Task { @MainActor in
            while state == .waiting {
                if let now = try? await station.now() {
                    var p = Piece()
                    let mounts = now["mounts"] as? [[String: Any]] ?? []
                    let good = mounts.filter { ["mp3", "aac"].contains($0["format"] as? String) }
                    let one = good.first { $0["is_default"] as? Bool == true } ?? good.first
                    p.url = station.whole((now["hls_url"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? one?["url"] as? String ?? now["listen_url"] as? String ?? "")
                    return play(p)
                }
                try? await Task.sleep(nanoseconds: 5_000_000_000)
            }
        }
    }

    private func go() {
        switch state {
        case .pause:
            try? AVAudioSession.sharedInstance().setActive(true)
            player.play()
        case .off: live()
        default: break
        }
    }

    private func open() {
        again?.invalidate()
        guard let u = URL(string: address()) else { return stop() }
        let x = AVPlayerItem(url: u)
        if piece.live { x.preferredForwardBufferDuration = 4 }
        item = x.observe(\.status) { [weak self] x, _ in
            DispatchQueue.main.async { if let self, x.status == .failed, x === self.player.currentItem { self.fell() } }
        }
        (seen, seenAt) = (-1, Date())
        player.replaceCurrentItem(with: x)
        player.volume = volume
        player.play()
    }

    /// After three attempts in a row it tries the two servers in turn.
    private func address() -> String {
        guard piece.live, !standby.isEmpty, tries >= 3, tries % 2 == 1, let u = URLComponents(string: piece.url) else { return piece.url }
        return standby + u.percentEncodedPath + (u.percentEncodedQuery.map { "?" + $0 } ?? "")
    }

    /// The line dropped: again, waiting a little longer every time.
    private func fell() {
        guard state != .off else { return }
        if seen > 0, let r = piece.url.range(of: #"(?<=\bfrom=)\d+"#, options: .regularExpression), let from = Int64(piece.url[r]) { // it goes on from here
            piece.url.replaceSubrange(r, with: String(from + Int64(seen * 1000)))
            piece.before += seen
            seen = -1
        }
        player.replaceCurrentItem(with: nil)
        tell(.waiting)
        let wait = min(15, 0.8 * pow(2, Double(tries))) * Double.random(in: 0.75...1.25)
        tries += 1
        again?.invalidate()
        again = Timer.scheduledTimer(withTimeInterval: wait, repeats: false) { [weak self] _ in self?.open() }
    }

    private func changed(_ s: AVPlayer.TimeControlStatus) {
        guard state != .off, player.currentItem != nil else { return }
        switch s {
        case .playing: tell(.playing)
        case .waitingToPlayAtSpecifiedRate: tell(.waiting)
        default: if state == .playing, !held { piece.live ? stop() : tell(.pause) }
        }
    }

    /// Every now and then: connected but silent means starting again.
    private func watch() {
        guard state == .playing || state == .waiting, player.currentItem != nil else { return }
        let at = player.currentTime().seconds
        if at.isFinite, at != seen, state == .playing {
            (seen, seenAt) = (at, Date())
            tries = 0
            say("time")
        } else if Date().timeIntervalSince(seenAt) > 15 {
            fell()
        }
    }

    private func pause() {
        if piece.live { return stop() }
        player.pause()
        if state != .off { tell(.pause) }
    }

    private func seek(_ at: Double) {
        guard !piece.live else { return }
        player.seek(to: CMTime(seconds: at, preferredTimescale: 600)) { [weak self] _ in DispatchQueue.main.async { self?.place() } }
    }

    private func stop() {
        held = false
        [again, look, asking, sleep].forEach { $0?.invalidate() }
        player.replaceCurrentItem(with: nil)
        tell(.off)
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    private func ended(_ n: Notification) {
        guard n.object as? AVPlayerItem === player.currentItem else { return }
        if piece.live { return fell() }
        say("ended")
        stop()
    }

    /// Lowers the sound over five seconds, then stops.
    private func fade() {
        for i in 1...20 { DispatchQueue.main.asyncAfter(deadline: .now() + Double(i) / 4) { [self] in player.volume = volume * Float(20 - i) / 20 } }
        DispatchQueue.main.asyncAfter(deadline: .now() + 5.25) { [self] in stop() }
    }

    private func interrupted(_ n: Notification) {
        guard let k = n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt else { return }
        if k == AVAudioSession.InterruptionType.began.rawValue {
            guard state == .playing || state == .waiting else { return }
            held = true
            if piece.live { player.replaceCurrentItem(with: nil) }
            tell(piece.live ? .waiting : .pause)
        } else if held {
            held = false
            let back = AVAudioSession.InterruptionOptions(rawValue: n.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt ?? 0).contains(.shouldResume)
            guard back else { return piece.live ? stop() : () }
            try? AVAudioSession.sharedInstance().setActive(true)
            piece.live ? open() : player.play()
        }
    }

    // MARK: telling

    private func tell(_ s: State) {
        guard s != state else { return }
        state = s
        place()
        say(s.rawValue)
    }

    private func say(_ what: String) {
        var o: [String: Any] = ["event": what, "id": piece.id, "live": piece.live, "url": piece.url]
        if state == .playing || state == .pause {
            let at = player.currentTime().seconds, length = player.currentItem?.duration.seconds ?? 0
            if at.isFinite { o["at"] = piece.before + at }
            if !piece.live, length.isFinite { o["length"] = length }
        }
        if !piece.live { o.merge(["title": piece.title, "artist": piece.artist, "art": piece.art]) { $1 } }
        if what != "time", what != "ended" { last = o }
        ear?(o)
    }

    /// While it plays: the track on air, every quarter of a minute.
    private func ask() {
        Task { @MainActor in
            guard let now = try? await station.now(), state != .off, piece.live else { return }
            let t = now["now"] as? [String: Any] ?? [:], dj = now["live"] as? [String: Any] ?? [:]
            var by = t["artist"] as? String ?? ""
            if by.isEmpty, dj["active"] as? Bool == true { by = dj["streamer"] as? String ?? "" }
            let name = t["title"] as? String ?? ""
            title(name.isEmpty ? station.name : name, by.isEmpty ? station.name : by, t["art"] as? String ?? "")
        }
    }

    private func title(_ title: String, _ artist: String, _ cover: String) {
        let all = [title, artist, cover].joined(separator: "\n")
        guard all != shown else { return }
        shown = all
        var i: [String: Any] = [
            MPMediaItemPropertyTitle: title, MPMediaItemPropertyArtist: artist, MPMediaItemPropertyAlbumTitle: station.name, MPNowPlayingInfoPropertyIsLiveStream: piece.live,
        ]
        i[MPMediaItemPropertyArtwork] = MPNowPlayingInfoCenter.default().nowPlayingInfo?[MPMediaItemPropertyArtwork]
        MPNowPlayingInfoCenter.default().nowPlayingInfo = i
        place()
        Task { @MainActor in
            guard let p = await station.picture(cover), all == shown else { return }
            MPNowPlayingInfoCenter.default().nowPlayingInfo?[MPMediaItemPropertyArtwork] = MPMediaItemArtwork(boundsSize: p.size) { _ in p }
        }
    }

    /// Where it is, for the lock screen.
    private func place() {
        let c = MPNowPlayingInfoCenter.default()
        c.nowPlayingInfo?[MPNowPlayingInfoPropertyPlaybackRate] = state == .playing ? 1.0 : 0.0
        if !piece.live, let x = player.currentItem {
            let length = x.duration.seconds
            if length.isFinite { c.nowPlayingInfo?[MPMediaItemPropertyPlaybackDuration] = length }
            c.nowPlayingInfo?[MPNowPlayingInfoPropertyElapsedPlaybackTime] = player.currentTime().seconds
        }
        c.playbackState = state == .playing ? .playing : state == .waiting ? .playing : state == .pause ? .paused : .stopped
        MPRemoteCommandCenter.shared().changePlaybackPositionCommand.isEnabled = !piece.live
    }

    /// Plays an episode chosen in the car.
    func episode(_ x: [String: Any], of podcast: String) {
        var p = Piece()
        p.live = false
        p.url = station.whole(x["audio"] as? String ?? "")
        (p.title, p.artist, p.art) = (x["title"] as? String ?? "", podcast, x["art"] as? String ?? "")
        play(p)
    }
}
