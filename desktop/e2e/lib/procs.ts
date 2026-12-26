// Kyro Desktop's processes and what they use: the window
// (kyro-desktop.exe), its session cores (kyro-desktop-core.exe) and
// WebView2's processes (msedgewebview2.exe, the window's children or using
// its throwaway WebView2 folder), sampled with Windows' own process table.

import { spawn } from "node:child_process";
import { createInterface } from "node:readline";

export interface Proc {
  pid: number;
  ppid: number;
  name: string;
  /** Private bytes (commit). */
  priv: number;
  /** Working set bytes. */
  ws: number;
  /** CPU time so far, in 100 ns units (kernel + user). */
  cpu: number;
  cmd: string;
}

export interface Sample {
  at: number;
  procs: Proc[];
}

const names = ["kyro-desktop.exe", "kyro-desktop-core.exe", "msedgewebview2.exe"];

function psScript(seconds: number, everyMs: number): string {
  const filter = names.map((n) => `Name='${n}'`).join(" OR ");
  return `
$ErrorActionPreference = 'SilentlyContinue'
$end = (Get-Date).AddMilliseconds(${Math.round(seconds * 1000)})
do {
  $t = [DateTimeOffset]::Now.ToUnixTimeMilliseconds()
  $rows = @(Get-CimInstance Win32_Process -Filter "${filter}" | ForEach-Object {
    [pscustomobject]@{ pid = $_.ProcessId; ppid = $_.ParentProcessId; name = $_.Name; priv = [int64]$_.PrivatePageCount; ws = [int64]$_.WorkingSetSize; cpu = [int64]($_.KernelModeTime + $_.UserModeTime); cmd = [string]$_.CommandLine }
  })
  '@' + (@{ at = $t; procs = $rows } | ConvertTo-Json -Compress -Depth 3)
  if ((Get-Date) -ge $end) { break }
  Start-Sleep -Milliseconds ${everyMs}
} while ($true)
`;
}

/** Samples the process table every everyMs for seconds (one sample when seconds is 0). */
export async function sample(seconds: number, everyMs = 1000, onSample?: (s: Sample) => void): Promise<Sample[]> {
  const ps = spawn("powershell.exe", ["-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", psScript(seconds, everyMs)], {
    stdio: ["ignore", "pipe", "pipe"],
    windowsHide: true,
  });
  const out: Sample[] = [];
  const rl = createInterface({ input: ps.stdout! });
  rl.on("line", (l) => {
    if (!l.startsWith("@")) return;
    try {
      const s = JSON.parse(l.slice(1)) as Sample;
      if (!Array.isArray(s.procs)) s.procs = s.procs ? [s.procs as unknown as Proc] : [];
      out.push(s);
      onSample?.(s);
    } catch {
      /* a partial line */
    }
  });
  await new Promise<void>((r) => ps.once("exit", () => r()));
  return out;
}

/** The app's processes in a sample: the window, everything under it, and WebView2 processes using its data folder. */
export function treeOf(s: Sample, rootPid: number, webviewDir?: string): Proc[] {
  const byPid = new Map(s.procs.map((p) => [p.pid, p]));
  const inTree = (p: Proc): boolean => {
    for (let q: Proc | undefined = p, n = 0; q && n < 10; q = byPid.get(q.ppid), n++) {
      if (q.pid === rootPid) return true;
    }
    return !!webviewDir && p.name === "msedgewebview2.exe" && p.cmd.toLowerCase().includes(webviewDir.toLowerCase());
  };
  return s.procs.filter(inTree);
}

export type Role = "window" | "core" | "webview";

export function roleOf(p: Proc): Role {
  if (p.name === "kyro-desktop-core.exe") return "core";
  if (p.name === "msedgewebview2.exe") return "webview";
  return "window";
}

export interface Usage {
  /** Processes of the role seen (the most at once). */
  count: number;
  /** Mean private and working set MB over the samples. */
  privMB: number;
  wsMB: number;
  /** CPU time used between the first and last sample, in ms, and as % of one core. */
  cpuMs: number;
  cpuPct: number;
}

export interface TreeUsage {
  seconds: number;
  samples: number;
  byRole: Record<Role, Usage>;
  total: Usage;
}

/** What the app's processes used over samples (CPU by each process's own difference between samples it is in). */
export function usage(samples: Sample[], rootPid: number, webviewDir?: string): TreeUsage {
  const roles: Role[] = ["window", "core", "webview"];
  const empty = (): Usage => ({ count: 0, privMB: 0, wsMB: 0, cpuMs: 0, cpuPct: 0 });
  const byRole = Object.fromEntries(roles.map((r) => [r, empty()])) as Record<Role, Usage>;
  const total = empty();
  if (samples.length === 0) return { seconds: 0, samples: 0, byRole, total };
  const trees = samples.map((s) => treeOf(s, rootPid, webviewDir));
  const mb = 1024 * 1024;
  trees.forEach((t) => {
    const per: Record<Role, { n: number; priv: number; ws: number }> = { window: { n: 0, priv: 0, ws: 0 }, core: { n: 0, priv: 0, ws: 0 }, webview: { n: 0, priv: 0, ws: 0 } };
    for (const p of t) {
      const r = per[roleOf(p)];
      r.n++;
      r.priv += p.priv;
      r.ws += p.ws;
    }
    for (const r of roles) {
      byRole[r].count = Math.max(byRole[r].count, per[r].n);
      byRole[r].privMB += per[r].priv / mb / trees.length;
      byRole[r].wsMB += per[r].ws / mb / trees.length;
    }
  });
  for (let i = 1; i < trees.length; i++) {
    const before = new Map(trees[i - 1].map((p) => [p.pid, p]));
    for (const p of trees[i]) {
      const b = before.get(p.pid);
      if (b && p.cpu >= b.cpu) byRole[roleOf(p)].cpuMs += (p.cpu - b.cpu) / 10_000;
    }
  }
  const seconds = (samples[samples.length - 1].at - samples[0].at) / 1000;
  for (const r of roles) {
    byRole[r].cpuPct = seconds > 0 ? (byRole[r].cpuMs / (seconds * 1000)) * 100 : 0;
    total.count += byRole[r].count;
    total.privMB += byRole[r].privMB;
    total.wsMB += byRole[r].wsMB;
    total.cpuMs += byRole[r].cpuMs;
  }
  total.cpuPct = seconds > 0 ? (total.cpuMs / (seconds * 1000)) * 100 : 0;
  return { seconds, samples: samples.length, byRole, total };
}

/** One line per role, for a log. */
export function describe(u: TreeUsage): string {
  const row = (name: string, x: Usage) =>
    `${name.padEnd(8)} ×${String(x.count).padEnd(2)} private ${x.privMB.toFixed(1).padStart(6)} MB  working set ${x.wsMB.toFixed(1).padStart(6)} MB  CPU ${x.cpuMs.toFixed(0).padStart(5)} ms (${x.cpuPct.toFixed(2)} % of a core)`;
  return [`${u.samples} samples over ${u.seconds.toFixed(1)} s`, row("window", u.byRole.window), row("core", u.byRole.core), row("webview", u.byRole.webview), row("total", u.total)].join("\n");
}
