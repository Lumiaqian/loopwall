import AppKit
import AVFoundation
import CoreMedia
import os
import QuartzCore

/// Carries a non-Sendable value (e.g. a `CALayer`) into a `Task` without tainting the
/// closure's isolation region. `nonisolated(unsafe)` on a local isn't enough under Swift 6.2
/// region-based isolation — capturing the raw layer merges other (Sendable) captures like
/// `videoURL` into a non-Sendable region, which then trips the `sending` checker across the
/// sibling BMP-snapshot Task. Boxing makes the capture genuinely Sendable.
struct SendableBox<T>: @unchecked Sendable { let value: T }

/// Process-wide serialization for wallpaper lifecycle XPC. Every connection gets its
/// own `WallpaperXPCHandler`, but the Agent multiplexes desktop + Settings-preview +
/// thumbnail connections, so lifecycle callbacks (acquire/update/invalidate/choice
/// change) can otherwise interleave across connections. We funnel them all through ONE
/// serial queue — mirroring Apple's single `Controller`-actor `AsyncQueue` — so an
/// invalidate can't slip between the halves of an acquire.
enum Lifecycle {
    static let queue = DispatchQueue(label: "local.lumiaqian.loopwall.lifecycle")

    /// Pending per-surface teardown timers. Touched only on `queue`.
    nonisolated(unsafe) static var teardownTimers: [SurfaceKey: DispatchWorkItem] = [:]

    /// Grace between an invalidate of a display's LIVE wallpaper and actually tearing it
    /// down. A re-acquire (display woke / switched) cancels it; only a display that stays
    /// gone (asleep/removed) lets it fire. Short enough to save power promptly, long enough
    /// to ride out a brief sleep/wake flicker.
    static let teardownGrace: TimeInterval = 15.0
}

/// Arm (or re-arm) the teardown timer for a surface that was invalidated.
/// Must be called on `Lifecycle.queue`.
private func scheduleTeardown(for key: SurfaceKey) {
    Lifecycle.teardownTimers[key]?.cancel()
    let item = DispatchWorkItem {
        Lifecycle.teardownTimers[key] = nil
        let torn = SurfaceRegistry.shared.tearDown(key)
        if torn {
            PlaybackStore.post(.surfaceRemoved(key))
        }
        extensionLog("  [teardown] grace fired for \(key) → \(torn ? "stopped renderer + invalidated CAContext" : "nothing to tear down")")
    }
    Lifecycle.teardownTimers[key] = item
    Lifecycle.queue.asyncAfter(deadline: .now() + Lifecycle.teardownGrace, execute: item)
}

/// Cancel a surface's pending teardown because it was re-acquired.
/// Must be called on `Lifecycle.queue`.
private func cancelTeardown(for key: SurfaceKey) {
    if let item = Lifecycle.teardownTimers.removeValue(forKey: key) {
        item.cancel()
        extensionLog("  [teardown] cancelled pending teardown for \(key) (re-acquired)")
    }
}

/// Only the system presentation destination crosses this private API boundary.
private struct AcquisitionDestination {
    var size = CGSize(width: 2_560, height: 1_440)
    var scale: CGFloat = 2
    var displayID: UInt32?
    var isPreview = false
    var cacheDirectory: URL?

    init(_ request: Any?) {
        guard let request = request as? NSObject else { return }
        for child in Mirror(reflecting: request).children {
            for property in Mirror(reflecting: child.value).children {
                switch property.label {
                case "destination":
                    for value in Mirror(reflecting: property.value).children {
                        switch value.label {
                        case "size": if let value = value.value as? CGSize {
                                size = value
                            }
                        case "scaleFactor": if let value = value.value as? CGFloat {
                                scale = value
                            }
                        case "directDisplayID": displayID = value.value as? UInt32
                        default: break
                        }
                    }
                case "isPreview": isPreview = property.value as? Bool ?? false
                case "cacheDirectory": cacheDirectory = property.value as? URL
                default: break
                }
            }
        }
    }
}

