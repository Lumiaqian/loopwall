import Foundation

enum WallpaperText {
    static func string(_ key: String, fallback: String, bundle: Bundle = .main) -> String {
        bundle.localizedString(forKey: key, value: fallback, table: nil)
    }

    static func surfaceError(code: Int) -> NSError {
        let message = code == 3
            ? string("surfaceUnavailable", fallback: "无法连接壁纸画面")
            : string("surfaceCreationFailed", fallback: "无法创建壁纸画面")
        return NSError(domain: "LoopwallExtension", code: code, userInfo: [NSLocalizedDescriptionKey: message])
    }
}

extension RuntimeError {
    var localizedMessage: String {
        message(in: .main)
    }

    /// The extension speaks the system's language; the manager formats the same issue itself.
    func message(in bundle: Bundle) -> String {
        switch kind {
        case .decodeFailed:
            let format = WallpaperText.string("decodeFailed", fallback: "无法解码：%1$@（%2$@）", bundle: bundle)
            let reason = detail ?? WallpaperText.string("nativeDecodeFailed", fallback: "原生解码失败", bundle: bundle)
            return String(format: format, name ?? "", reason)
        case .noPlayableVideos:
            return WallpaperText.string("noPlayableVideos", fallback: "播放列表为空或没有可播放的视频，保留末帧", bundle: bundle)
        case .unverifiedCallers:
            let format = WallpaperText.string("unverifiedCallers", fallback: "有 %lld 次连接无法验证来源，已放行（系统接口变化？）", bundle: bundle)
            return String(format: format, count ?? 0)
        }
    }
}
