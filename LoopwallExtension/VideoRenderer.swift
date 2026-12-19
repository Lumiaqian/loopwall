import AVFoundation
import CoreMedia
import ObjectiveC
import os

/// Call AVSampleBufferDisplayLayer's private `_setDisallowsVideoLayerDisplayCompositing:`
/// (a BOOL setter Apple's WallpaperExtensionKit uses on every AVSBDL). Resolved via the
/// ObjC runtime so the private selector never appears in a header; a no-op if the API
/// ever disappears. Prevents the layer painting opaque black before its first frame.
private func setDisallowsVideoLayerDisplayCompositing(_ layer: CALayer, _ flag: Bool) {
    let sel = NSSelectorFromString("_setDisallowsVideoLayerDisplayCompositing:")
    guard layer.responds(to: sel),
          let imp = class_getMethodImplementation(type(of: layer), sel) else { return }
    typealias SetBoolFn = @convention(c) (AnyObject, Selector, ObjCBool) -> Void
    unsafeBitCast(imp, to: SetBoolFn.self)(layer, sel, ObjCBool(flag))
}

final class VideoRenderer: @unchecked Sendable {
    /// Process-wide instance counter so log lines can be attributed to a specific
    /// renderer object (to catch stale/duplicate renderers from acquire races).
    private static let idCounter = OSAllocatedUnfairLock(initialState: 0)
    let debugID: Int = VideoRenderer.idCounter.withLock { $0 += 1; return $0 }

    let displayLayer: AVSampleBufferDisplayLayer
    let timebase: CMTimebase
    private let renderer: AVSampleBufferVideoRenderer
    private let queue = DispatchQueue(label: "video-renderer", qos: .userInitiated)

    /// Everything below is confined to `queue`. The properties the playlist reads through
    /// `clockSample()` publish a snapshot when they change (see `publishClock`).
    private var asset: AVURLAsset {
        didSet { publishClock() }
    }
    private var videoTrack: AVAssetTrack
    private var isRunning = true {
        didSet { publishClock() }
    }
    /// `start()` has built the pipeline. Before that a target only sets the logical
    /// state, which `start()` then honors.
    private var hasStarted = false {
        didSet { publishClock() }
    }
    /// Only system lifecycle and an empty playlist hold the presentation clock.
    private var isPaused = false
    private var currentPolicy: PlaybackPolicy = .full
    private var deepPauseTimer: (any DispatchSourceTimer)?
    private var startPosition: Double
    private var duration: Double
    private var clockEpoch = 0 {
        didSet { publishClock() }
    }
    /// The video this renderer could not open or keep decoding; cleared when a frame shows again.
    private var failedURL: URL? {
        didSet { publishClock() }
    }
    private var failureSerial = 0 {
        didSet { publishClock() }
    }
    private var failures = RenderFailureCounter()
    /// Latest `play` request, the video it is loading (nil when none is pending) and that load.
    private var playToken = 0
    private var pendingURL: URL?
    private var loadTask: Task<Void, Never>?
    private static let failureSerials = OSAllocatedUnfairLock(initialState: 0)

    struct ClockSample: Sendable {
        let url: URL
        let seconds: Double
        let openURLs: [URL]
        let epoch: Int
        let ready: Bool
        let failedURL: URL?
        let failureSerial: Int

        var rendererSample: RendererSample {
            RendererSample(url: url, seconds: seconds, epoch: epoch, ready: ready, failedURL: failedURL, failureSerial: failureSerial)
        }
    }
    /// What `clockSample()` serves. The renderer queue can be busy for a long time (a
    /// first-frame decode), and the playlist queue, the XPC lifecycle queue and the main
    /// thread all wait on the playlist queue, so the playlist must never wait on this
    /// queue: it reads this lock-protected copy instead.
    private struct ClockSnapshot: Sendable {
        var url: URL
        var openURLs: [URL]
        var epoch: Int
        var ready: Bool
        var failedURL: URL?
        var failureSerial: Int
        var lastEnqueuedEnd: CMTime
    }
    private let clockSnapshot: OSAllocatedUnfairLock<ClockSnapshot>

