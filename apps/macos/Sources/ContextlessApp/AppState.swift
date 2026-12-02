import Foundation
import Observation

enum MainTab: String, CaseIterable, Identifiable {
    case chat = "Chat"
    case atlas = "Atlas & Guard"
    case planner = "Planner"
    case vault = "Vault & Views"

    var id: String { rawValue }
    var icon: String {
        switch self {
        case .chat: return "bubble.left.and.bubble.right"
        case .atlas: return "map"
        case .planner: return "cpu"
        case .vault: return "cylinder.split.1x2"
        }
    }
}

@Observable
@MainActor
final class AppState {
    var cxBinaryPath: String = CXRunner.detectBinary()
    var workspaces: [WorkspaceSummary] = []
    var selectedWorkspaceID: String?
    var searchText: String = ""
    var selectedTab: MainTab = .chat

    // Selected workspace content
    var turns: [TurnRecord] = []
    var decisions: [DecisionRecord] = []

    // Chat state
    var draftMessage: String = ""
    var selectedProfileID: String = ""
    var isSending: Bool = false
    var statusMessage: String = ""
    var errorMessage: String?

    // Atlas & Delta-Guard state
    var atlasQuery: String = ""
    var atlasUncovered: Bool = true
    var atlasAdaptive: Bool = true
    var atlasSessionRoute: Bool = true
    var atlasLinesOutput: String = ""
    var atlasReopened: [AtlasReopenedItem] = []
    var atlasMetaSummary: String = ""
    var isInspectingAtlas: Bool = false

    // Context Planner (cx explain) state
    var explainQuery: String = ""
    var explainAdaptive: Bool = true
    var explainSessionRoute: Bool = true
    var explainOutput: String = ""
    var isExplaining: Bool = false

    // Vault & Views CLI outputs
    var viewsOutput: String = ""
    var receiptsOutput: String = ""
    var notesOutput: String = ""
    var isLoadingVaultDetails: Bool = false

    // Sheets & background session watcher
    var showNewWorkspaceSheet: Bool = false
    var showForkSheet: Bool = false
    var showSyncSheet: Bool = false
    var showDemoSheet: Bool = false
    var demoOutput: String = ""
    var isRunningDemo: Bool = false
    var syncOutput: String = ""
    var isSyncing: Bool = false
    var watchSourcePath: String = ""
    var isAutoSyncWatching: Bool = false
    private var autoSyncTask: Task<Void, Never>?
    var focusTurnID: String?

    var selectedWorkspace: WorkspaceSummary? {
        guard let id = selectedWorkspaceID else { return nil }
        return workspaces.first(where: { $0.id == id })
    }

    var filteredWorkspaces: [WorkspaceSummary] {
        let q = searchText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if q.isEmpty { return workspaces }
        return workspaces.filter {
            $0.name.lowercased().contains(q) ||
            $0.title.lowercased().contains(q) ||
            $0.purpose.lowercased().contains(q)
        }
    }

    func refreshWorkspaces(keepSelection: Bool = true) {
        let loaded = VaultReader.listWorkspaces()
        workspaces = loaded
        if !keepSelection || selectedWorkspaceID == nil || !loaded.contains(where: { $0.id == selectedWorkspaceID }) {
            selectedWorkspaceID = loaded.first?.id
        }
        reloadSelectedWorkspace()
    }

    func reloadSelectedWorkspace() {
        guard let ws = selectedWorkspace else {
            turns = []
            decisions = []
            stopAutoSyncWatch()
            return
        }
        turns = VaultReader.loadTurns(workspacePath: ws.path)
        decisions = VaultReader.loadDecisions(workspacePath: ws.path)
        if selectedTab == .vault {
            Task { await refreshVaultCLIViews() }
        } else if selectedTab == .atlas {
            Task { await inspectAtlas() }
        }
    }

