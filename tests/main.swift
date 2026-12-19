import Foundation

func require(_ condition: @autoclosure () -> Bool, _ message: String) {
    if !condition() {
        fatalError(message)
    }
}
func close(_ lhs: Double, _ rhs: Double) -> Bool {
    abs(lhs - rhs) < 0.00001
}
let config = try JSONDecoder().decode(LibraryConfig.self, from: Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))).validated()
try JSONEncoder().encode(config).write(to: URL(fileURLWithPath: CommandLine.arguments[2]), options: .atomic)
let items = config.media
let playableItems = PlayablePlaylist(items)
var rule = config.playlist
var a = PlaylistTimeline.initial(key: "display-A", index: 0, displayCount: 2, items: playableItems, rule: rule)!
let b = PlaylistTimeline.initial(key: "display-B", index: 1, displayCount: 2, items: playableItems, rule: rule)!
require(a.videoID == items[0].id && b.videoID == items[1].id && close(b.positionSeconds, 61.5), "even initial staggering")
PlaylistTimeline.advance(&a, seconds: 6.99, items: playableItems, rule: rule)
require(a.videoID == items[0].id, "must not switch when decoder has read ahead")
PlaylistTimeline.advance(&a, seconds: 0.01, items: playableItems, rule: rule)
require(a.videoID == items[1].id && close(a.positionSeconds, 0), "switch on presentation boundary")
require(close(b.positionSeconds, 61.5), "display-A must not modify display-B")
let saved = try JSONEncoder().encode(b)
let restored = try JSONDecoder().decode(DisplayProgress.self, from: saved)
require(restored == b, "stable display progress round trip")
rule.advanceMode = "duration"
a = DisplayProgress(displayKey: "display-A", videoID: items[0].id)
PlaylistTimeline.advance(&a, seconds: 59, items: playableItems, rule: rule)
require(a.videoID == items[0].id && close(a.positionSeconds, 3) && close(a.itemElapsedSeconds, 59), "short video loops until dwell deadline")
PlaylistTimeline.advance(&a, seconds: 1, items: playableItems, rule: rule)
require(a.videoID == items[1].id && close(a.positionSeconds, 0), "short video deadline")
PlaylistTimeline.advance(&a, seconds: 60, items: playableItems, rule: rule)
require(a.videoID == items[2].id, "long video cut at deadline")
a = b
PlaylistTimeline.reconcile(&a, oldOrder: rule.videoIDs, items: playableItems, resetElapsed: true)
require(close(a.positionSeconds, b.positionSeconds) && a.itemElapsedSeconds == 0, "rule edit preserves position and resets dwell")
PlaylistTimeline.reconcile(&a, oldOrder: rule.videoIDs, items: PlayablePlaylist([items[0], items[2]]), resetElapsed: false)
require(a.videoID == items[2].id, "removed or bad item skips to next ordered item")
let held = a
PlaylistTimeline.reconcile(&a, oldOrder: rule.videoIDs, items: PlayablePlaylist(), resetElapsed: false)
PlaylistTimeline.advance(&a, seconds: 20, items: PlayablePlaylist(), rule: rule)
require(a == held, "empty list holds final position")
PlaylistTimeline.reconcile(&a, oldOrder: rule.videoIDs, items: PlayablePlaylist([items[1], items[0]]), resetElapsed: false)
require(a.videoID == items[0].id && a.positionSeconds == 0, "removed last item wraps in old order")
a = DisplayProgress(displayKey: "one", videoID: items[0].id)
require(PlaylistTimeline.advance(&a, seconds: 60, items: PlayablePlaylist([items[0]]), rule: rule), "single video dwell boundary must restart its item")
require(a.positionSeconds == 0, "single video position")
rule.advanceMode = "end"
PlaylistTimeline.advance(&a, seconds: 100_000_000, items: playableItems, rule: rule)
require(a.positionSeconds.isFinite, "large deltas are bounded")
var bad = config; bad.playlist.intervalSeconds = 0
require((try? bad.validated()) == nil, "invalid interval rejected")
let key = SurfaceKey(displayID: 2, surfaceUUID: UUID())
var state = PlaybackState()
state = PlaybackReducer.reduce(state, .surfaceAcquired(key, displayID: 2, role: .desktop, choice: playlistChoiceID))
require(PlaybackReducer.targets(state)[key]?.policy == .full, "desktop runs without application pause policies")
state = PlaybackReducer.reduce(state, .screenLockChanged(true))
require(PlaybackReducer.targets(state)[key]?.policy == .full, "lock screen runs")
state = PlaybackReducer.reduce(state, .displaysAsleepChanged(true))
require(PlaybackReducer.targets(state)[key]?.policy == .paused, "system sleep releases resources")
state = PlaybackReducer.reduce(state, .displaysAsleepChanged(false))
require(PlaybackReducer.targets(state)[key]?.policy == .full, "wake resumes")
state = PlaybackReducer.reduce(state, .agentUpdate(key, mode: .default, activity: .suspended))
require(PlaybackReducer.targets(state)[key]?.policy == .paused, "system inactive surface suspended")
print("PASS: Swift timeline, lifecycle and Go → Swift contract")
var clock = PresentationClock()
require(clock.delta(rendererID: 1, epoch: 0, seconds: 50) == 0, "first presentation sample is baseline")
require(close(clock.delta(rendererID: 1, epoch: 0, seconds: 51), 1), "presentation clock advances")
require(clock.delta(rendererID: 1, epoch: 1, seconds: 120) == 0, "seek must not count as played time")
require(clock.delta(rendererID: 2, epoch: 0, seconds: 300) == 0, "surface switch must not count as played time")
state = PlaybackReducer.reduce(state, .surfaceInvalidated(key))
require(PlaybackReducer.targets(state)[key]?.policy == .paused, "invalidated surface releases playback immediately")
state = PlaybackReducer.reduce(state, .surfaceAcquired(key, displayID: 2, role: .desktop, choice: playlistChoiceID))
require(PlaybackReducer.targets(state)[key]?.policy == .full, "reacquired surface resumes")
print("PASS: presentation-clock epochs and surface reactivation")