    /// Non-blocking and safe from any thread. The time is read from the timebase (which is
    /// thread-safe) now, so it is current even though the rest is the last published state.
    func clockSample() -> ClockSample {
        let snapshot = clockSnapshot.withLock { $0 }
        return ClockSample(
            url: snapshot.url,
            seconds: max(0, min(CMTimebaseGetTime(timebase).seconds, snapshot.lastEnqueuedEnd.seconds)),
            openURLs: snapshot.openURLs,
            epoch: snapshot.epoch,
            ready: snapshot.ready,
            failedURL: snapshot.failedURL,
            failureSerial: snapshot.failureSerial,
        )
    }
    /// Runs on `queue` (or in init) whenever a property in the snapshot changes.
    private func publishClock() {
        let snapshot = ClockSnapshot(
            url: asset.url,
            openURLs: [asset.url] + [currentReader, nextReader?.reader].compactMap { ($0?.asset as? AVURLAsset)?.url },
            epoch: clockEpoch,
            ready: hasStarted && !flushInFlight && isRunning,
            failedURL: failedURL,
            failureSerial: failureSerial,
            lastEnqueuedEnd: lastEnqueuedEnd,
        )
        clockSnapshot.withLock { $0 = snapshot }
    }

    /// The task feeding this renderer its surface's targets (`PlaybackStore.follow`).
    private var followTask: Task<Void, Never>?

    private var currentReader: AVAssetReader? {
        didSet { publishClock() }
    }
    private var currentOutput: AVAssetReaderTrackOutput?
    private var nextReader: (reader: AVAssetReader, output: AVAssetReaderTrackOutput)? {
        didSet { publishClock() }
    }

    /// One decoder reset can satisfy all switches received before it completes.
    private var flushInFlight = false {
        didSet { publishClock() }
    }
    /// A queued EOF or recovery callback must still belong to this reader.
    private var feedGeneration = 0

    // Gapless looping state.
    // ptsOffset accumulates across loops so both DTS and PTS are monotonically increasing.
    // lastEnqueuedEnd tracks the highest sample end time (max, not last — handles B-frames).
    private var ptsOffset: CMTime = .zero
    private var lastEnqueuedEnd: CMTime = .zero {
        // Per enqueued frame: update just this field.
        didSet { clockSnapshot.withLock { $0.lastEnqueuedEnd = lastEnqueuedEnd } }
    }

    @MainActor
    static func create(
        rootLayer: CALayer,
        videoURL: URL,
        stillImage: CGImage? = nil,
        position: Double = 0,
    ) async throws -> VideoRenderer {
        let (asset, track, duration) = try await retryRendererCreation {
            try await loadCreationTrack(videoURL)
        }
        let displayLayer = AVSampleBufferDisplayLayer()
        displayLayer.videoGravity = .resizeAspectFill
        displayLayer.frame = rootLayer.bounds
        displayLayer.contentsScale = rootLayer.contentsScale
        // Opaque: the per-surface context fix (each Space/lock surface owns its own
        // CAContext) is what stops the black, not this layer's opacity. Leaving the
        // layer non-opaque only adds a per-frame blend against what's behind it, which
        // makes the layer visibly blink while the compositor rebuilds it during a
        // switch. Opaque keeps the switch seamless.
        displayLayer.isOpaque = true
        // Match Apple's WallpaperExtensionKit: stop the AVSampleBufferDisplayLayer from
        // painting opaque BLACK before its first frame is composited. On a cold start the
        // Agent hosts our context the instant we reply, and without this an as-yet-empty
        // layer flashes black (the residual "black still"). Apple sets this on every AVSBDL.
        setDisallowsVideoLayerDisplayCompositing(displayLayer, true)
        // Added to the tree in init() inside an action-free transaction (below).

        return try VideoRenderer(
            rootLayer: rootLayer,
            displayLayer: displayLayer,
            asset: asset,
            videoTrack: track,
            stillImage: stillImage,
            position: position, duration: duration,
        )
    }