    func sendMessage() async {
        guard let ws = selectedWorkspace else { return }
        let msg = draftMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !msg.isEmpty, !isSending else { return }

        isSending = true
        errorMessage = nil
        let profLabel = ResponderChoice.all.first(where: { $0.id == selectedProfileID })?.label ?? selectedProfileID
        statusMessage = "Routing via \(profLabel)…"
        draftMessage = ""

        var args = ["say", ws.name]
        if !selectedProfileID.isEmpty {
            args += ["-profile", selectedProfileID]
        }
        args.append(msg)

        let res = await CXRunner.run(binary: cxBinaryPath, arguments: args)
        isSending = false
        if res.exitCode == 0 {
            statusMessage = "Saved verbatim to \(ws.name)"
            refreshWorkspaces(keepSelection: true)
        } else {
            draftMessage = msg
            errorMessage = res.combinedOutput.isEmpty ? "cx say exited with status \(res.exitCode)" : res.combinedOutput
            statusMessage = ""
        }
    }

    func inspectAtlas() async {
        guard let ws = selectedWorkspace else { return }
        isInspectingAtlas = true
        let q = atlasQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        var listArgs = ["notes", ws.name, "list", "-n", "60"]
        if !q.isEmpty {
            listArgs += ["-find", q]
        }
        let probeQ = q.isEmpty ? "Summarize active architecture decisions and parameters" : q
        var pktArgs = ["packet", ws.name, "-json", "-atlas", "on"]
        if atlasUncovered { pktArgs.append("-uncovered") }
        if atlasAdaptive { pktArgs.append("-adaptive") }
        if atlasSessionRoute { pktArgs.append("-session-route") }
        pktArgs.append(probeQ)

        async let notesRun = CXRunner.run(binary: cxBinaryPath, arguments: listArgs)
        async let pktRun = CXRunner.run(binary: cxBinaryPath, arguments: pktArgs)
        let (nRes, pRes) = await (notesRun, pktRun)

        atlasLinesOutput = nRes.combinedOutput.isEmpty ? "No SHA-verified Atlas notes imported yet (`cx notes <ws> import` or `cx index` with `atlas: on`)." : nRes.combinedOutput
        if pRes.exitCode == 0, let data = pRes.stdout.data(using: .utf8),
           let decoded = try? JSONDecoder().decode(AtlasPacketResponse.self, from: data) {
            atlasReopened = decoded.atlas_reopened ?? []
            let mapCount = (decoded.records ?? []).filter { $0.key == "map" || $0.key.hasPrefix("map") }.count
            let uncovCount = (decoded.records ?? []).filter { $0.id.hasPrefix("map-uncovered:") }.count
            atlasMetaSummary = "Profile: \(decoded.profile ?? "auto") · Brief: \(decoded.brief_tokens ?? 0) tok · Map entries: \(mapCount) (\(uncovCount) uncovered fallback) · Auto-reopened: \(atlasReopened.count)"
        } else {
            atlasReopened = []
            atlasMetaSummary = ""
        }
        isInspectingAtlas = false
    }

    func explainDraftOrQuery(queryOverride: String? = nil) async {
        guard let ws = selectedWorkspace else { return }
        let q = (queryOverride ?? explainQuery).trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return }

        explainQuery = q
        selectedTab = .planner
        isExplaining = true
        errorMessage = nil

        var args = ["explain", ws.name]
        if explainAdaptive { args.append("-adaptive") }
        if explainSessionRoute { args.append("-session-route") }
        args.append(q)