// Optional power saving: off by default; on, it pauses on battery, Low Power Mode or serious heat.
require(config.playlist.powerSaving == true, "Go powerSaving is read")
let legacyPlaylist = try JSONDecoder().decode(PlaylistSpec.self, from: Data(#"{"videoIDs":[],"advanceMode":"end","intervalSeconds":60,"keepAwakeWhenLockedOnAC":true}"#.utf8))
require(legacyPlaylist.powerSaving == nil, "a playlist written before powerSaving decodes unchanged")
let legacyPlaylistJSON = try String(bytes: JSONEncoder().encode(legacyPlaylist), encoding: .utf8) ?? ""
require(!legacyPlaylistJSON.contains("powerSaving"), "absent powerSaving stays absent")
var powerState = PlaybackState()
powerState = PlaybackReducer.reduce(powerState, .surfaceAcquired(key, displayID: 2, role: .desktop, choice: playlistChoiceID))
let onBattery = PowerConditions(onBattery: true)
let lowPower = PowerConditions(lowPowerMode: true)
let hot = PowerConditions(thermalState: .serious)
let throttled = PowerConditions(thermalState: .critical)
let fair = PowerConditions(thermalState: .fair)
require(!PowerConditions().constrained && !fair.constrained, "AC, normal power and fair heat are unconstrained")
require(onBattery.constrained && lowPower.constrained && hot.constrained && throttled.constrained, "battery, Low Power Mode and serious or critical heat are constrained")
for conditions in [onBattery, lowPower, hot, throttled] {
    powerState = PlaybackReducer.reduce(powerState, .powerChanged(conditions))
    require(PlaybackReducer.targets(powerState)[key]?.policy == .full, "constrained power does nothing while the setting is off")
}
powerState = PlaybackReducer.reduce(powerState, .powerSavingSettingChanged(true))
for conditions in [onBattery, lowPower, hot, throttled] {
    powerState = PlaybackReducer.reduce(powerState, .powerChanged(conditions))
    require(PlaybackReducer.targets(powerState)[key]?.policy == .paused && powerState.pausedForPower, "power saving pauses under \(conditions)")
}
powerState = PlaybackReducer.reduce(powerState, .powerChanged(fair))
require(PlaybackReducer.targets(powerState)[key]?.policy == .full && !powerState.pausedForPower, "power saving resumes once unconstrained")
let previewKey = SurfaceKey(displayID: 3, surfaceUUID: UUID())
powerState = PlaybackReducer.reduce(powerState, .surfaceAcquired(previewKey, displayID: 3, role: .preview, choice: nil))
powerState = PlaybackReducer.reduce(powerState, .powerChanged(onBattery))
require(PlaybackReducer.targets(powerState).values.allSatisfy { $0.policy == .paused }, "power saving pauses every surface")
powerState = PlaybackReducer.reduce(powerState, .powerSavingSettingChanged(false))
require(PlaybackReducer.targets(powerState).values.allSatisfy { $0.policy == .full }, "turning the setting off resumes")
print("PASS: optional power saving")

let sharedID = UUID()
let desktop = SurfaceKey(displayID: 1, surfaceUUID: sharedID)
let preview = SurfaceKey(displayID: 1, surfaceUUID: sharedID, isPreview: true)
var roles = PlaybackReducer.reduce(PlaybackState(), .surfaceAcquired(desktop, displayID: 1, role: .desktop, choice: playlistChoiceID))
roles = PlaybackReducer.reduce(roles, .surfaceAcquired(preview, displayID: 1, role: .preview, choice: playlistChoiceID))
roles = PlaybackReducer.reduce(roles, .surfaceInvalidated(desktop))
roles = PlaybackReducer.reduce(roles, .agentUpdate(preview, mode: .idle, activity: .active))
require(PlaybackReducer.targets(roles)[desktop] == .paused && PlaybackReducer.targets(roles)[preview]?.policy == .full, "preview cannot reactivate an invalidated desktop")
require(GeometryVerdict.usable(size: CGSize(width: 1_728, height: 1_117), scale: 2), "Retina geometry accepted")
for invalid in [CGFloat.zero, -1, .nan, .infinity, .greatestFiniteMagnitude] {
    require(!GeometryVerdict.usable(size: CGSize(width: invalid, height: 1_080), scale: 2), "reject invalid point dimensions")
    require(!GeometryVerdict.usable(size: CGSize(width: 1_920, height: 1_080), scale: invalid), "reject invalid or overflowing scale")
}

let fixtureDirectory = URL(fileURLWithPath: CommandLine.arguments[1]).deletingLastPathComponent()
let goRuntime = try JSONDecoder().decode(RuntimeState.self, from: Data(contentsOf: fixtureDirectory.appendingPathComponent("go-runtime.json")))
require(goRuntime.displays[0].displayKey == "display-A" && goRuntime.displays[0].positionSeconds == 61.5, "Go runtime is read in seconds")
require(goRuntime.displays[0].lastSeenUnix == 1_700_000_000, "Go lastSeenUnix is read")
require(goRuntime.powerSavingActive == true, "Go powerSavingActive is read")
require(goRuntime.errorDetails == nil, "runtime reports without structured errors still decode")
var swiftRuntime = RuntimeState()
swiftRuntime.powerSavingActive = true
var savedDisplay = b
savedDisplay.displayKey = "display-B"
savedDisplay.lastSeenUnix = 1_700_000_123
swiftRuntime.displays = [savedDisplay]
let decodeFailure = RuntimeError(kind: .decodeFailed, name: "sample.mov", detail: "diagnostic")
swiftRuntime.errors = [decodeFailure.localizedMessage]
swiftRuntime.errorDetails = [decodeFailure]
try JSONEncoder().encode(swiftRuntime).write(to: fixtureDirectory.appendingPathComponent("runtime.json"), options: .atomic)
let display = CGSize(width: 2_560, height: 1_440)
require(GeometryVerdict.decide(laidOutSize: display, laidOutScale: 2, displaySize: display, displayScale: 2) == .matches, "matching display geometry stays")
require(GeometryVerdict.decide(laidOutSize: CGSize(width: 5_120, height: 2_880), laidOutScale: 1, displaySize: display, displayScale: 2) == .reframe(size: display, scale: 2), "pixel-sized destination is reframed")
require(GeometryVerdict.decide(laidOutSize: CGSize(width: 1_280, height: 720), laidOutScale: 4, displaySize: display, displayScale: 2) == .reframe(size: display, scale: 2), "scaled destination is reframed")
require(GeometryVerdict.decide(laidOutSize: CGSize(width: 1_920, height: 1_080), laidOutScale: 2, displaySize: display, displayScale: 2) == .differentPixels, "resolution change waits for system reacquire")
print("PASS: display geometry and Go ↔ Swift runtime progress")

// Pins: a display plays its one video instead of the playlist while it can.
let pins = config.playlist.pins ?? [:]
require(pins["display-A"] == items[2].id && pins["display-B"] == nil, "pins decode from the Go configuration")
let anyUsable: (String) -> Bool = { _ in true }
func displayItems(_ key: String, usable: (String) -> Bool) -> [MediaEntry] {
    config.playlist.items(for: key, playlist: playableItems) { usable($0) ? playableItems.entry(for: $0) : nil }.entries
}
require(displayItems("display-A", usable: anyUsable).map(\.id) == [items[2].id], "pinned display plays its video only")
require(displayItems("display-B", usable: anyUsable) == items, "unpinned display plays the playlist")
require(displayItems("display-A", usable: { $0 != items[2].id }) == items, "an unusable pin falls back to the playlist")
var pinned = DisplayProgress(displayKey: "display-A", videoID: items[0].id, positionSeconds: 3, itemElapsedSeconds: 3)
let pinnedItems = PlayablePlaylist([items[2]])
PlaylistTimeline.reconcile(&pinned, oldOrder: config.playlist.videoIDs, items: pinnedItems, resetElapsed: false)
require(pinned.videoID == items[2].id && pinned.positionSeconds == 0, "pinning moves a display to the start of its video")
PlaylistTimeline.advance(&pinned, seconds: 25, items: pinnedItems, rule: config.playlist)
require(pinned.videoID == items[2].id && close(pinned.positionSeconds, 5), "a pinned video loops")
var badPins = config
badPins.playlist.pins = ["display-A": "44444444-4444-4444-8444-444444444444"]
require((try? badPins.validated()) == nil, "a pin to a missing video is rejected")
print("PASS: per-display pins")

/// Snapshot sizing: the smallest frame that still covers the display.
let hd = CGSize(width: 1_920, height: 1_080)
require(SnapshotSizing.maximumSize(videoSize: CGSize(width: 7_680, height: 4_320), displayPixels: CGSize(width: 1_000, height: 1_000)) == CGSize(width: 1_778, height: 1_000), "wide video on a narrow display is fitted by its height")
require(SnapshotSizing.maximumSize(videoSize: CGSize(width: 2_160, height: 3_840), displayPixels: CGSize(width: 1_440, height: 2_560)) == CGSize(width: 1_440, height: 2_560), "tall video on a tall display")
require(SnapshotSizing.maximumSize(videoSize: CGSize(width: -1_080, height: 1_920), displayPixels: hd) == CGSize(width: 1_080, height: 1_920), "a rotated size's signs are ignored; a video smaller than the display is unchanged")
require(SnapshotSizing.maximumSize(videoSize: CGSize(width: 3_840, height: 2_160), displayPixels: hd) == hd, "a 4K video on a 1080p display")
require(SnapshotSizing.maximumSize(videoSize: .zero, displayPixels: hd) == nil, "an empty video size is unknown")
require(SnapshotSizing.maximumSize(videoSize: hd, displayPixels: .zero) == nil, "an empty display size is unknown")
print("PASS: snapshot sizing")

/// Tick decisions: the pure leader and surface logic behind PlaylistController.tick.
func tickMedia(_ n: Int, duration: Double) -> MediaEntry {
    MediaEntry(id: "tick-\(n)", name: "T\(n)", filename: "t\(n).mp4", width: 1, height: 1, durationSeconds: duration, frameRate: 30, addedAtUnix: 0)
}
let tickA = tickMedia(1, duration: 10), tickB = tickMedia(2, duration: 20)
let tickURLs = [tickA.id: URL(fileURLWithPath: "/v/a.mp4"), tickB.id: URL(fileURLWithPath: "/v/b.mp4")]
func tickURL(_ id: String) -> URL? {
    tickURLs[id]
}
let tickRule = PlaylistSpec(videoIDs: [tickA.id, tickB.id])
func tickSample(_ media: MediaEntry, seconds: Double, epoch: Int = 0, ready: Bool = true, failedOn failed: MediaEntry? = nil, serial: Int = 0) -> RendererSample {
    RendererSample(url: tickURLs[media.id]!, seconds: seconds, epoch: epoch, ready: ready, failedURL: failed.map { tickURLs[$0.id]! }, failureSerial: serial)
}
func leaderTick(
    _ progress: inout DisplayProgress,
    _ sample: RendererSample?,
    playable: [MediaEntry] = [tickA, tickB],
    state: inout PlaylistTick.LeaderState,
    leaderID: Int = 1,
) -> PlaylistTick.LeaderOutcome {
    PlaylistTick.leaderStep(
        progress: &progress, playable: PlayablePlaylist(playable), rule: tickRule,
        leader: sample.map { PlaylistTick.Leader(id: leaderID, sample: $0) }, state: &state, urlFor: tickURL,
    )
}
var tickProgress = DisplayProgress(displayKey: "d", videoID: tickA.id, positionSeconds: 2)
var tickState = PlaylistTick.LeaderState()
var tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 2.1), state: &tickState)
require(tickOut == PlaylistTick.LeaderOutcome() && close(tickProgress.positionSeconds, 2), "first leader sample is a baseline")
tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 5.1), state: &tickState)
require(!tickOut.crossedBoundary && close(tickProgress.positionSeconds, 5), "leader clock delta advances the timeline")
tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 10.1), state: &tickState)
require(tickOut.crossedBoundary && tickProgress.videoID == tickB.id && tickProgress.positionSeconds == 0, "boundary moves to the next item")
// Leader changed and drifted more than 0.25s: seek it back instead of advancing.
tickProgress = DisplayProgress(displayKey: "d", videoID: tickA.id, positionSeconds: 2)
tickState = PlaylistTick.LeaderState()
tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 6), state: &tickState, leaderID: 7)
require(tickOut.resync == PlaylistTick.Play(url: tickURLs[tickA.id]!, position: 2, force: true) && !tickOut.crossedBoundary, "drifted new leader is resynced")
require(tickState.clock == nil && tickState.leaderID == 7 && close(tickProgress.positionSeconds, 2), "resync resets the clock and records the leader")
// Not ready, wrong url, no leader or nothing playable: no clock.
tickState.clock = PresentationClock()
_ = leaderTick(&tickProgress, tickSample(tickA, seconds: 2, ready: false), state: &tickState, leaderID: 7)
require(tickState.clock == nil, "an unready leader clears the clock")
tickState.clock = PresentationClock()
_ = leaderTick(&tickProgress, tickSample(tickB, seconds: 2), state: &tickState, leaderID: 7)
require(tickState.clock == nil, "a leader showing another video clears the clock")
_ = leaderTick(&tickProgress, nil, state: &tickState)
require(tickState.leaderID == nil, "no leader forgets the leader")
// A failed leader rejects the current video and leaves the timeline for the controller to reconcile.
tickProgress = DisplayProgress(displayKey: "d", videoID: tickB.id)
tickOut = leaderTick(&tickProgress, tickSample(tickB, seconds: 0, failedOn: tickB, serial: 1), state: &tickState)
require(tickOut.rejectID == tickB.id && tickProgress.videoID == tickB.id, "a failed leader rejects the current video")
// Surface: play on a new video or boundary, mark applied once.
let tickCurrent = DisplayProgress(displayKey: "d", videoID: tickB.id, positionSeconds: 3)
var surfaceOut = PlaylistTick.surfaceStep(current: tickCurrent, url: tickURLs[tickB.id]!, sample: tickSample(tickA, seconds: 0), applied: tickA.id, crossedBoundary: false)
require(surfaceOut.play == PlaylistTick.Play(url: tickURLs[tickB.id]!, position: 3, force: false) && surfaceOut.markApplied, "a surface on another video is told to play")
surfaceOut = PlaylistTick.surfaceStep(current: tickCurrent, url: tickURLs[tickB.id]!, sample: tickSample(tickB, seconds: 0), applied: tickA.id, crossedBoundary: false)
require(surfaceOut.play == nil && surfaceOut.markApplied, "a surface already showing the video is only marked")
surfaceOut = PlaylistTick.surfaceStep(current: tickCurrent, url: tickURLs[tickB.id]!, sample: tickSample(tickB, seconds: 0), applied: tickB.id, crossedBoundary: false)
require(surfaceOut.play == nil && !surfaceOut.markApplied, "an applied surface is left alone")
surfaceOut = PlaylistTick.surfaceStep(current: tickCurrent, url: tickURLs[tickB.id]!, sample: tickSample(tickB, seconds: 0), applied: tickB.id, crossedBoundary: true)
require(surfaceOut.play?.force == true && surfaceOut.markApplied, "a boundary forces every surface to restart")
print("PASS: playlist tick decisions")