    @MainActor
    private static func loadCreationTrack(_ videoURL: URL) async throws -> (AVURLAsset, AVAssetTrack, Double) {
        let asset = AVURLAsset(url: videoURL)
        let tracks = try await asset.loadTracks(withMediaType: .video)
        guard let track = tracks.first else {
            throw CocoaError(.fileReadCorruptFile, userInfo: [
                NSLocalizedDescriptionKey: "No video track found in \(videoURL.lastPathComponent)",
            ])
        }

        let duration = try await track.load(.timeRange).duration.seconds
        guard duration.isFinite, duration > 0 else { throw CocoaError(.fileReadCorruptFile) }
        return (asset, track, duration)
    }

    @MainActor
    private init(
        rootLayer: CALayer,
        displayLayer: AVSampleBufferDisplayLayer,
        asset: AVURLAsset,
        videoTrack: AVAssetTrack,
        stillImage: CGImage?,
        position: Double, duration: Double,
    ) throws {
        self.duration = duration
        self.startPosition = max(0, position).truncatingRemainder(dividingBy: duration)
        self.displayLayer = displayLayer
        self.renderer = displayLayer.sampleBufferRenderer
        self.asset = asset
        self.videoTrack = videoTrack
        self.clockSnapshot = OSAllocatedUnfairLock(initialState: ClockSnapshot(
            url: asset.url, openURLs: [asset.url], epoch: 0, ready: false, failedURL: nil, failureSerial: 0, lastEnqueuedEnd: .zero,
        ))

        var tb: CMTimebase?
        CMTimebaseCreateWithSourceClock(
            allocator: kCFAllocatorDefault,
            sourceClock: CMClockGetHostTimeClock(),
            timebaseOut: &tb,
        )
        guard let tb else { throw CocoaError(.featureUnsupported) }
        self.timebase = tb
        CMTimebaseSetTime(timebase, time: .zero)
        // Rate stays 0 until start() — prevents the timebase from advancing
        // during the async gap between init and start, which would cause
        // the first batch of frames to be considered "late" and dropped.
        CMTimebaseSetRate(timebase, rate: 0.0)
        displayLayer.controlTimebase = timebase

        // Install the layers and seed the still in ONE action-free transaction, so
        // Core Animation doesn't play an implicit "onOrderIn" animation (the video
        // appearing to zoom/fade in). The still is an IOSurface-backed sample buffer
        // at PTS 0 — unlike CALayer.contents (black when hosted cross-process) it
        // composites into WallpaperAgent's CALayerHost, so the desktop shows the
        // still immediately; the video's first real frame (also PTS 0) plays over it
        // once rate=1.
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        rootLayer.addSublayer(displayLayer)
        traceLog("  [Renderer #\(debugID)] CREATED for \(asset.url.lastPathComponent), displayLayer=\(ObjectIdentifier(displayLayer)), rootLayer sublayers=\((rootLayer.sublayers?.count ?? 0))")
        if let stillImage, let stillBuffer = makeStillSampleBuffer(from: stillImage) {
            // Tag DisplayImmediately so the still is shown the instant it's enqueued,
            // rather than waiting on the control timebase (which is frozen at rate 0 here).
            // Without this the frame can sit undisplayed → the layer reads empty → black.
            Self.setDisplayImmediately(stillBuffer)
            renderer.enqueue(stillBuffer)
            traceLog("  [Renderer #\(debugID)] Seeded still into display layer (\(stillImage.width)x\(stillImage.height))")
        } else {
            traceLog("  [Renderer #\(debugID)] No still to seed (stillImage present: \(stillImage != nil))")
        }
        CATransaction.commit()
        // flush() (not just commit()) is what pushes the layer tree to the render
        // server for a REMOTE context — without it the still never reaches the
        // WindowServer and the desktop stays black until a later flush.
        CATransaction.flush()
    }

