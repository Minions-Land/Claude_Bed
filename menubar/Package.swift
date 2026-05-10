// swift-tools-version:5.9
import PackageDescription

let package = Package(
  name: "ClaudeBedMenubar",
  platforms: [.macOS(.v12)],
  targets: [
    .executableTarget(name: "ClaudeBedMenubar", path: "Sources/ClaudeBedMenubar")
  ]
)