// Failure recovery: a renderer failure only counts against the video it names, once.
// (1) Playlist [A, B]: B cannot be opened while A stays loaded. Only B is rejected.
tickProgress = DisplayProgress(displayKey: "d", videoID: tickB.id)
tickState = PlaylistTick.LeaderState()
let staleB = tickSample(tickA, seconds: 3, failedOn: tickB, serial: 1)
tickOut = leaderTick(&tickProgress, staleB, state: &tickState)
require(tickOut.rejectID == tickB.id, "a failed open of the current video rejects it")
tickProgress = DisplayProgress(displayKey: "d", videoID: tickA.id) // the controller reconciles to A
for _ in 0 ..< 3 {
    tickOut = leaderTick(&tickProgress, staleB, playable: [tickA], state: &tickState)
    require(tickOut.rejectID == nil && tickOut.retry == nil, "the failure left over from B must not reject A")
}
require(PlaylistTick.surfaceStep(current: tickProgress, url: tickURLs[tickA.id]!, sample: staleB, applied: tickB.id, crossedBoundary: false).play == nil, "A stays loaded without a restart")
// (2) Single item: the renderer failed, rebuilt itself and shows frames again. A is never rejected.
tickProgress = DisplayProgress(displayKey: "d", videoID: tickA.id, positionSeconds: 1)
tickState = PlaylistTick.LeaderState()
_ = leaderTick(&tickProgress, tickSample(tickA, seconds: 1), playable: [tickA], state: &tickState)
for step in 1 ... 5 {
    tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 1 + Double(step) / 10, epoch: 1), playable: [tickA], state: &tickState)
    require(tickOut.rejectID == nil && tickOut.retry == nil, "a recovered renderer does not reject its video")
}
var failures = RenderFailureCounter()
let failingURL = tickURLs[tickA.id]!
require(!failures.failed(failingURL) && !failures.failed(failingURL), "two failures in a row are still recovered")
failures.presented()
require(!failures.failed(failingURL) && !failures.failed(failingURL), "a presented frame restarts the count")
require(failures.failed(failingURL), "the third failure in a row is final")
require(!failures.failed(tickURLs[tickB.id]!), "a failure on another asset starts a new count")
// (3) Single item A was rejected; a reload clears the rejection while the renderer still reports A failed.
// Expected: the failure is retried once (forced play of A at the current position), not rejected again,
// and the same stale failure is then ignored until the renderer reports a new one.
tickProgress = DisplayProgress(displayKey: "d", videoID: tickA.id, positionSeconds: 4)
tickState = PlaylistTick.LeaderState()
let failedA = tickSample(tickA, seconds: 4, failedOn: tickA, serial: 9)
tickOut = leaderTick(&tickProgress, failedA, playable: [tickA], state: &tickState)
require(tickOut.rejectID == tickA.id, "the first failure of A rejects it")
tickState.retryRequested = true // reload
tickOut = leaderTick(&tickProgress, failedA, playable: [tickA], state: &tickState)
require(tickOut.rejectID == nil && tickOut.retry == PlaylistTick.Play(url: tickURLs[tickA.id]!, position: 4, force: true), "a reload retries the failed video once")
tickOut = leaderTick(&tickProgress, failedA, playable: [tickA], state: &tickState)
require(tickOut == PlaylistTick.LeaderOutcome(), "the retry is not repeated while it is in flight")
tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 4, failedOn: tickA, serial: 10), playable: [tickA], state: &tickState)
require(tickOut.rejectID == tickA.id, "a failed retry is a new failure and rejects again")
// (4) A failure on a URL other than the current video's is ignored.
tickProgress = DisplayProgress(displayKey: "d", videoID: tickA.id)
tickState = PlaylistTick.LeaderState()
tickOut = leaderTick(&tickProgress, tickSample(tickA, seconds: 0, failedOn: tickB, serial: 5), state: &tickState)
require(tickOut.rejectID == nil && tickOut.retry == nil, "a failure of another URL does not reject the current video")
print("PASS: renderer failure recovery decisions")