    /// Start playback and return once the first frame is on screen.
    ///
    /// The work runs on the renderer's queue: the first-frame `copyNextSampleBuffer` is
    /// a blocking decode, and blocking a cooperative thread would starve the
    /// extension's executor. It returns after the first frame is enqueued and flushed
    /// to the render server, i.e. once this renderer's context is displaying video. The
    /// acquire path awaits it before replying on a switch, so WallpaperAgent keeps
    /// compositing the old wallpaper until then and the host swap lands on live video,
    /// as Apple's own extensions do. It returns on every path, including early exits,
    /// so a gated reply can never hang.
    ///
    /// A target applied before `start()` (see `PlaybackStore.follow`) takes effect right
    /// after the first frame.
    func start() async {
        await withCheckedContinuation { (firstFrame: CheckedContinuation<Void, Never>) in
            queue.async { [self] in
                defer { firstFrame.resume() }
                guard isRunning, !hasStarted, !flushInFlight else { return }
                beginPlayback(replacing: false)
            }
        }
    }

    private func makeReader(start: CMTime = .zero) -> (AVAssetReader, AVAssetReaderTrackOutput)? {
        guard let reader = try? AVAssetReader(asset: asset) else { return nil }
        reader.timeRange = CMTimeRange(start: start, duration: .positiveInfinity)
        let output = AVAssetReaderTrackOutput(track: videoTrack, outputSettings: nil)
        output.alwaysCopiesSampleData = false
        guard reader.canAdd(output) else { return nil }
        reader.add(output)
        return (reader, output)
    }

