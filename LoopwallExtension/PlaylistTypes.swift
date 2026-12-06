import Foundation

/// JSON v1. All durations and positions are seconds; dates are Unix seconds.
struct MediaEntry: Codable, Equatable, Sendable {
    let id: String
    var name: String
    let filename: String
    let width: Int
    let height: Int
    let durationSeconds: Double
    let frameRate: Double
    let addedAtUnix: Double
}
struct PlaylistSpec: Codable, Equatable, Sendable {
    var videoIDs: [String] = []
    var advanceMode = "end"
    var intervalSeconds = 60
    var keepAwakeWhenLockedOnAC = true
    /// Pause on battery, in Low Power Mode or under serious thermal pressure. Optional
    /// like `pins`; absent means off.
    var powerSaving: Bool?
    /// Display UUID → the one video it plays instead of the playlist. Optional,
    /// so configurations written before it decode unchanged.
    var pins: [String: String]?

    func orderedItems(_ resolve: (String) -> MediaEntry?) -> [MediaEntry] {
        videoIDs.compactMap(resolve)
    }

    /// What display `key` plays: its pinned video while that one is usable,
    /// else the playlist, which it falls back to rather than going dark.
    func items(for key: String, playlist: PlayablePlaylist, resolve: (String) -> MediaEntry?) -> PlayablePlaylist {
        if let id = pins?[key], let pinned = resolve(id) {
            return PlayablePlaylist([pinned])
        }
        return playlist
    }
}

/// Ordered, validated media for a playlist or one display's pin. Build the
/// positions and total duration once so the presentation tick can reuse them.
struct PlayablePlaylist {
    let entries: [MediaEntry]
    let totalDuration: Double
    private let positions: [String: Int]

    init(_ entries: [MediaEntry] = []) {
        self.entries = entries
        var positions = [String: Int](minimumCapacity: entries.count)
        var duration = 0.0
        for (index, entry) in entries.enumerated() {
            positions[entry.id] = index
            duration += entry.durationSeconds
        }
        self.positions = positions
        totalDuration = duration
    }

    var isEmpty: Bool {
        entries.isEmpty
    }

    func position(of id: String) -> Int? {
        positions[id]
    }
    func entry(for id: String) -> MediaEntry? {
        positions[id].map { entries[$0] }
    }
}

struct LibraryConfig: Codable, Equatable, Sendable {
    var schemaVersion = 1
    var revision: Int64 = 0
    var media: [MediaEntry] = []
    var playlist = PlaylistSpec()

    func validated() throws -> Self {
        let mediaIDs = Set(media.map(\.id))
        guard schemaVersion == 1, ["end", "duration"].contains(playlist.advanceMode),
              playlist.intervalSeconds > 0,
              Set(media.map(\.id)).count == media.count,
              Set(playlist.videoIDs).count == playlist.videoIDs.count,
              Set(playlist.videoIDs).isSubset(of: Set(media.map(\.id))),
              (playlist.pins ?? [:]).allSatisfy({ !$0.key.isEmpty && mediaIDs.contains($0.value) }),
              media.allSatisfy({ UUID(uuidString: $0.id) != nil &&
                      !$0.filename.isEmpty && $0.filename != "." && $0.filename != ".." &&
                      !$0.filename.contains("/") && !$0.filename.contains("\\") &&
                      $0.durationSeconds.isFinite && $0.durationSeconds > 0 &&
                      $0.frameRate.isFinite && $0.frameRate > 0 && $0.width > 0 && $0.height > 0 })
        else { throw CocoaError(.fileReadCorruptFile) }
        return self
    }
}
struct DisplayProgress: Codable, Equatable, Sendable {
    var displayKey: String
    var videoID: String
    var positionSeconds: Double = 0
    var itemElapsedSeconds: Double = 0
    /// When this display was last presenting (Unix seconds). Optional, so files written
    /// before it decode unchanged; see `SessionPruning`.
    var lastSeenUnix: Double?
}

/// runtime.json keeps one session per display UUID, so it grows with every monitor ever
/// connected. A session whose display has not been active for `retention` is dropped.
enum SessionPruning {
    static let retention: TimeInterval = 30 * 24 * 3_600

    /// Stamp the active sessions, start the clock on sessions that have no stamp yet,
    /// and remove those not seen within `retention`.
    static func prune(_ sessions: inout [String: DisplayProgress], active: Set<String>, now: Double) {
        for key in Array(sessions.keys) {
            guard var progress = sessions[key] else { continue }
            if active.contains(key) || progress.lastSeenUnix == nil {
                progress.lastSeenUnix = now
                sessions[key] = progress
            } else if let seen = progress.lastSeenUnix, now - seen > retention {
                sessions[key] = nil
            }
        }
    }
}
struct RuntimeState: Codable, Sendable {
    var schemaVersion = 1
    var appliedRevision: Int64 = 0
    var ruleSignature: String?
    var updatedAtUnix: Double = 0
    var displays: [DisplayProgress] = []
    var activeDisplayKeys: [String] = []
    var openVideoIDs: [String] = []
    var keepAwakeActive = false
    /// Playback is held by the power-saving setting. Absent means not.
    var powerSavingActive: Bool?
    var displaysAsleep: Bool?
    var screenLocked: Bool?
    var errors: [String] = []
    var errorDetails: [RuntimeError]?
}

