// DelistNet for macOS: menu bar app that runs netmode-core and manages the HTTPS proxy.
import AppKit

let port = "8080"
let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
    .appendingPathComponent("DelistNet")
let backupURL = support.appendingPathComponent("proxy-backup.json")

@discardableResult
func networksetup(_ args: [String]) -> (ok: Bool, out: String) {
    let p = Process(), pipe = Pipe()
    p.executableURL = URL(fileURLWithPath: "/usr/sbin/networksetup")
    p.arguments = args
    p.standardOutput = pipe
    p.standardError = pipe
    do { try p.run() } catch { return (false, "\(error)") }
    let data = pipe.fileHandleForReading.readDataToEndOfFile()
    p.waitUntilExit()
    return (p.terminationStatus == 0, String(data: data, encoding: .utf8) ?? "")
}

struct Saved: Codable { var service, server, port: String; var enabled: Bool }

func services() -> [String] {
    networksetup(["-listallnetworkservices"]).out.split(separator: "\n").dropFirst()
        .map(String.init).filter { !$0.hasPrefix("*") }
}

func current(_ s: String) -> Saved {
    var v: [String: String] = [:]
    for line in networksetup(["-getsecurewebproxy", s]).out.split(separator: "\n") {
        let kv = line.split(separator: ":", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
        if kv.count == 2 { v[kv[0]] = kv[1] }
    }
    return Saved(service: s, server: v["Server"] ?? "", port: v["Port"] ?? "0", enabled: v["Enabled"] == "Yes")
}

// Restores only the services still pointing at us, so newer user changes survive.
func restoreProxy() {
    guard let data = try? Data(contentsOf: backupURL),
          let saved = try? JSONDecoder().decode([Saved].self, from: data) else { return }
    var allOK = true
    for s in saved {
        let now = current(s.service)
        if now.server != "127.0.0.1" || now.port != port { continue }
        if !s.server.isEmpty {
            allOK = networksetup(["-setsecurewebproxy", s.service, s.server, s.port]).ok && allOK
        }
        allOK = networksetup(["-setsecurewebproxystate", s.service, s.enabled ? "on" : "off"]).ok && allOK
    }
    if allOK { try? FileManager.default.removeItem(at: backupURL) }
}

func applyProxy() -> Bool {
    restoreProxy()
    let saved = services().map(current)
    guard !saved.isEmpty else { return false }
    do {
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
        try JSONEncoder().encode(saved).write(to: backupURL, options: .atomic)
    } catch { return false }
    var any = false
    for s in saved where networksetup(["-setsecurewebproxy", s.service, "127.0.0.1", port]).ok { any = true }
    return any
}

class App: NSObject, NSApplicationDelegate {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    var core: Process?
    var mode = UserDefaults.standard.string(forKey: "mode") ?? "doh"
    var signals: [DispatchSourceSignal] = []

    func applicationDidFinishLaunching(_ n: Notification) {
        restoreProxy() // crash recovery
        for sig in [SIGTERM, SIGINT] {
            signal(sig, SIG_IGN)
            let src = DispatchSource.makeSignalSource(signal: sig, queue: .main)
            src.setEventHandler { NSApp.terminate(nil) }
            src.resume()
            signals.append(src)
        }
        refresh()
    }

    func applicationWillTerminate(_ n: Notification) { disconnect() }

    func refresh() {
        item.button?.title = core == nil ? "NET ○" : "NET ●"
        let menu = NSMenu()
        menu.addItem(withTitle: core == nil ? "Not connected" : "Connected · \(mode)", action: nil, keyEquivalent: "")
        add(menu, core == nil ? "Connect" : "Disconnect", #selector(toggle))
        menu.addItem(.separator())
        for (id, name) in [("doh", "DoH"), ("split", "SNI Split"), ("ech", "ECH")] {
            let m = add(menu, name, #selector(pick(_:)))
            m.representedObject = id
            m.state = id == mode ? .on : .off
        }
        menu.addItem(.separator())
        add(menu, "Check for updates", #selector(updates))
        add(menu, "Quit DelistNet", #selector(quit))
        item.menu = menu
    }

    @discardableResult
    func add(_ menu: NSMenu, _ title: String, _ action: Selector) -> NSMenuItem {
        let m = menu.addItem(withTitle: title, action: action, keyEquivalent: "")
        m.target = self
        return m
    }

    func connect() {
        let p = Process()
        p.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/netmode-core")
        p.arguments = ["--mode", mode, "--listen", "127.0.0.1:\(port)", "--no-update-check"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { [weak self] dead in
            DispatchQueue.main.async {
                guard let self = self, self.core === dead else { return }
                self.core = nil
                restoreProxy()
                self.refresh()
                self.alert("The proxy engine stopped. Is port \(port) already in use?")
            }
        }
        do { try p.run() } catch { return alert("Could not start the engine: \(error)") }
        core = p
        // Give the engine a moment to fail (e.g. port in use) before touching the system proxy.
        Thread.sleep(forTimeInterval: 0.7)
        guard p.isRunning else { return }
        if !applyProxy() {
            disconnect()
            alert("Could not set the system proxy. An administrator account may be required.")
        }
        refresh()
    }

    func disconnect() {
        let p = core
        core = nil
        restoreProxy()
        p?.terminate()
        refresh()
    }

    func alert(_ text: String) {
        NSApp.activate(ignoringOtherApps: true)
        let a = NSAlert()
        a.messageText = "DelistNet"
        a.informativeText = text
        a.runModal()
    }

    @objc func toggle() { if core == nil { connect() } else { disconnect() } }
    @objc func pick(_ sender: NSMenuItem) {
        mode = sender.representedObject as! String
        UserDefaults.standard.set(mode, forKey: "mode")
        if core != nil { disconnect(); connect() } else { refresh() }
    }
    @objc func updates() {
        NSWorkspace.shared.open(URL(string: "https://github.com/ohseobin/delistnet/releases/latest")!)
    }
    @objc func quit() { NSApp.terminate(nil) }
}

let app = NSApplication.shared
let delegate = App()
app.delegate = delegate
app.setActivationPolicy(.accessory)
app.run()