    /// The first enqueue happens with a frozen clock, after any flush has completed.
    private func beginPlayback(replacing: Bool) {
        let start = CMTime(seconds: startPosition, preferredTimescale: 60_000)
        guard let (reader, output) = makeReader(start: start), reader.startReading(),
              let first = output.copyNextSampleBuffer() else {
            recordFailure(asset.url)
            return
        }
        CMTimebaseSetTime(timebase, time: start)
        currentReader = reader
        currentOutput = output
        ptsOffset = .zero
        lastEnqueuedEnd = start
        if replacing {
            Self.setDisplayImmediately(first)
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        enqueue(first)
        CATransaction.commit()
        CATransaction.flush()
        failedURL = nil
        hasStarted = true
        CMTimebaseSetRate(timebase, rate: 1)
        if isPaused {
            holdAfterFirstFrame()
            scheduleDeepPause()
        }
        feedFromCurrentReader()
    }

    /// Re-frame the video layer to a new destination geometry (points) and backing
    /// scale, used when a display reconnects at, or switches to, a different
    /// resolution. The layer fills the root with `resizeAspectFill`, so re-framing it
    /// to the full bounds is all that's needed. Synchronous, inside an action-free
    /// flushed transaction, like the acquire path's own layer mutations.
    func resize(to destSize: CGSize, scale: CGFloat) {
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        displayLayer.frame = CGRect(origin: .zero, size: destSize)
        displayLayer.contentsScale = scale
        CATransaction.commit()
        CATransaction.flush()
        traceLog("  [resize #\(debugID)] → \(destSize) @\(scale)x")
    }

    private func recordFailure(_ url: URL) {
        failedURL = url
        failureSerial = Self.failureSerials.withLock { $0 += 1; return $0 }
    }

    /// Switch in place and retain the displayed frame until the new decoder is ready.
    /// force is used only when a different surface takes over this display's session.
    ///
    /// The track is loaded asynchronously and applied back on `queue`, so a slow file never
    /// blocks it. Each request takes a token and only the latest one is applied: rapid
    /// switches coalesce and a stale load is dropped. A load that has not finished after
    /// `loadTimeout` counts as a failure of the requested video.
    func play(_ url: URL, at position: Double, force: Bool = false) {
        queue.async { [self] in
            guard isRunning else { return }
            // Already showing or loading it, unless forced.
            guard force || (pendingURL ?? asset.url) != url else { return }
            playToken += 1
            let token = playToken
            loadTask?.cancel()
            guard force || asset.url != url else {
                // Switched back to what is showing: drop the pending load.
                pendingURL = nil; loadTask = nil
                return
            }
            pendingURL = url
            let newAsset = AVURLAsset(url: url)
            loadTask = Task.detached { [weak self] in
                let loaded = await Self.loadVideoTrack(newAsset)
                self?.queue.async { [weak self] in
                    self?.finishPlay(token: token, asset: newAsset, loaded: loaded, position: position)
                }
            }
            queue.asyncAfter(deadline: .now() + Self.loadTimeout) { [weak self] in
                // Still pending: a finished or superseded request has cleared `pendingURL` or moved the token on.
                guard let self, token == playToken, pendingURL != nil else { return }
                extensionLog("[Renderer #\(debugID)] Timed out opening \(url.lastPathComponent)")
                playToken += 1; pendingURL = nil; loadTask?.cancel(); loadTask = nil
                recordFailure(url)
            }
        }
    }

    /// Runs on `queue` when a load finishes. Ignored unless it is still the latest request.
    private func finishPlay(token: Int, asset newAsset: AVURLAsset, loaded: SendableBox<(AVAssetTrack, Double)>?, position: Double) {
        guard token == playToken, isRunning else { return }
        pendingURL = nil; loadTask = nil
        // Record the requested URL: `asset` is still the old video when this fails.
        guard let (track, length) = loaded?.value, length.isFinite, length > 0 else { recordFailure(newAsset.url); return }
        failures.presented()
        hasStarted = false
        failedURL = nil
        asset = newAsset; videoTrack = track; duration = length
        startPosition = max(0, position).truncatingRemainder(dividingBy: duration)
        restartWithCurrentAsset()
    }

    /// Tag a sample buffer so the renderer displays it immediately, replacing all
    /// previously enqueued/displayed images regardless of timestamps (per
    /// AVQueuedSampleBufferRendering docs). Used for the first frame of a switched
    /// video so the swap is instant and doesn't wait on the control timebase.
    private static func setDisplayImmediately(_ sample: CMSampleBuffer) {
        guard let attachments = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: true) else { return }
        let count = CFArrayGetCount(attachments)
        for i in 0 ..< count {
            let dict = unsafeBitCast(CFArrayGetValueAtIndex(attachments, i), to: CFMutableDictionary.self)
            CFDictionarySetValue(
                dict,
                Unmanaged.passUnretained(kCMSampleAttachmentKey_DisplayImmediately).toOpaque(),
                Unmanaged.passUnretained(kCFBooleanTrue).toOpaque(),
            )
        }
    }

    private static let loadTimeout: TimeInterval = 10

    /// Load the first video track and its duration. Awaited off `queue` and off the
    /// caller's thread, so nothing blocks while AVFoundation reads the file.
    private static func loadVideoTrack(_ asset: AVURLAsset) async -> SendableBox<(AVAssetTrack, Double)>? {
        do {
            guard let track = try await asset.loadTracks(withMediaType: .video).first else { return nil }
            return try await SendableBox(value: (track, track.load(.timeRange).duration.seconds))
        } catch {
            extensionLog("[Renderer] Cannot open video: \(error)")
            return nil
        }
    }

    /// Stop playback for good. Synchronous with the renderer queue, so no callback is
    /// mid-flight when the readers are cancelled. Must not be called on that queue.
    func stop() {
        queue.sync {
            guard isRunning else { return }
            isRunning = false
            followTask?.cancel()
            followTask = nil
            playToken += 1
            loadTask?.cancel()
            loadTask = nil
            pendingURL = nil
            cancelDeepPauseTimer()
            CMTimebaseSetRate(timebase, rate: 0)
            releaseReaders()
        }
        displayLayer.removeFromSuperlayer()
    }