/// Each detail corresponds to the same position in RuntimeState.errors.
struct RuntimeError: Codable, Equatable, Sendable {
    enum Kind: String, Codable, Sendable {
        case decodeFailed
        case noPlayableVideos
        case unverifiedCallers
    }

    var kind: Kind
    var name: String?
    var detail: String?
    var count: Int?
}

/// Pure timeline driven ONLY by deltas from a renderer's presentation timebase.
/// Decoder EOF is intentionally absent: it can precede display by many frames.
enum PlaylistTimeline {
    static func cycleDuration(_ items: PlayablePlaylist, _ rule: PlaylistSpec) -> Double {
        rule.advanceMode == "duration" ? Double(rule.intervalSeconds) * Double(items.entries.count) : items.totalDuration
    }

    static func initial(key: String, index: Int, displayCount: Int, items: PlayablePlaylist, rule: PlaylistSpec) -> DisplayProgress? {
        guard let first = items.entries.first else { return nil }
        var progress = DisplayProgress(displayKey: key, videoID: first.id)
        advance(&progress, seconds: cycleDuration(items, rule) * Double(index) / Double(max(1, displayCount)), items: items, rule: rule)
        return progress
    }

    @discardableResult
    static func advance(_ progress: inout DisplayProgress, seconds: Double, items: PlayablePlaylist, rule: PlaylistSpec) -> Bool {
        guard !items.isEmpty, seconds.isFinite, seconds >= 0 else { return false }
        var crossedBoundary = false
        let entries = items.entries
        var index = items.position(of: progress.videoID) ?? 0
        if entries[index].id != progress.videoID {
            progress.videoID = entries[index].id; progress.positionSeconds = 0; progress.itemElapsedSeconds = 0
        }
        var delta = seconds
        // A complete cycle lands on the same position, avoiding an unbounded loop.
        let cycle = cycleDuration(items, rule)
        if delta > cycle, cycle > 0 {
            delta.formTruncatingRemainder(dividingBy: cycle); crossedBoundary = true
        }
        while true {
            let item = entries[index]
            progress.positionSeconds = max(0, progress.positionSeconds).truncatingRemainder(dividingBy: item.durationSeconds)
            let remaining = rule.advanceMode == "duration"
                ? max(0, Double(rule.intervalSeconds) - progress.itemElapsedSeconds)
                : item.durationSeconds - progress.positionSeconds
            if delta + 0.000001 < remaining {
                progress.positionSeconds = (progress.positionSeconds + delta).truncatingRemainder(dividingBy: item.durationSeconds)
                progress.itemElapsedSeconds += delta
                break
            }
            crossedBoundary = true
            delta = max(0, delta - remaining)
            index = (index + 1) % entries.count
            progress.videoID = entries[index].id; progress.positionSeconds = 0; progress.itemElapsedSeconds = 0
            if delta == 0 {
                break
            }
        }
        return crossedBoundary
    }

    static func reconcile(_ progress: inout DisplayProgress, oldOrder: [String], items: PlayablePlaylist, resetElapsed: Bool) {
        guard let first = items.entries.first else { return } // hold the last frame and saved progress
        if let item = items.entry(for: progress.videoID) {
            progress.positionSeconds = max(0, progress.positionSeconds).truncatingRemainder(dividingBy: item.durationSeconds)
            if resetElapsed {
                progress.itemElapsedSeconds = 0
            }
            return
        }
        let oldIndex = oldOrder.firstIndex(of: progress.videoID) ?? -1
        let isPlayable: (String) -> Bool = { items.position(of: $0) != nil }
        progress.videoID = oldOrder.dropFirst(oldIndex + 1).first(where: isPlayable)
            ?? oldOrder.prefix(oldIndex + 1).first(where: isPlayable)
            ?? first.id
        progress.positionSeconds = 0; progress.itemElapsedSeconds = 0
    }
}

/// Samples from different renderers or decoder epochs have unrelated time origins.
/// Resetting the baseline prevents seeking or switching surfaces from counting as play time.
struct PresentationClock {
    private var rendererID: Int?
    private var epoch: Int?
    private var seconds: Double = 0

    mutating func delta(rendererID: Int, epoch: Int, seconds: Double) -> Double {
        guard seconds.isFinite else { return 0 }
        defer { self.rendererID = rendererID; self.epoch = epoch; self.seconds = seconds }
        guard self.rendererID == rendererID, self.epoch == epoch else { return 0 }
        return max(0, seconds - self.seconds)
    }
}
