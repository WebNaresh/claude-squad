// Menu bar item for cs: shows which Claude sessions wait on you. It only reads
// ~/.claude-squad/needs-you.json, written by cs (app/menubar.go); it never runs
// claude or tmux. Build and install: cs --install-menubar
import AppKit
import SwiftUI

struct Row: Decodable { let key, name, project: String; let since: Double }
struct List: Decodable { let pid: Int32; let waiting: [Row]; let selected: String? }

let dir = (ProcessInfo.processInfo.environment["CLAUDE_SQUAD_HOME"].map { URL(fileURLWithPath: $0) })
    ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".claude-squad")

let popupFor: TimeInterval = 15

// The popup: one line per new question.
struct PopupView: View {
    let rows: [Row]
    let open: (Row) -> Void
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Claude is waiting for you").font(.headline)
                Spacer()
                Button(action: close) { Image(systemName: "xmark").frame(width: 20, height: 20).contentShape(Rectangle()) }
                    .buttonStyle(.plain).foregroundStyle(.secondary).accessibilityLabel("Close")
            }
            ForEach(rows.prefix(4), id: \.key) { r in
                Button { open(r) } label: {
                    HStack(spacing: 10) {
                        Text("❓").font(.title3)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(r.project).fontWeight(.semibold)
                            Text(r.name).font(.callout).foregroundStyle(.secondary)
                        }.lineLimit(1)
                        Spacer(minLength: 4)
                        Text("Open").font(.callout).fontWeight(.medium).foregroundStyle(Color.accentColor)
                    }
                    .padding(10)
                    .background(Color.primary.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
                    .contentShape(Rectangle())
                }.buttonStyle(.plain)
            }
            if rows.count > 4 { Text("and \(rows.count - 4) more in the menu bar").font(.callout).foregroundStyle(.secondary) }
        }
        .padding(14)
        .frame(width: 340)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Color.primary.opacity(0.15)))
    }
}

// The app is never active, so the first click must already count.
final class ClickView: NSHostingView<PopupView> {
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
}

final class App: NSObject, NSApplicationDelegate, NSMenuDelegate {
    // A new item starts leftmost, where a full menu bar hides it (the « on
    // macOS 27). Start it near the clock; a ⌘-drag by the user is kept.
    let item: NSStatusItem = {
        let name = "cs-needs-you", key = "NSStatusItem Preferred Position \(name)"
        if UserDefaults.standard.object(forKey: key) == nil { UserDefaults.standard.set(150, forKey: key) }
        let i = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        i.autosaveName = name
        return i
    }()
    var rows: [Row] = []
    var csOpen = false
    var shown = ""
    // Keys already announced. nil until the first read, so questions open
    // before this started make no sound.
    var announced: Set<String>?
    var lastKeys: Set<String> = []
    var lastSeen: [String: Date] = [:]

    // The popup never takes the keyboard: you may be typing in another app.
    lazy var panel: NSPanel = {
        let p = NSPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
        p.level = .statusBar
        p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        p.isOpaque = false
        p.backgroundColor = .clear
        p.hidesOnDeactivate = false
        return p
    }()
    var popup: [Row] = []
    var popupUntil = Date.distantPast
    var selected = ""

    var popupOn: Bool {
        get { !UserDefaults.standard.bool(forKey: "noPopup") }
        set { UserDefaults.standard.set(!newValue, forKey: "noPopup") }
    }

    var soundOn: Bool {
        get { !UserDefaults.standard.bool(forKey: "silent") }
        set { UserDefaults.standard.set(!newValue, forKey: "silent") }
    }

    func applicationDidFinishLaunching(_ n: Notification) {
        let menu = NSMenu()
        menu.delegate = self
        item.menu = menu
        item.button?.imagePosition = .imageLeading
        let t = Timer(timeInterval: 1, repeats: true) { [weak self] _ in self?.refresh() }
        t.tolerance = 0.3
        RunLoop.main.add(t, forMode: .common)
        refresh()
    }

    func refresh() {
        let list = (try? Data(contentsOf: dir.appendingPathComponent("needs-you.json")))
            .flatMap { try? JSONDecoder().decode(List.self, from: $0) }
        csOpen = list.map { kill($0.pid, 0) == 0 } ?? false
        rows = csOpen ? list!.waiting.sorted { $0.since < $1.since } : []
        selected = list?.selected ?? ""
        announce(Set(rows.map(\.key)))
        // Answered, or shown long enough: take it off the screen.
        let left = Date() > popupUntil ? [] : popup.filter { r in r.key.isEmpty || lastSeen[r.key] != nil }
        if left.count != popup.count { showPopup(left) }
        draw()
    }