// Media index: the tick reads cached URLs; only `refresh` touches the file system.
var statCount = 0
var presentFiles: Set<String> = [tickA.id, tickB.id]
let statURL: (MediaEntry) -> URL? = { entry in
    statCount += 1
    return presentFiles.contains(entry.id) ? tickURLs[entry.id] : nil
}
let indexStart = Date(timeIntervalSince1970: 1_000)
var mediaIndex = MediaIndex(media: [tickA, tickB], now: indexStart, urlFor: statURL)
require(statCount == 2, "building the index stats each file once")
for _ in 0 ..< 100 {
    require(mediaIndex.url(for: tickA.id) == tickURLs[tickA.id] && mediaIndex.entry(for: tickB.id) == tickB, "lookups come from the cache")
}
require(statCount == 2, "lookups never stat")
require(mediaIndex.url(for: "missing") == nil && mediaIndex.entry(for: "missing") == nil, "unknown IDs are absent")
require(!mediaIndex.isStale(now: indexStart.addingTimeInterval(9.9)), "the index is fresh inside the recheck interval")
require(mediaIndex.isStale(now: indexStart.addingTimeInterval(10)), "the index goes stale after the recheck interval")
presentFiles.remove(tickB.id)
require(mediaIndex.url(for: tickB.id) != nil, "a deleted file stays cached until the next refresh")
require(mediaIndex.refresh(now: indexStart.addingTimeInterval(10), urlFor: statURL), "refresh reports the change")
require(mediaIndex.url(for: tickB.id) == nil && mediaIndex.url(for: tickA.id) != nil, "refresh notices a vanished file")
require(!mediaIndex.isStale(now: indexStart.addingTimeInterval(11)), "refresh restarts the interval")
presentFiles.insert(tickB.id)
require(mediaIndex.refresh(now: indexStart.addingTimeInterval(20), urlFor: statURL) && mediaIndex.url(for: tickB.id) != nil, "refresh notices a file that appears")
require(!mediaIndex.refresh(now: indexStart.addingTimeInterval(30), urlFor: statURL), "an unchanged refresh reports no change")
print("PASS: media index")