    func setFollowTask(_ task: Task<Void, Never>) {
        queue.async { [self] in
            guard isRunning else { task.cancel(); return }
            followTask?.cancel()
            followTask = task
        }
    }

    // MARK: - Targets

    /// Move toward `target`. Safe from any thread; applied in order on the renderer
    /// queue, and a repeat of the current policy is ignored.
    func apply(_ target: SurfaceTarget) {
        queue.async { [self] in reconcile(to: target) }
    }

    private func reconcile(to target: SurfaceTarget) {
        guard isRunning, target.policy != currentPolicy else { return }
        currentPolicy = target.policy
        if target.policy == .paused {
            pause()
        } else {
            resume()
        }
    }

    private func pause() {
        guard !isPaused else { return }
        isPaused = true
        CMTimebaseSetRate(timebase, rate: 0.0)
        scheduleDeepPause()
    }

    private func resume() {
        guard isPaused else { return }
        isPaused = false
        cancelDeepPauseTimer()
        guard !flushInFlight else { return }
        if currentReader == nil {
            restartFromCurrentPosition()
        } else {
            CMTimebaseSetRate(timebase, rate: 1.0)
        }
    }

    /// A decoder reset after a deep pause or discontinuity stays on this clip.
    private func restartFromCurrentPosition() {
        guard hasStarted else { return }
        startPosition = clockSample().seconds.truncatingRemainder(dividingBy: duration)
        restartWithCurrentAsset()
    }

    private static let firstFrameRunway: TimeInterval = 0.25
    private func holdAfterFirstFrame() {
        let epoch = clockEpoch
        queue.asyncAfter(deadline: .now() + Self.firstFrameRunway) { [weak self] in
            guard let self, isRunning, isPaused, clockEpoch == epoch else { return }
            CMTimebaseSetRate(timebase, rate: 0)
        }
    }

    // MARK: - Deep Pause

    //
    // After a sustained pause (lock screen overnight, brightness at zero, etc.)
    // the asset reader still holds decoded buffers and the underlying video
    // decoder. Tearing them down frees memory and lets the system fully idle.
    // Resume uses the same serialized reset as switching videos.

    private static let deepPauseDelay: TimeInterval = 30

