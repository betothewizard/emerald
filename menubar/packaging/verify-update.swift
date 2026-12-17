// Check the release metadata and DMG with the same public key shipped in the app.
import CryptoKit
import Foundation

func file(_ path: String) throws -> Data {
    try Data(contentsOf: URL(fileURLWithPath: path))
}

struct Info: Decodable {
    let CFBundleIdentifier, CFBundleVersion, CFBundleShortVersionString, SUPublicEDKey: String
}

let info = try PropertyListDecoder().decode(Info.self, from: file("menubar/Info.plist"))
let version = info.CFBundleShortVersionString
let name = "emerald-\(version)-arm64.dmg"
let url = "https://github.com/betothewizard/emerald/releases/download/v\(version)/\(name)"
let xml = try XMLDocument(data: file(CommandLine.arguments[1]))
let namespace = "http://www.andymatuschak.org/xml-namespaces/sparkle"
let archive = try file(CommandLine.arguments[2])

guard let channel = xml.rootElement()?.elements(forName: "channel").first,
      channel.elements(forLocalName: "bundleIdentifier", uri: namespace).first?.stringValue == info.CFBundleIdentifier,
      channel.elements(forName: "item").count == 1,
      let item = channel.elements(forName: "item").first,
      item.elements(forLocalName: "version", uri: namespace).first?.stringValue == info.CFBundleVersion,
      item.elements(forLocalName: "shortVersionString", uri: namespace).first?.stringValue == version,
      let enclosure = item.elements(forName: "enclosure").first,
      enclosure.attribute(forName: "url")?.stringValue == url,
      enclosure.attribute(forName: "length")?.stringValue == String(archive.count),
      let encoded = enclosure.attribute(forLocalName: "edSignature", uri: namespace)?.stringValue,
      let signature = Data(base64Encoded: encoded),
      let publicKey = Data(base64Encoded: info.SUPublicEDKey),
      try Curve25519.Signing.PublicKey(rawRepresentation: publicKey)
          .isValidSignature(signature, for: archive)
else {
    fputs("The appcast metadata or DMG signature is invalid.\n", stderr)
    exit(1)
}