var snapshotConfig = config
snapshotConfig.playlist.videoIDs = [items[2].id, items[0].id, items[1].id]
let librarySnapshot = LibrarySnapshot(snapshotConfig)
let availableURL = URL(fileURLWithPath: "/v/available.mp4")
var checkedIDs: [String] = []
let firstAvailable = librarySnapshot.firstAvailableURL { entry in
    checkedIDs.append(entry.id)
    return entry == items[0] ? availableURL : nil
}
require(firstAvailable == availableURL && checkedIDs == [items[2].id, items[0].id], "snapshot skips missing files and stops at the first available item in playlist order")
require(librarySnapshot.firstAvailableURL { _ in nil } == nil, "no snapshot when every file is unavailable")
require(LibrarySnapshot().firstAvailableURL { _ in fatalError() } == nil, "empty library needs no file checks")

/// Display list refresh: by event, with a slow safety net.
let refreshedAt = Date(timeIntervalSince1970: 5_000)
require(!PlaylistCadence.displayRefreshDue(dirty: false, lastRefresh: refreshedAt, now: refreshedAt.addingTimeInterval(0.1)), "a clean display list is not re-read every tick")
require(!PlaylistCadence.displayRefreshDue(dirty: false, lastRefresh: refreshedAt, now: refreshedAt.addingTimeInterval(4.9)), "a clean display list waits for the safety interval")
require(PlaylistCadence.displayRefreshDue(dirty: true, lastRefresh: refreshedAt, now: refreshedAt.addingTimeInterval(0.1)), "a reconfiguration refreshes at once")
require(PlaylistCadence.displayRefreshDue(dirty: false, lastRefresh: refreshedAt, now: refreshedAt.addingTimeInterval(5)), "the safety interval refreshes a clean list")
print("PASS: display refresh cadence")

