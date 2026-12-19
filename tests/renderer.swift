import AVFoundation
import Foundation

/// Keep test diagnostics out of the user's extension log.
func extensionLog(_ message: String) {
    print(message)
}
func traceLog(_: @autoclosure () -> String) {}

@main
struct RendererTest {
    @MainActor
    private static func testWallpaperBoxes(_ url: URL) async {
        let framework = "/System/Library/PrivateFrameworks/WallpaperExtensionKit.framework/WallpaperExtensionKit"
        precondition(dlopen(framework, RTLD_LAZY) != nil)
        precondition(createRemoteContextXPC(contextId: 0) == nil)
        guard let context = CAContext.remoteContext() as? CAContext else { fatalError("Cannot create an unhosted context") }
        context.layer = CALayer()
        precondition(createRemoteContextXPC(contextId: context.contextId) != nil)
        invalidateRemoteContext(context)
        let snapshot = await createSnapshotViaRuntime(videoURL: url, displayPixels: CGSize(width: 640, height: 360))
        precondition(snapshot != nil)
        print("PASS: unhosted context and IOSurface snapshot on this OS")
    }

    private static func testSurfaceRetirement(_ url: URL) async {
        let registry = SurfaceRegistry.shared
        let key = SurfaceKey(displayID: 7, surfaceUUID: UUID())
        let old = HostedSurface(
            caContext: NSObject(), contextId: 10, rootLayer: CALayer(), renderer: nil, displayID: 7,
            isPreview: false, destSize: CGSize(width: 640, height: 360), scaleFactor: 1,
        )
        let replacement = HostedSurface(
            caContext: NSObject(), contextId: 11, rootLayer: CALayer(), renderer: nil, displayID: 7,
            isPreview: false, destSize: old.destSize, scaleFactor: 2,
        )
        let live = await withCheckedContinuation { continuation in
            Lifecycle.queue.async {
                registry.install(old, for: key)
                _ = registry.register(key)
                let progress = DisplayProgress(displayKey: "test", videoID: "sample")
                registry.startRenderer(for: key, root: old.rootLayer, url: url, progress: progress) {
                    continuation.resume(returning: $0)
                }
                registry.forget(wallpaperID: key.surfaceUUID)
                precondition(registry.tearDown(key))
                registry.install(replacement, for: key)
                let formerOwner = UUID(), owner = UUID()
                _ = registry.register(key, anonymousOwner: formerOwner)
                _ = registry.register(key, anonymousOwner: owner)
                precondition(registry.anonymousKey(for: formerOwner) == nil && registry.anonymousKey(for: owner) == key)
                precondition(!registry.tearDown(key))
            }
        }
        precondition(!live && old.rootLayer.sublayers?.isEmpty != false)
        precondition(registry.surface(forWallpaperID: key.surfaceUUID)?.contextId == 11)
        precondition(replacement.rootLayer.sublayers?.isEmpty != false)
        Lifecycle.queue.sync {
            registry.forget(wallpaperID: key.surfaceUUID)
            precondition(registry.tearDown(key) && !registry.tearDown(key))
        }
        print("PASS: a delayed acquire cannot publish a retired context or modify its replacement")
    }

    @MainActor
    static func main() async throws {
        let first = URL(fileURLWithPath: CommandLine.arguments[1]).standardizedFileURL
        let second = URL(fileURLWithPath: CommandLine.arguments[2]).standardizedFileURL
        precondition(first != second)
        await testWallpaperBoxes(first)
        await testSurfaceRetirement(first)
        precondition(WallpaperXPCHandler.fallbackSurfaceUUID(forDisplay: 7, isPreview: true) != WallpaperXPCHandler.fallbackSurfaceUUID(forDisplay: 7, isPreview: false))
        let root = CALayer()
        root.frame = CGRect(x: 0, y: 0, width: 1_920, height: 1_080)
        let renderer = try await VideoRenderer.create(videoURL: first)
        renderer.attach(to: root)
        let surface = HostedSurface(
            caContext: NSObject(), contextId: 9, rootLayer: root, renderer: renderer,
            displayID: 7, isPreview: false, destSize: root.bounds.size, scaleFactor: 1,
        )
        layOutSurface(surface, destSize: CGSize(width: 960, height: 540), scaleFactor: 2)
        precondition(renderer.displayLayer.frame == root.bounds && renderer.displayLayer.contentsScale == 2)
        await renderer.start()
        try await Task.sleep(for: .milliseconds(450))
        let initial = renderer.clockSample()
        precondition(initial.ready && initial.seconds > 0 && initial.failedURL == nil)
        for index in 0 ..< 60 {
            renderer.play(index.isMultiple(of: 2) ? second : first, at: 0, force: true)
            try await Task.sleep(for: .milliseconds(15))
        }
        renderer.play(second, at: 0, force: true)
        try await Task.sleep(for: .seconds(1))
        let switched = renderer.clockSample()
        precondition(switched.ready && switched.url == second && switched.failureSerial == 0 && switched.seconds > 0)
        precondition(switched.epoch > initial.epoch)

        renderer.apply(.paused)
        try await Task.sleep(for: .milliseconds(400))
        let held = renderer.clockSample()
        try await Task.sleep(for: .milliseconds(400))
        precondition(renderer.clockSample().seconds == held.seconds)
        renderer.apply(SurfaceTarget(policy: .full))
        try await Task.sleep(for: .milliseconds(400))
        precondition(renderer.clockSample().seconds > held.seconds)

        renderer.play(first, at: 0, force: true)
        renderer.stop()
        let stopped = renderer.clockSample()
        renderer.apply(SurfaceTarget(policy: .full))
        renderer.play(first, at: 0, force: true)
        await renderer.start()
        try await Task.sleep(for: .milliseconds(400))
        let final = renderer.clockSample()
        precondition(!final.ready && final.epoch == stopped.epoch && final.seconds == stopped.seconds)
        precondition(root.sublayers?.isEmpty != false)
        print("PASS: rapid video switches, pause, resume and terminal stop")
    }
}
