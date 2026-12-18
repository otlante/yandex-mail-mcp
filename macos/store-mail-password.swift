import Foundation
import Security

guard CommandLine.arguments.count == 3 else { exit(64) }

let item: [String: Any] = [
    kSecClass as String: kSecClassGenericPassword,
    kSecAttrService as String: "t3-mcp-email-yandex",
    kSecAttrAccount as String: CommandLine.arguments[2],
]
let status: OSStatus
switch CommandLine.arguments[1] {
case "store":
    let password = FileHandle.standardInput.readDataToEndOfFile()
    guard !password.isEmpty else { exit(65) }
    var attributes = item
    attributes[kSecValueData as String] = password
    status = SecItemAdd(attributes as CFDictionary, nil)
case "read":
    var query = item
    query[kSecReturnData as String] = true
    var result: CFTypeRef?
    status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecSuccess, let password = result as? Data {
        FileHandle.standardOutput.write(password)
    }
default:
    exit(64)
}
guard status == errSecSuccess else {
    FileHandle.standardError.write(Data("Keychain status: \(status)\n".utf8))
    exit(1)
}
