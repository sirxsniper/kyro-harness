// The real backend: the Go service (ui.Desktop) through Wails. Each method
// calls the Go method of the same name; events come as Wails events.

import { Call, Events } from "@wailsio/runtime";
import type { Backend, BackendEvents } from "../contract/api";
import { goMethods, goService } from "../contract/api";

function call<T>(method: keyof typeof goMethods, ...args: unknown[]): Promise<T> {
  return Call.ByName(goService + goMethods[method], ...args) as Promise<T>;
}

export function wailsBackend(): Backend {
  return {
    boot: () => call("boot"),
    setPrefs: (p) => call("setPrefs", p),
    window: (a) => call("window", a),
    quit: (force) => call("quit", force),
    openExternal: (url) => call("openExternal", url),
    openPath: (req) => call("openPath", req),
    pickFolder: (req) => call("pickFolder", req),
    pickFiles: (req) => call("pickFiles", req),
    pickSave: (req) => call("pickSave", req),
    saveBlob: (req) => call("saveBlob", req),
    clipboardWrite: (text) => call("clipboardWrite", text),
    editText: (text) => call("editText", text),
    update: (check) => call("update", check),
    installUpdate: () => call("installUpdate"),
    installVersion: (version) => call("installVersion", version),
    importOffer: () => call("importOffer"),
    import: (choice) => call("import", choice),
    declineImport: () => call("declineImport"),
    projects: () => call("projects"),
    addProject: (folder) => call("addProject", folder),
    forgetProject: (folder) => call("forgetProject", folder),
    pinProject: (folder, pinned) => call("pinProject", folder, pinned),
    conversations: (folder) => call("conversations", folder),
    renameConversation: (path, title) => call("renameConversation", path, title),
    deleteConversation: (path) => call("deleteConversation", path),
    searchConversations: (folder, q) => call("searchConversations", folder, q),
    conversationTurns: (path) => call("conversationTurns", path),
    openSession: (req) => call("openSession", req),
    sessions: () => call("sessions"),
    closeSession: (id, force) => call("closeSession", id, force),
    command: (id, cmd, files) => call("command", id, cmd, files ?? {}),
    complete: (id, what, query) => call("complete", id, what, query),
    focus: (id, focused) => call("focus", id, focused),
    attach: (paths) => call("attach", paths),
    attachData: (name, mime, b64) => call("attachData", name, mime, b64),
    captureScreen: () => call("captureScreen"),
    clipboardPicture: () => call("clipboardPicture"),
    plugin: (req) => call("plugin", req),
    mcpServer: (req) => call("mcpServer", req),
    doctor: (folder) => call("doctor", folder),
    reservedPorts: () => call("reservedPorts"),
    setReservedPorts: (ports) => call("setReservedPorts", ports),
    openEngineFile: (req) => call("openEngineFile", req),
    skill: (req) => call("skill", req),
    skillList: (req) => call("skillList", req),
    memory: (req) => call("memory", req),
    themes: () => call("themes"),
    importTheme: (path) => call("importTheme", path),
    saveTheme: (t) => call("saveTheme", t),
    on<E extends keyof BackendEvents>(event: E, f: (payload: BackendEvents[E]) => void) {
      return Events.On(event as string, (ev: { data: unknown }) => f(ev.data as BackendEvents[E]));
    },
  };
}