        let res = await CXRunner.run(binary: cxBinaryPath, arguments: args)
        isExplaining = false
        if res.exitCode == 0 {
            explainOutput = res.stdout
        } else {
            explainOutput = res.combinedOutput
        }
    }

    func refreshVaultCLIViews() async {
        guard let ws = selectedWorkspace else { return }
        isLoadingVaultDetails = true
        async let v = CXRunner.run(binary: cxBinaryPath, arguments: ["views", ws.name])
        async let r = CXRunner.run(binary: cxBinaryPath, arguments: ["stale", ws.name, "-all"])
        async let n = CXRunner.run(binary: cxBinaryPath, arguments: ["notes", ws.name])
        let (vRes, rRes, nRes) = await (v, r, n)
        viewsOutput = vRes.combinedOutput.isEmpty ? "No active materialized key assertions." : vRes.combinedOutput
        receiptsOutput = rRes.combinedOutput.isEmpty ? "No receipts recorded yet." : rRes.combinedOutput
        notesOutput = nRes.combinedOutput.isEmpty ? "No Atlas notes imported yet." : nRes.combinedOutput
        isLoadingVaultDetails = false
    }

    func createWorkspace(name: String, title: String, purpose: String) async -> Bool {
        let cleanName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanName.isEmpty else { return false }
        var args = ["new", cleanName]
        if !title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            args += ["-title", title.trimmingCharacters(in: .whitespacesAndNewlines)]
        }
        if !purpose.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            args += ["-purpose", purpose.trimmingCharacters(in: .whitespacesAndNewlines)]
        }
        let res = await CXRunner.run(binary: cxBinaryPath, arguments: args)
        if res.exitCode == 0 {
            refreshWorkspaces(keepSelection: false)
            selectedWorkspaceID = cleanName
            reloadSelectedWorkspace()
            statusMessage = "Created workspace \(cleanName)"
            return true
        } else {
            errorMessage = res.combinedOutput
            return false
        }
    }

    func forkWorkspace(destName: String, asOfSeq: Int, title: String) async -> Bool {
        guard let ws = selectedWorkspace else { return false }
        let cleanDst = destName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanDst.isEmpty else { return false }
        var args = ["fork", ws.name, cleanDst]
        if asOfSeq > 0 {
            args += ["-as-of", String(asOfSeq)]
        }
        if !title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            args += ["-title", title.trimmingCharacters(in: .whitespacesAndNewlines)]
        }
        let res = await CXRunner.run(binary: cxBinaryPath, arguments: args)
        if res.exitCode == 0 {
            refreshWorkspaces(keepSelection: false)
            selectedWorkspaceID = cleanDst
            reloadSelectedWorkspace()
            statusMessage = "Forked \(ws.name) → \(cleanDst)"
            return true
        } else {
            errorMessage = res.combinedOutput
            return false
        }
    }

    func runDemo() async {
        showDemoSheet = true
        isRunningDemo = true
        demoOutput = "Running model-free `cx demo`…"
        let res = await CXRunner.run(binary: cxBinaryPath, arguments: ["demo"])
        isRunningDemo = false
        demoOutput = res.combinedOutput
    }

    func syncTranscript(sourcePath: String) async -> Bool {
        guard let ws = selectedWorkspace else { return false }
        let clean = sourcePath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, !isSyncing else { return false }
        watchSourcePath = clean
        isSyncing = true
        errorMessage = nil
        syncOutput = "Syncing transcript into \(ws.name)…"
        let res = await CXRunner.run(binary: cxBinaryPath, arguments: ["sync", ws.name, clean])
        isSyncing = false
        syncOutput = res.combinedOutput
        if res.exitCode == 0 {
            refreshWorkspaces(keepSelection: true)
            statusMessage = res.stdout.trimmingCharacters(in: .whitespacesAndNewlines)
            return true
        } else {
            errorMessage = res.combinedOutput.isEmpty ? "cx sync exited with status \(res.exitCode)" : res.combinedOutput
            return false
        }
    }

    func toggleAutoSyncWatch(sourcePath: String) {
        if isAutoSyncWatching {
            stopAutoSyncWatch()
            statusMessage = "Stopped live session auto-sync"
            return
        }
        let clean = sourcePath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, let ws = selectedWorkspace else { return }
        watchSourcePath = clean
        isAutoSyncWatching = true
        let wsName = ws.name
        let bin = cxBinaryPath
        statusMessage = "Live auto-syncing \(URL(fileURLWithPath: clean).lastPathComponent) → \(wsName) (every 3s)"
        autoSyncTask = Task { [weak self] in
            while !Task.isCancelled {
                let res = await CXRunner.run(binary: bin, arguments: ["sync", wsName, clean, "-json"])
                if Task.isCancelled { break }
                if res.exitCode == 0, res.stdout.contains("\"appended_turns\":") && !res.stdout.contains("\"appended_turns\": 0") && !res.stdout.contains("\"appended_turns\":0") {
                    await MainActor.run {
                        self?.refreshWorkspaces(keepSelection: true)
                    }
                }
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    func stopAutoSyncWatch() {
        autoSyncTask?.cancel()
        autoSyncTask = nil
        isAutoSyncWatching = false
    }

    func jumpToTurn(_ rawRef: String) {
        let trimmed = rawRef.trimmingCharacters(in: .whitespacesAndNewlines)
        let turnID = trimmed.split(separator: "#").first.map(String.init) ?? trimmed
        guard turnID.hasPrefix("t") else { return }
        selectedTab = .chat
        focusTurnID = turnID
    }
}
