import Foundation
import IOSurface

/// These WallpaperExtensionKit boxes each contain one inline payload. Check the
/// named field before allocating: never write into an assumed offset on a new OS.
private func makeWallpaperBox(
    _ name: String,
    field: String,
    size: Int,
    alignment: Int,
    initialize: (UnsafeMutableRawPointer) -> Void,
) -> AnyObject? {
    guard let cls = objc_getClass(name) as? AnyClass,
          let ivar = class_getInstanceVariable(cls, field) else {
        extensionLog("[XPC] Missing \(name).\(field)")
        return nil
    }
    let offset = ivar_getOffset(ivar)
    guard offset >= MemoryLayout<UnsafeRawPointer>.size, offset.isMultiple(of: alignment),
          offset <= class_getInstanceSize(cls) - size,
          let instance = class_createInstance(cls, 0) else {
        extensionLog("[XPC] Cannot initialize \(name).\(field) at \(offset)")
        return nil
    }
    let object = instance as AnyObject
    initialize(Unmanaged.passUnretained(object).toOpaque().advanced(by: offset))
    return object
}

func createRemoteContextXPC(contextId: UInt32) -> AnyObject? {
    guard contextId != 0 else { return nil }
    return makeWallpaperBox(
        "WallpaperRemoteContextXPC", field: "box",
        size: MemoryLayout<UInt32>.size, alignment: MemoryLayout<UInt32>.alignment,
    ) {
        $0.storeBytes(of: contextId, as: UInt32.self)
    }
}

func createSnapshotXPC(surface: IOSurface) -> AnyObject? {
    makeWallpaperBox(
        "WallpaperSnapshotXPC", field: "rawValue",
        size: MemoryLayout<UnsafeRawPointer>.size, alignment: MemoryLayout<UnsafeRawPointer>.alignment,
    ) {
        // The box owns this reference and releases it when the snapshot dies.
        $0.storeBytes(of: Unmanaged.passRetained(surface).toOpaque(), as: UnsafeMutableRawPointer.self)
    }
}