// An end-mode loop on a pinned display should not reset the decoder.
var loopProgress = DisplayProgress(displayKey: "loop", videoID: tickA.id, positionSeconds: 9.5)
var loopState = PlaylistTick.LeaderState()
_ = leaderTick(&loopProgress, tickSample(tickA, seconds: 9.5), playable: [tickA], state: &loopState)
let loopStep = leaderTick(&loopProgress, tickSample(tickA, seconds: 10.3), playable: [tickA], state: &loopState)
require(!loopStep.crossedBoundary && close(loopProgress.positionSeconds, 0.3), "single clip wraps on its native clock without a seek")
let singleClip = PlayablePlaylist([tickA])
let clips = PlayablePlaylist([tickA, tickB])
require(!PlaylistCadence.needsFastTick(progress: loopProgress, items: clips, rule: tickRule, tracking: true), "stable playback can coast")
require(PlaylistCadence.needsFastTick(progress: loopProgress, items: clips, rule: tickRule, tracking: false), "establish the new clock promptly")
loopProgress.positionSeconds = 9.1
require(PlaylistCadence.needsFastTick(progress: loopProgress, items: clips, rule: tickRule, tracking: true), "approaching video end needs fine timing")
require(!PlaylistCadence.needsFastTick(progress: loopProgress, items: singleClip, rule: tickRule, tracking: true), "gapless loop needs no controller handoff")
let dwell = PlaylistSpec(videoIDs: [tickA.id], advanceMode: "duration", intervalSeconds: 3)
loopProgress.itemElapsedSeconds = 2.9
require(PlaylistCadence.needsFastTick(progress: loopProgress, items: singleClip, rule: dwell, tracking: true), "dwell time takes precedence over media length")
let dwellStep = PlaylistTick.leaderStep(
    progress: &loopProgress, playable: singleClip, rule: dwell,
    leader: PlaylistTick.Leader(id: 1, sample: tickSample(tickA, seconds: 10.5)), state: &loopState, urlFor: tickURL,
)
require(dwellStep.crossedBoundary && close(loopProgress.positionSeconds, 0.1), "a timed repeat still forces a seek")
var sleepProgress = DisplayProgress(displayKey: "d", videoID: tickA.id)
var sleepState = PlaylistTick.LeaderState()
_ = leaderTick(&sleepProgress, tickSample(tickA, seconds: 0), state: &sleepState)
let handoff = PlaylistTick.finishLeader(
    progress: &sleepProgress, playable: clips, rule: tickRule,
    previous: PlaylistTick.Leader(id: 1, sample: tickSample(tickA, seconds: 0.8)), state: &sleepState, url: tickURL(tickA.id),
)
require(!handoff && close(sleepProgress.positionSeconds, 0.8) && sleepState.clock == nil, "capture the final partial tick before suspension")
let resumed = leaderTick(&sleepProgress, tickSample(tickA, seconds: 0.8), state: &sleepState)
require(resumed.resync == nil && close(sleepProgress.positionSeconds, 0.8), "wake does not seek back to the previous timer tick")
print("PASS: adaptive tick rate")