    private func scheduleDeepPause() {
        cancelDeepPauseTimer()
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + Self.deepPauseDelay)
        timer.setEventHandler { [weak self] in
            self?.enterDeepPause()
        }
        deepPauseTimer = timer
        timer.resume()
    }

    private func cancelDeepPauseTimer() {
        deepPauseTimer?.cancel()
        deepPauseTimer = nil
    }

    /// Runs on the renderer queue when the deep-pause timer fires.
    private func enterDeepPause() {
        deepPauseTimer = nil
        guard isRunning, isPaused, currentReader != nil else { return }
        releaseReaders()
        extensionLog("  [Renderer] Deep-paused — freed asset readers")
    }

    private func releaseReaders() {
        feedGeneration += 1
        renderer.stopRequestingMediaData()
        currentReader?.cancelReading()
        nextReader?.reader.cancelReading()
        currentReader = nil
        currentOutput = nil
        nextReader = nil
    }

    /// Reset in place, retaining the displayed frame. Nothing is fed during the
    /// reset, so its completion can start the latest asset without a second flush.
    private func restartWithCurrentAsset() {
        guard isRunning, !flushInFlight else { return }
        flushInFlight = true
        clockEpoch += 1
        CMTimebaseSetRate(timebase, rate: 0)
        releaseReaders()
        renderer.flush(removingDisplayedImage: false) { [weak self] in
            self?.queue.async { [weak self] in
                guard let self, isRunning else { return }
                beginPlayback(replacing: true)
                flushInFlight = false
            }
        }
    }

    /// An enqueue alone does not prove that decoding recovered.
    private func recoverOrGiveUp() {
        if failures.failed(asset.url) {
            recordFailure(asset.url)
            currentPolicy = .paused
            pause()
            return
        }
        restartFromCurrentPosition()
    }

    /// Continue the timeline gaplessly. An empty reader must not spin at EOF.
    private func swapToNextReader() {
        guard lastEnqueuedEnd > ptsOffset,
              let (reader, output) = nextReader ?? makeReader(), reader.startReading() else {
            recordFailure(asset.url)
            return
        }
        ptsOffset = lastEnqueuedEnd
        failures.presented()
        currentReader = reader
        currentOutput = output
        feedFromCurrentReader()
    }

    /// Leave AVFoundation's non-reentrant request callback before changing the
    /// reader. A switch, deep pause or stop invalidates even already queued work.
    private func endFeed(recover: Bool) {
        feedGeneration += 1
        let generation = feedGeneration
        renderer.stopRequestingMediaData()
        queue.async { [weak self] in
            guard let self, isRunning, generation == feedGeneration, !flushInFlight else { return }
            if recover {
                recoverOrGiveUp()
            } else {
                swapToNextReader()
            }
        }
    }

    private func feedFromCurrentReader() {
        nextReader = makeReader()
        let generation = feedGeneration
        renderer.requestMediaDataWhenReady(on: queue) { [weak self] in
            guard let self, isRunning, generation == feedGeneration else { return }
            if renderer.status == .failed || renderer.requiresFlushToResumeDecoding {
                endFeed(recover: true)
                return
            }
            while renderer.isReadyForMoreMediaData {
                guard let sample = currentOutput?.copyNextSampleBuffer() else {
                    if currentReader?.status == .completed {
                        endFeed(recover: false)
                    } else {
                        feedGeneration += 1
                        renderer.stopRequestingMediaData()
                        recordFailure(asset.url)
                    }
                    return
                }
                enqueue(offsetTimingForLoop(sample))
            }
        }
    }

    /// Use the maximum presentation end, including the first frame of short
    /// clips. Decode order can differ from presentation order for B-frames.
    private func enqueue(_ sample: CMSampleBuffer) {
        let pts = CMSampleBufferGetPresentationTimeStamp(sample)
        let dur = CMSampleBufferGetDuration(sample)
        if pts.isNumeric {
            let end = CMTimeAdd(pts, dur.isNumeric && dur > .zero ? dur : CMTime(value: 1, timescale: 60))
            if end.isNumeric, end > lastEnqueuedEnd {
                lastEnqueuedEnd = end
            }
        }
        renderer.enqueue(sample)
    }

    /// Offset both DTS and PTS of a sample for gapless looping.
    /// Returns the original sample unchanged for the first loop (no copy needed).
    /// For subsequent loops, creates a lightweight copy with adjusted timing
    /// (shares the underlying data buffer — only the timing metadata differs).
    private func offsetTimingForLoop(_ sample: CMSampleBuffer) -> CMSampleBuffer {
        guard ptsOffset > .zero else { return sample }

        let pts = CMSampleBufferGetPresentationTimeStamp(sample)
        let dts = CMSampleBufferGetDecodeTimeStamp(sample)
        let dur = CMSampleBufferGetDuration(sample)

        var timingInfo = CMSampleTimingInfo(
            duration: dur,
            presentationTimeStamp: pts.isValid ? CMTimeAdd(pts, ptsOffset) : pts,
            decodeTimeStamp: dts.isValid ? CMTimeAdd(dts, ptsOffset) : .invalid,
        )

        var adjusted: CMSampleBuffer?
        CMSampleBufferCreateCopyWithNewTiming(
            allocator: nil,
            sampleBuffer: sample,
            sampleTimingEntryCount: 1,
            sampleTimingArray: &timingInfo,
            sampleBufferOut: &adjusted,
        )

        return adjusted ?? sample
    }
}
