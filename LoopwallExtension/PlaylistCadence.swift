import Foundation

/// How often the playlist queue does its periodic work. Pure, so the intervals
/// and the rules around them are testable; the controller owns the state.
nonisolated enum PlaylistCadence {
    /// Re-read the display list at least this often even without a reconfiguration event.
    static let displayRefreshInterval: TimeInterval = 5

    /// The display list is refreshed when a reconfiguration marked it dirty, or as a
    /// safety net every `displayRefreshInterval`.
    static func displayRefreshDue(dirty: Bool, lastRefresh: Date, now: Date) -> Bool {
        dirty || now.timeIntervalSince(lastRefresh) >= displayRefreshInterval
    }

    /// Poll at 10 Hz only during handoff and near a deadline. Playback itself is
    /// driven by the media timebase, independent of the controller's timer.
    static let presentingTickMilliseconds = 100
    static let idleTickMilliseconds = 1_000

    static func needsFastTick(progress: DisplayProgress, items: PlayablePlaylist, rule: PlaylistSpec, tracking: Bool) -> Bool {
        guard let item = items.entry(for: progress.videoID) else { return false }
        guard tracking else { return true }
        let remaining: Double
        if rule.advanceMode == "duration" {
            remaining = Double(rule.intervalSeconds) - progress.itemElapsedSeconds
        } else {
            guard items.entries.count > 1 else { return false }
            remaining = item.durationSeconds - progress.positionSeconds
        }
        return remaining <= Double(idleTickMilliseconds + presentingTickMilliseconds) / 1_000
    }

    /// runtime.json is rewritten at once when its structure changes and otherwise as a
    /// heartbeat only. The Go side treats a report as fresh for `RuntimeStaleAfter`
    /// (three heartbeats; keep both in step with internal/catalog).
    static let runtimeHeartbeat: TimeInterval = 10

    /// Everything in runtime.json except the playback positions and the timestamp.
    struct RuntimeStructure: Equatable {
        var appliedRevision: Int64
        var activeDisplayKeys: [String]
        var openVideoIDs: [String]
        /// Display key → the video it plays.
        var videoIDs: [String: String]
        var errors: [RuntimeError]
        var keepAwakeActive: Bool
        var powerSavingActive = false
        var displaysAsleep = false
        var screenLocked = false
    }

    static func shouldWriteRuntime(current: RuntimeStructure, written: RuntimeStructure?, lastWrite: Date, now: Date) -> Bool {
        current != written || now.timeIntervalSince(lastWrite) >= runtimeHeartbeat
    }

    struct WriteBackoff {
        private var retryAfter = Date.distantPast

        func allowsWrite(at now: Date) -> Bool {
            now >= retryAfter
        }

        mutating func failed(at now: Date) {
            retryAfter = now.addingTimeInterval(runtimeHeartbeat)
        }
    }

    static func unverifiedCallerIssue(count: Int) -> RuntimeError? {
        count > 0 ? RuntimeError(kind: .unverifiedCallers, count: count) : nil
    }
}