/// runtime.json writes: structural changes at once, positions on a 10 s heartbeat.
let baseStructure = PlaylistCadence.RuntimeStructure(
    appliedRevision: 3, activeDisplayKeys: ["A"], openVideoIDs: ["x"], videoIDs: ["A": "x"], errors: [], keepAwakeActive: false,
)
let wroteAt = Date(timeIntervalSince1970: 9_000)
func writeDue(_ current: PlaylistCadence.RuntimeStructure, after seconds: Double, written: PlaylistCadence.RuntimeStructure? = baseStructure) -> Bool {
    PlaylistCadence.shouldWriteRuntime(current: current, written: written, lastWrite: wroteAt, now: wroteAt.addingTimeInterval(seconds))
}
require(!writeDue(baseStructure, after: 0.1) && !writeDue(baseStructure, after: 9.9), "an unchanged report waits for the heartbeat")
require(writeDue(baseStructure, after: 10), "the heartbeat rewrites positions every 10 s")
require(writeDue(baseStructure, after: 0.1, written: nil), "the first report is written at once")
var changedStructure = baseStructure
changedStructure.appliedRevision = 4
require(writeDue(changedStructure, after: 0.1), "a newly applied revision is written at once")
changedStructure = baseStructure; changedStructure.activeDisplayKeys = []
require(writeDue(changedStructure, after: 0.1), "a display going inactive is written at once")
changedStructure = baseStructure; changedStructure.openVideoIDs = []
require(writeDue(changedStructure, after: 0.1), "a released reader is written at once (it unblocks deletion)")
changedStructure = baseStructure; changedStructure.videoIDs["A"] = "y"
require(writeDue(changedStructure, after: 0.1), "a display switching video is written at once")
changedStructure = baseStructure; changedStructure.errors = [RuntimeError(kind: .noPlayableVideos)]
require(writeDue(changedStructure, after: 0.1), "a new error is written at once")
changedStructure = baseStructure; changedStructure.keepAwakeActive = true
require(writeDue(changedStructure, after: 0.1), "a keep-awake change is written at once")
changedStructure = baseStructure; changedStructure.powerSavingActive = true
require(writeDue(changedStructure, after: 0.1), "a power-saving pause is written at once")
print("PASS: runtime write policy")