    // One sound per new question: it must be there on two reads in a row, and a
    // question that blinks away for under 5s is still the same one.
    func announce(_ keys: Set<String>) {
        let now = Date()
        for k in keys { lastSeen[k] = now }
        lastSeen = lastSeen.filter { now.timeIntervalSince($0.value) < 5 }
        guard var known = announced else { announced = keys; lastKeys = keys; return }
        known.formIntersection(lastSeen.keys)
        let new = keys.intersection(lastKeys).subtracting(known)
        if !new.isEmpty && soundOn { NSSound(named: "Glass")?.play() }
        let looking = NSWorkspace.shared.frontmostApplication?.bundleIdentifier == "com.apple.Terminal" ? selected : ""
        let fresh = rows.filter { new.contains($0.key) && $0.key != looking }
        if !fresh.isEmpty && popupOn {
            popupUntil = now.addingTimeInterval(popupFor)
            showPopup(fresh + popup.filter { r in !r.key.isEmpty && !new.contains(r.key) })
        }
        announced = known.union(new)
        lastKeys = keys
    }

    func showPopup(_ list: [Row]) {
        popup = list
        guard !list.isEmpty else { panel.orderOut(nil); return }
        let v = ClickView(rootView: PopupView(rows: list, open: { [weak self] r in
            self?.jump(r.key)
            self?.showPopup([])
        }, close: { [weak self] in self?.showPopup([]) }))
        panel.contentView = v
        let size = v.fittingSize
        // On the screen you're using: the one with the mouse.
        let at = NSEvent.mouseLocation
        guard let s = (NSScreen.screens.first { $0.frame.contains(at) } ?? NSScreen.main)?.visibleFrame else { return }
        panel.setFrame(NSRect(x: s.maxX - size.width - 12, y: s.maxY - size.height - 12, width: size.width, height: size.height), display: true)
        panel.orderFrontRegardless()
    }

    func draw() {
        var title = ""
        if rows.count == 1 { title = "❓ 1 " + cut(rows[0].project, 20) }
        if rows.count > 1 { title = "❓ \(rows.count)" }
        let tip = !csOpen ? "cs is not open" : rows.isEmpty ? "No Claude session is waiting for you"
            : rows.map { "\($0.project): \($0.name)" }.joined(separator: "\n")
        guard title + tip != shown || shown.isEmpty, let b = item.button else { return }
        shown = title + tip
        b.image = rows.isEmpty ? NSImage(systemSymbolName: "terminal", accessibilityDescription: tip) : nil
        b.appearsDisabled = rows.isEmpty
        b.title = title
        b.toolTip = tip
    }

    func cut(_ s: String, _ n: Int) -> String { s.count > n ? s.prefix(n - 1) + "…" : s }

    func age(_ since: Double) -> String {
        let m = Int(Date().timeIntervalSince1970 - since) / 60
        return m < 1 ? "just now" : m < 60 ? "\(m)m" : "\(m / 60)h \(m % 60)m"
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        refresh()
        menu.removeAllItems()
        let head = !csOpen ? "cs is not open" : rows.isEmpty ? "Nothing is waiting for you" : "Waiting for you"
        menu.addItem(withTitle: head, action: nil, keyEquivalent: "")
        if !csOpen { menu.addItem(withTitle: "Open cs", action: #selector(openCs), keyEquivalent: "").target = self }
        for r in rows {
            let i = menu.addItem(withTitle: "\(r.project) · \(cut(r.name, 50))  (\(age(r.since)))",
                                 action: #selector(open(_:)), keyEquivalent: "")
            i.target = self
            i.representedObject = r.key
        }
        menu.addItem(.separator())
        let s = menu.addItem(withTitle: "Sound on a new question", action: #selector(toggleSound), keyEquivalent: "")
        s.target = self
        s.state = soundOn ? .on : .off
        let p = menu.addItem(withTitle: "Popup on a new question", action: #selector(togglePopup), keyEquivalent: "")
        p.target = self
        p.state = popupOn ? .on : .off
        menu.addItem(withTitle: "Quit until next login", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "")
    }

    // cs picks the click up within a second, opens the tile and raises its window.
    @objc func open(_ i: NSMenuItem) {
        if let key = i.representedObject as? String { jump(key) }
    }

    func jump(_ key: String) {
        if key.isEmpty { return } // the example popup
        try? key.write(to: dir.appendingPathComponent("menubar-jump"), atomically: true, encoding: .utf8)
    }

    // cs reopens its last project tab when started outside a repo.
    @objc func openCs() {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        p.arguments = ["-a", "Terminal", NSHomeDirectory() + "/.local/bin/cs"]
        try? p.run()
    }

    // Turning it on shows an example.
    @objc func togglePopup() {
        popupOn.toggle()
        popupUntil = Date().addingTimeInterval(5)
        showPopup(popupOn ? [Row(key: "", name: "Example: the session's name", project: "Project", since: 0)] : [])
    }

    // Turning it on plays it, so you know what to listen for.
    @objc func toggleSound() {
        soundOn.toggle()
        if soundOn { NSSound(named: "Glass")?.play() }
    }
}

let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let delegate = App()
app.delegate = delegate
app.run()
