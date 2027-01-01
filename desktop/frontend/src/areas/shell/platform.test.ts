// A Mac's window (Kyro Desktop for macOS): the platform the backend names
// (GOOS "darwin") is "mac", whose title bar leaves the system's traffic
// lights their room and draws no caption buttons, and whose keycaps read
// as a Mac's menus write them.

import { describe, expect, it, vi } from "vitest";
import { render } from "svelte/server";
import { mockBackend } from "../../lib/backend/mock";
import { formatKeys } from "../../lib/ui/Kbd.svelte";
import { App, platformOf, setApp } from "./app.svelte";
import TitleBar from "./TitleBar.svelte";

vi.hoisted(() => {
  const g = globalThis as { location?: unknown; window?: unknown };
  g.location ??= { search: "", href: "http://127.0.0.1/", origin: "http://127.0.0.1", hostname: "127.0.0.1" };
  g.window ??= globalThis;
});

const safari = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko)";
const edge = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0";
const gnome = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko)";

describe("the platform darwin", () => {
  it("is the Mac's look, from the backend's GOOS or, before boot, the WebKit's own", () => {
    expect(platformOf("darwin", edge)).toBe("mac");
    expect(platformOf("windows", safari)).toBe("windows");
    expect(platformOf("linux", safari)).toBe("linux");
    expect(platformOf("freebsd", safari)).toBe("linux");
    expect(platformOf(undefined, safari)).toBe("mac");
    expect(platformOf(undefined, edge)).toBe("windows");
    expect(platformOf(undefined, gnome)).toBe("linux");
  });

  it("is what the app says once booted", () => {
    const a = new App(mockBackend({ speed: 0 }));
    a.info = { name: "Kyro Desktop", version: "0.1.4", coreVersion: "v0.1.82", platform: "darwin", home: "/Users/dc/Library/Application Support/Kyro Desktop", dev: false, isolated: false, portable: false };
    expect(a.platform).toBe("mac");
    a.info = { ...a.info, platform: "windows" };
    expect(a.platform).toBe("windows");
    a.close();
  });
});

describe("the title bar on a Mac", () => {
  const bar = (platform: "mac" | "windows", fullscreen = false) => {
    const app = {
      platform,
      active: undefined,
      ui: { view: "conversation" },
      firstRun: false,
      booted: true,
      win: { maximised: false, fullscreen, focused: true },
      keys: () => "Ctrl+K",
      title: () => "",
      projectName: () => "",
      backend: {},
    } as unknown as App;
    try {
      setApp(app); // outside a component its context cannot be set: the app is kept all the same
    } catch {
      /* expected */
    }
    return render(TitleBar).body.replace(/<!--[^>]*-->/g, "");
  };
  /** The header's classes (with the component's own hash among them). */
  const classes = (html: string) => (/<header class="([^"]*)"/.exec(html)?.[1] ?? "").split(/\s+/);

  it("leaves the traffic lights their room and draws no caption buttons", () => {
    const mac = bar("mac");
    expect(classes(mac)).toEqual(expect.arrayContaining(["titlebar", "mac"]));
    expect(classes(mac)).not.toContain("full");
    expect(mac).not.toContain('aria-label="Minimise"');
    expect(mac).not.toContain('aria-label="Close"');
    expect(mac).toContain("Search or run a command");
  });

  it("gives the room back in full screen, where the lights are away", () => {
    expect(classes(bar("mac", true))).toEqual(expect.arrayContaining(["titlebar", "mac", "full"]));
  });

  it("keeps Windows' caption buttons on Windows", () => {
    const win = bar("windows");
    expect(classes(win)).toContain("titlebar");
    expect(classes(win)).not.toContain("mac");
    expect(win).toContain('aria-label="Minimise"');
    expect(win).toContain('aria-label="Maximise"');
    expect(win).toContain('aria-label="Close"');
  });
});

describe("keycaps on a Mac", () => {
  it("read as a Mac's menus write them, Cmd for Ctrl", () => {
    expect(formatKeys("Ctrl+K", true)).toBe("⌘K");
    expect(formatKeys("Ctrl+Shift+P", true)).toBe("⇧⌘P");
    expect(formatKeys("Ctrl+Alt+Shift+N", true)).toBe("⌥⇧⌘N");
    expect(formatKeys("Shift+Enter", true)).toBe("⇧↩");
    expect(formatKeys("Ctrl+ArrowUp", true)).toBe("⌘↑");
    expect(formatKeys("Escape", true)).toBe("Esc");
    expect(formatKeys("Ctrl+K Ctrl+S", true)).toBe("⌘K ⌘S");
  });

  it("stay as they were elsewhere", () => {
    expect(formatKeys("Ctrl+Shift+P", false)).toBe("Ctrl Shift P");
    expect(formatKeys("Ctrl+ArrowUp", false)).toBe("Ctrl ↑");
    expect(formatKeys("Escape", false)).toBe("Esc");
  });
});