/// Session pruning: a display unseen for 30 days is forgotten; legacy files age from now.
let pruneNow = 2_000_000_000.0
let thirtyOneDays = 31.0 * 24 * 3_600
var pruned: [String: DisplayProgress] = [
    "active": DisplayProgress(displayKey: "active", videoID: "v", lastSeenUnix: pruneNow - thirtyOneDays),
    "recent": DisplayProgress(displayKey: "recent", videoID: "v", lastSeenUnix: pruneNow - 29 * 24 * 3_600),
    "old": DisplayProgress(displayKey: "old", videoID: "v", lastSeenUnix: pruneNow - thirtyOneDays),
    "legacy": DisplayProgress(displayKey: "legacy", videoID: "v"),
]
SessionPruning.prune(&pruned, active: ["active"], now: pruneNow)
require(pruned["active"]?.lastSeenUnix == pruneNow, "an active session is stamped, however old its last stamp")
require(pruned["recent"]?.lastSeenUnix == pruneNow - 29 * 24 * 3_600, "a session inside the retention window is kept untouched")
require(pruned["old"] == nil, "a session unseen for over 30 days is dropped")
require(pruned["legacy"]?.lastSeenUnix == pruneNow, "a session from an older file starts aging from now")
SessionPruning.prune(&pruned, active: [], now: pruneNow + 29 * 24 * 3_600)
require(pruned["legacy"] != nil, "a legacy session survives its first 30 days")
SessionPruning.prune(&pruned, active: [], now: pruneNow + thirtyOneDays)
require(pruned["legacy"] == nil && pruned["active"] == nil && pruned["recent"] == nil, "idle sessions age out")
let legacyJSON = Data(#"{"displayKey":"d","videoID":"v","positionSeconds":1,"itemElapsedSeconds":2}"#.utf8)
let legacyDecoded = try JSONDecoder().decode(DisplayProgress.self, from: legacyJSON)
require(legacyDecoded.lastSeenUnix == nil, "files without lastSeenUnix still decode")
print("PASS: session pruning")

let extensionResources = URL(filePath: "LoopwallExtension", directoryHint: .isDirectory)
let english = Bundle(url: extensionResources.appending(path: "en.lproj"))!
let chinese = Bundle(url: extensionResources.appending(path: "zh-Hans.lproj"))!
require(WallpaperText.string("playlistName", fallback: "", bundle: english) == "Loopwall Playlist", "English wallpaper tile name")
require(WallpaperText.string("playlistName", fallback: "", bundle: chinese) == "Loopwall 轮播", "Chinese wallpaper tile name")
require(decodeFailure.message(in: english) == "Couldn't decode “sample.mov”: diagnostic", "English decode error preserves both arguments")
require(decodeFailure.message(in: chinese) == "无法解码：sample.mov（diagnostic）", "Chinese decode error preserves both arguments")
require(PlaylistCadence.unverifiedCallerIssue(count: 0) == nil, "no report while every caller was verified")
let unverifiedCallers = PlaylistCadence.unverifiedCallerIssue(count: 3)!
require(unverifiedCallers.message(in: english).contains("accepted: 3"), "English unverified connections include their count")
require(unverifiedCallers.message(in: chinese).contains("有 3 次连接"), "Chinese unverified connections include their count")
print("PASS: wallpaper extension localization and runtime error compatibility")

var creationAttempts = 0
let recovered = try await retryRendererCreation {
    creationAttempts += 1
    if creationAttempts == 1 {
        throw CocoaError(.fileReadUnknown)
    }
    return true
}
require(recovered && creationAttempts == 2, "creation recovers from a transient read failure")
creationAttempts = 0
do {
    try await retryRendererCreation {
        creationAttempts += 1
        throw CocoaError(.fileReadCorruptFile)
    }
    fatalError("corrupt video accepted")
} catch {
    require(creationAttempts == 2, "persistent failures have a bounded retry")
}

let oldTree = NSObject(), newTree = NSObject()
let oldRoot = ObjectIdentifier(oldTree), newRoot = ObjectIdentifier(newTree)
var replacementClaim = RendererClaim()
require(!replacementClaim.reserve(root: oldRoot, expected: newRoot), "stale task cannot reserve a replacement surface")
require(replacementClaim.reserve(root: newRoot, expected: newRoot), "replacement owns its slot")
require(!replacementClaim.finish(root: oldRoot), "old completion cannot consume the replacement's slot")
require(replacementClaim.finish(root: newRoot), "new renderer can still install")
var backoff = PlaylistCadence.WriteBackoff()
backoff.failed(at: wroteAt)
for tick in 0 ..< 100 {
    require(!backoff.allowsWrite(at: wroteAt.addingTimeInterval(Double(tick) / 10)), "failed writes must wait for a heartbeat")
}
require(backoff.allowsWrite(at: wroteAt.addingTimeInterval(10)), "resume writes after one heartbeat")

for (step, order) in [[1, 0], [0, 1, 2], [1, 0]].enumerated() {
    let folder = URL(fileURLWithPath: CommandLine.arguments[1]).deletingLastPathComponent()
    let data = try Data(contentsOf: folder.appendingPathComponent("theme-\(step).json"))
    let theme = try JSONDecoder().decode(LibraryConfig.self, from: data).validated()
    let queue = PlayablePlaylist(theme.playlist.orderedItems { id in theme.media.first { $0.id == id } })
    for display in ["display-A", "display-B"] {
        let playable = theme.playlist.items(for: display, playlist: queue) { id in theme.media.first { $0.id == id } }
        require(playable.entries == (display == "display-A" ? [items[2]] : order.map { items[$0] }), "theme switch playback order")
    }
}
