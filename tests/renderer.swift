import AVFoundation
import Foundation

// Keep test diagnostics out of the user's extension log.
func extensionLog(_ message: String) { print(message) }
func traceLog(_: @autoclosure () -> String) {}

@main
struct RendererTest {
    @MainActor
    static func main() async throws {
        let first = URL(fileURLWithPath: CommandLine.arguments[1]).standardizedFileURL
        let second = URL(fileURLWithPath: CommandLine.arguments[2]).standardizedFileURL
        precondition(first != second)
        let root = CALayer()
        root.frame = CGRect(x: 0, y: 0, width: 1_920, height: 1_080)
        let renderer = try await VideoRenderer.create(rootLayer: root, videoURL: first)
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