final class WallpaperXPCHandler: NSObject, WallpaperExtensionXPCProtocol {
    /// Proxy to call methods on WallpaperAgent (ping, invalidateSnapshots, etc.).
    /// Lock-backed: it's assigned in `accept(connection:)` and nilled from the
    /// invalidation queue, while XPC callbacks read it from the message queue.
    /// The proxy existential isn't Sendable, so this uses a plain `NSLock` around
    /// `nonisolated(unsafe)` storage rather than `OSAllocatedUnfairLock` (whose
    /// `withLock` body is `@Sendable` and would reject the non-Sendable value).
    private let agentProxyLock = NSLock()
    private nonisolated(unsafe) var _agentProxy: (any WallpaperExtensionProxyXPCProtocol)?
    var agentProxy: (any WallpaperExtensionProxyXPCProtocol)? {
        get { agentProxyLock.lock(); defer { agentProxyLock.unlock() }; return _agentProxy }
        set { agentProxyLock.lock(); defer { agentProxyLock.unlock() }; _agentProxy = newValue }
    }

    /// PID of the peer on this connection (WallpaperAgent vs. Settings preview vs.
    /// the thumbnail service), set in `accept(connection:)`. Logged so acquire and
    /// invalidation can be attributed to a specific connection.
    var connectionPID: Int32 = -1

    /// Only a connection with one unambiguous anonymous destination can
    /// address that fallback surface without a WallpaperID.
    private let connectionID = UUID()

    /// Whether any exported method has been invoked on this connection. Read by the
    /// invalidationHandler: a connection that is accepted and invalidated without ever
    /// serving a method is "empty" — the WallpaperAgent spiral-of-death signal
    /// (see SpiralRecovery). Set synchronously at each method's entry, before any queue hop.
    private let servedMethod = OSAllocatedUnfairLock(initialState: false)
    var didServeMethod: Bool {
        servedMethod.withLock { $0 }
    }

    /// Mark this connection as healthy (a real method arrived) and clear any spiral run.
    /// Call first thing in every exported entry point.
    private func markServed() {
        servedMethod.withLock { $0 = true }
        SpiralRecovery.noteHealthyConnection()
    }

    // MARK: - Lifecycle

    /// Stable per-display surface UUID for the rare acquire that carries no WallpaperID — so
    /// such acquires still collapse to one context per display (old behavior) instead of
    /// minting a fresh context each time. Encodes the displayID into a fixed UUID layout.
    static func fallbackSurfaceUUID(forDisplay displayID: UInt32, isPreview: Bool) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-%04x-%012x", isPreview ? 1 : 0, displayID))
            ?? UUID(uuid: (0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0))
    }

    func acquire(withId id: Any?, request: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        markServed()
        nonisolated(unsafe) let unsafeRequest = request
        nonisolated(unsafe) let unsafeID = id
        nonisolated(unsafe) let handler = self
        Lifecycle.queue.async { handler.acquireBody(id: unsafeID, request: unsafeRequest, reply: reply) }
    }

    private func acquireBody(id: Any?, request: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        traceLog("=== ACQUIRE ===")

        var destination = AcquisitionDestination(request)
        let displayID = destination.displayID
        let isPreview = destination.isPreview
        guard GeometryVerdict.usable(size: destination.size, scale: destination.scale) else {
            reply(nil, WallpaperText.surfaceError(code: 4))
            return
        }
        if let cache = destination.cacheDirectory {
            SurfaceRegistry.shared.cacheDirectoryURL = cache
        }

        // Resolve login-time scale mismatches before publishing any geometry.
        if !isPreview, let displayID, let display = DisplayGeometry(displayID: displayID),
           case let .reframe(size, scale) = GeometryVerdict.decide(
               laidOutSize: destination.size, laidOutScale: destination.scale, displaySize: display.size, displayScale: display.scale,
           ) {
            destination.size = size
            destination.scale = scale
        }
        let selection = PlaylistController.shared.selection(displayID: displayID ?? 0, preview: isPreview)
        let displayID0 = displayID ?? 0
        let uuid = extractWallpaperUUID(fromID: id)
        let surfaceUUID = uuid ?? Self.fallbackSurfaceUUID(forDisplay: displayID0, isPreview: isPreview)
        let key = SurfaceKey(displayID: displayID0, surfaceUUID: surfaceUUID, isPreview: isPreview)
        let registry = SurfaceRegistry.shared
        if let existing = registry.surface(for: key) {
            guard let replyObj = createRemoteContextXPC(contextId: existing.contextId) else {
                reply(nil, WallpaperText.surfaceError(code: 3))
                return
            }
            activate(key, destination: destination, anonymous: uuid == nil)
            if let resized = registry.updateGeometryIfChanged(destSize: destination.size, scaleFactor: destination.scale, for: key) {
                layOutSurface(resized, destSize: destination.size, scaleFactor: destination.scale)
            }
            reply(replyObj, nil)
            guard existing.renderer == nil, let selection,
                  let url = VideoLibrary.shared.videoURL(for: selection.videoID) else { return }
            registry.startRenderer(
                for: key, root: existing.rootLayer, url: url, progress: selection,
                still: loadCachedSnapshotImage(forChoice: selection.videoID),
            )
            cacheSnapshot(url, videoID: selection.videoID, destination: destination)
            return
        }

        createSurface(key, destination: destination, selection: selection, anonymous: uuid == nil, reply: reply)
    }

    private func createSurface(
        _ key: SurfaceKey,
        destination: AcquisitionDestination,
        selection: DisplayProgress?,
        anonymous: Bool,
        reply: @escaping @Sendable (Any?, (any Error)?) -> Void,
    ) {
        let registry = SurfaceRegistry.shared
        let renderChoice = selection?.videoID
        let videoURL = renderChoice.flatMap { VideoLibrary.shared.videoURL(for: $0) }
        let cachedStill = renderChoice.flatMap { loadCachedSnapshotImage(forChoice: $0) }
        guard let (caContext, rootLayer) = makeRootContext(destination: destination, cachedStill: cachedStill, reply: reply) else {
            return
        }
        let contextId = caContext.contextId
        guard let replyObj = createRemoteContextXPC(contextId: contextId) else {
            invalidateRemoteContext(caContext)
            reply(nil, WallpaperText.surfaceError(code: 3))
            return
        }

        // Install the surface now (renderer added async) so a concurrent acquire for the
        // same surface reuses this context instead of creating another.
        registry.install(
            HostedSurface(
                caContext: caContext, contextId: contextId, rootLayer: rootLayer, renderer: nil,
                displayID: destination.displayID, isPreview: destination.isPreview, destSize: destination.size, scaleFactor: destination.scale,
            ),
            for: key,
        )
        activate(key, destination: destination, anonymous: anonymous)

        guard let videoURL, let selection else {
            addGradientFallback(to: rootLayer, frame: rootLayer.bounds, scaleFactor: rootLayer.contentsScale)
            reply(replyObj, nil)
            return
        }

        // On a cold start a seeded IOSurface is enough. During a switch the agent
        // can hold the old surface until the new renderer delivers its first frame.
        let coldStart = !registry.hasLiveRenderer(onDisplay: key.displayID, isPreview: key.isPreview)
        let boxedReply = SendableBox(value: replyObj)
        registry.startRenderer(
            for: key, root: rootLayer, url: videoURL, progress: selection, still: cachedStill, coldStart: coldStart,
        ) { live in
            if live {
                reply(boxedReply.value, nil)
            } else {
                reply(nil, WallpaperText.surfaceError(code: 4))
            }
        }
        cacheSnapshot(videoURL, videoID: selection.videoID, destination: destination)
    }

    /// Only a successfully constructed reply may cancel teardown or move a UUID.
    private func activate(_ key: SurfaceKey, destination: AcquisitionDestination, anonymous: Bool) {
        if let previous = SurfaceRegistry.shared.register(key, anonymousOwner: anonymous ? connectionID : nil), previous != key {
            PlaybackStore.post(.surfaceInvalidated(previous))
            scheduleTeardown(for: previous)
        }
        cancelTeardown(for: key)
        PlaybackStore.post(.surfaceAcquired(key, displayID: destination.displayID, role: destination.isPreview ? .preview : .desktop, choice: playlistChoiceID))
    }

    private func cacheSnapshot(_ url: URL, videoID: String, destination: AcquisitionDestination) {
        let w = Int(destination.size.width * destination.scale)
        let h = Int(destination.size.height * destination.scale)
        Task { await writeBMPSnapshot(videoURL: url, videoID: videoID, displayPixelWidth: w, displayPixelHeight: h) }
    }

    /// CREATE step 1: the remote CAContext and its root layer (seeded with the cached still).
    /// Replies with an error and returns nil if the context can't be made.
    private func makeRootContext(
        destination: AcquisitionDestination,
        cachedStill: CGImage?,
        reply: @escaping @Sendable (Any?, (any Error)?) -> Void,
    ) -> (CAContext, CALayer)? {
        var contextOptions: [String: Any] = [:]
        if let did = destination.displayID {
            contextOptions["displayId"] = did
        }
        let caContextRaw: Any? = contextOptions.isEmpty
            ? CAContext.remoteContext()
            : CAContext.perform(NSSelectorFromString("remoteContextWithOptions:"), with: contextOptions)?.takeUnretainedValue()
        guard let caContext = caContextRaw as? CAContext, caContext.contextId != 0 else {
            extensionLog("  ERROR: remote CAContext creation failed — failing acquire")
            reply(nil, WallpaperText.surfaceError(code: 4))
            return nil
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        let layerFrame = CGRect(origin: .zero, size: destination.size)
        let rootLayer = CALayer()
        rootLayer.frame = layerFrame
        rootLayer.contentsScale = destination.scale
        rootLayer.contentsGravity = .resizeAspectFill
        if let cachedStill {
            rootLayer.contents = cachedStill
        }
        caContext.layer = rootLayer
        CATransaction.commit()
        CATransaction.flush()
        return (caContext, rootLayer)
    }

    /// CREATE fallback: no video file, so show a static solid gradient.
    private func addGradientFallback(to rootLayer: CALayer, frame: CGRect, scaleFactor: CGFloat) {
        let gradientLayer = CAGradientLayer()
        gradientLayer.colors = [
            CGColor(red: 0.2, green: 0.0, blue: 0.5, alpha: 1.0),
            CGColor(red: 0.0, green: 0.3, blue: 0.7, alpha: 1.0),
            CGColor(red: 0.0, green: 0.6, blue: 0.4, alpha: 1.0),
        ]
        gradientLayer.startPoint = CGPoint(x: 0, y: 0)
        gradientLayer.endPoint = CGPoint(x: 1, y: 1)
        gradientLayer.frame = frame
        gradientLayer.contentsScale = scaleFactor
        CATransaction.begin(); CATransaction.setDisableActions(true)
        rootLayer.addSublayer(gradientLayer)
        CATransaction.commit(); CATransaction.flush()
    }

    private func resolvedKey(_ id: Any?) -> SurfaceKey? {
        let registry = SurfaceRegistry.shared
        if let uuid = extractWallpaperUUID(fromID: id) {
            return registry.key(forWallpaperID: uuid)
        }
        return registry.anonymousKey(for: connectionID)
    }

    func update(withId id: Any?, request: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        markServed()
        nonisolated(unsafe) let unsafeRequest = request
        nonisolated(unsafe) let unsafeID = id
        nonisolated(unsafe) let handler = self
        Lifecycle.queue.async { handler.updateBody(id: unsafeID, request: unsafeRequest, reply: reply) }
    }

    private func updateBody(id: Any?, request: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        // Read the enum cases through Mirror rather than a stringified description,
        // whose format changes silently. A field that can't be found reads as the
        // benign desktop-active value.
        var mode = PresentationMode.default
        var activity = ActivityState.active
        if let request {
            if let value = mirrorFindProperty("presentationMode", in: request) {
                mode = PresentationMode(caseName: enumCaseName(value))
            }
            if let value = mirrorFindProperty("activityState", in: request) {
                activity = ActivityState(caseName: enumCaseName(value))
            }
        }

        if let key = resolvedKey(id) {
            PlaybackStore.post(.agentUpdate(key, mode: mode, activity: activity))
            traceLog("=== UPDATE (pid \(connectionPID)) === \(key) mode: \(mode), activity: \(activity)")
        }
        reply(nil)
    }

    func invalidate(withId id: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        markServed()
        nonisolated(unsafe) let unsafeID = id
        nonisolated(unsafe) let handler = self
        Lifecycle.queue.async { handler.invalidateBody(id: unsafeID, reply: reply) }
    }

    private func invalidateBody(id: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        // Per-surface teardown after a short grace, resolved through the WallpaperID UUID
        // learned at acquire. A re-acquire of the same UUID (display sleep/wake, a quick
        // Space revisit) cancels it. Scoped to one surface, it can never black out another
        // Space, and a superseded UUID cleans up its own context instead of leaking it.
        let registry = SurfaceRegistry.shared
        guard let key = resolvedKey(id) else { reply(nil); return }
        PlaylistController.shared.checkpoint()
        PlaybackStore.post(.surfaceInvalidated(key))
        registry.forget(wallpaperID: key.surfaceUUID)
        scheduleTeardown(for: key)
        extensionLog("=== INVALIDATE === \(key) → tear down in \(Lifecycle.teardownGrace)s unless re-acquired")
        reply(nil)
    }

    func snapshot(withId id: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        markServed()
        let registry = SurfaceRegistry.shared
        let surface = extractWallpaperUUID(fromID: id).flatMap { registry.surface(forWallpaperID: $0) }
        let sample = surface?.renderer?.clockSample()
        guard let url = sample?.url ?? VideoLibrary.shared.firstAvailableURL() else { reply(nil, nil); return }
        let time = sample.map { CMTime(seconds: $0.seconds, preferredTimescale: 60_000) }
        let displayPixels = surface.map {
            CGSize(width: $0.destSize.width * $0.scaleFactor, height: $0.destSize.height * $0.scaleFactor)
        }
        Task { await reply(createSnapshotViaRuntime(videoURL: url, currentTime: time, displayPixels: displayPixels), nil) }
    }

    // MARK: - Settings

    func provideSettingsViewModels(withContentTypes _: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        markServed()
        traceLog("=== PROVIDE SETTINGS VIEW MODELS ===")

        Task {
            if let result = await buildSettingsViewModelsXPC() {
                traceLog("  [Settings] Remapped to \(NSStringFromClass(type(of: result as AnyObject)))")
                reply(result, nil)
            } else {
                traceLog("  [Settings] Build failed, using empty fallback")
                reply(makeEmptyGroupsResponse(), nil)
            }
        }
    }

    // MARK: - Choices

    func addChoiceRequest(withChoiceRequest _: Any?, onBehalfOfProcess _: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        markServed()
        traceLog("=== ADD CHOICE REQUEST ===")
        reply(nil, nil)
    }

    /// WallpaperAgent routes a removal request by its case (image, folder, color,
    /// screensaver, Photos) to Apple's own providers, so none reaches a third-party
    /// extension. Video tiles are deleted through `removeDownload(for:)` instead.
    func removeChoiceRequest(withChoiceRequest _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        markServed()
        extensionLog("=== REMOVE CHOICE REQUEST === (not routed to third-party providers; ignored)")
        reply(nil)
    }

    func selectedChoicesDidChange(for id: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        markServed()
        nonisolated(unsafe) let unsafeID = id
        nonisolated(unsafe) let handler = self
        Lifecycle.queue.async { handler.selectedChoicesDidChangeBody(id: unsafeID, reply: reply) }
    }

    /// The agent sends this to Aerials but not to third-party providers on macOS 27;
    /// the acquire that follows a pick is what carries the choice. Refresh snapshots
    /// so the picker re-fetches the new video's still.
    private func selectedChoicesDidChangeBody(id _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        extensionLog("=== SELECTED CHOICES DID CHANGE ===")
        agentProxy?.invalidateSnapshots { error in
            if let error {
                extensionLog("  [Choice] invalidateSnapshots error: \(error)")
            }
        }
        reply(nil)
    }

    func invokeContextMenuAction(withMenuItemID menuItemID: Any?, groupItemID _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        let identifier = (menuItemID as? String) ?? String(describing: menuItemID ?? "nil")
        extensionLog("=== CONTEXT MENU ACTION === identifier: \(identifier)")

        let urlByAction = [
            "add-video": "loopwall://add-video",
            "manage-library": "loopwall://library",
        ]
        if let urlString = urlByAction[identifier], let url = URL(string: urlString) {
            extensionLog("  Launching companion app via NSWorkspace: \(urlString)")
            let opened = NSWorkspace.shared.open(url)
            traceLog("  NSWorkspace.open = \(opened)")
        }

        reply(nil)
    }

    // MARK: - Downloads

    func isChoiceDownloaded(with _: Any?, reply: @escaping @Sendable (NSNumber?, (any Error)?) -> Void) {
        markServed()
        traceLog("isChoiceDownloaded")
        reply(NSNumber(value: true), nil)
    }

    func download(withChoiceID _: Any?, reply: ((any Error)?) -> Void) -> Any? {
        traceLog("download")
        reply(nil)
        return nil
    }

    func pauseDownload(for _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        reply(nil)
    }

    func cancelDownload(for _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        reply(nil)
    }

    func resumeDownload(for _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        reply(nil)
    }

    func removeDownload(for _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        // This provider has one non-disposable playlist; only the Go app deletes media.
        reply(nil)
    }

    // MARK: - Migration

    func migrateSelectedChoice(for _: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        traceLog("migrateSelectedChoice")
        reply(nil, nil)
    }

    func migrate(from _: Any?, to _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        traceLog("migrate")
        reply(nil)
    }

    // MARK: - Shuffle

    func skipShuffledContent(withId _: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        markServed()
        reply(nil)
    }

    func canSkipShuffledContent(withId _: Any?, reply: @escaping @Sendable (Bool, (any Error)?) -> Void) {
        traceLog("canSkipShuffledContent")
        reply(false, nil)
    }

    // MARK: - Debug & Notifications

    func handleDebugRequest(for _: Any?, reply: @escaping @Sendable (Any?, (any Error)?) -> Void) {
        traceLog("handleDebugRequest")
        reply(nil, nil)
    }

    func handleNotification(withNamed name: Any?, reply: @escaping @Sendable ((any Error)?) -> Void) {
        traceLog("handleNotification(\(name ?? "nil"))")
        reply(nil)
    }
}

/// Recursively search a value's `Mirror` for a stored property with the given
/// label, to a shallow depth. Robust to the XPC wrapper nesting, unlike scanning
/// a stringified description.
private func mirrorFindProperty(_ label: String, in value: Any, depth: Int = 0) -> Any? {
    guard depth < 6 else { return nil }
    for child in Mirror(reflecting: value).children {
        if child.label == label {
            return child.value
        }
        if let found = mirrorFindProperty(label, in: child.value, depth: depth + 1) {
            return found
        }
    }
    return nil
}

/// Extract an enum case name from a value: `.idle` → `"idle"`,
/// `.suspended(reason)` → `"suspended"`. Falls back to `String(describing:)` for
/// non-enums or payload-less cases (whose description is already the case name).
private func enumCaseName(_ value: Any) -> String {
    let mirror = Mirror(reflecting: value)
    if mirror.displayStyle == .enum, let label = mirror.children.first?.label {
        return label
    }
    return String(describing: value)
}
