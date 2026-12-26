// Replies as Markdown (design spec 7): never raw HTML (it shows as text),
// links only http, https and mailto (opened through the backend), no
// remote pictures. A streamed reply is drawn by appending: the finished
// blocks are parsed once each, the block being written shows as it grows
// (an open code block takes its new text as a text node), so a reply of
// any length costs only its newest part per frame. Code blocks get their
// colours later, from highlight.js's core and only the languages met,
// loaded on first use.

import { Marked, type Tokens } from "marked";

export function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

export function safeHref(href: string | null | undefined): string | undefined {
  if (!href) return undefined;
  const h = href.trim();
  return /^(https?:|mailto:)/i.test(h) ? h : undefined;
}

let codeIndex = 0;

const marked = new Marked({ gfm: true, breaks: false, async: false });
marked.use({
  renderer: {
    html(token: Tokens.HTML | Tokens.Tag) {
      return escapeHtml(token.text);
    },
    code(token: Tokens.Code) {
      codeIndex++;
      const lang = (token.lang || "").trim().split(/\s+/)[0].toLowerCase();
      const label = lang || "text";
      return (
        `<figure class="md-code" data-code="${codeIndex}">` +
        `<figcaption><span>${escapeHtml(label)}</span><span>· ${codeIndex}</span>` +
        `<button type="button" class="md-copy" data-copy="${codeIndex}" aria-label="Copy code block ${codeIndex}">` +
        `<svg width="14" height="14" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="7" y="7" width="10" height="10" rx="1.5"/><path d="M13 7V4.5A1.5 1.5 0 0 0 11.5 3h-7A1.5 1.5 0 0 0 3 4.5v7A1.5 1.5 0 0 0 4.5 13H7"/></svg>Copy</button>` +
        `</figcaption><pre><code${lang ? ` data-lang="${escapeHtml(lang)}"` : ""}>${escapeHtml(token.text)}</code></pre></figure>`
      );
    },
    link(token: Tokens.Link) {
      const text = this.parser.parseInline(token.tokens);
      const href = safeHref(token.href);
      if (!href) return text;
      return `<a href="${escapeHtml(href)}" data-href="${escapeHtml(href)}" title="${escapeHtml(href)}" rel="noreferrer">${text}</a>`;
    },
    image(token: Tokens.Image) {
      return `<span class="md-img">[${escapeHtml(token.text || "picture")}]</span>`;
    },
    table(token: Tokens.Table) {
      // marked's own table, inside a box that scrolls sideways.
      const head = token.header.map((c) => `<th${c.align ? ` style="text-align:${c.align}"` : ""}>${this.parser.parseInline(c.tokens)}</th>`).join("");
      const rows = token.rows
        .map((r) => "<tr>" + r.map((c) => `<td${c.align ? ` style="text-align:${c.align}"` : ""}>${this.parser.parseInline(c.tokens)}</td>`).join("") + "</tr>")
        .join("");
      return `<div class="md-table"><table><thead><tr>${head}</tr></thead><tbody>${rows}</tbody></table></div>`;
    },
  },
});

/** Markdown to safe HTML; code blocks numbered from start + 1. */
export function renderMarkdown(src: string, start = 0): { html: string; codes: number } {
  codeIndex = start;
  const html = marked.parse(src) as string;
  return { html, codes: codeIndex - start };
}

/** Where the finished part of a streamed text ends: after the last blank
 * line outside a code fence (the text before it will not change meaning). */
export function stableEnd(text: string): number {
  let inFence = false;
  let fence = "";
  let end = 0;
  let pos = 0;
  const lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const next = pos + line.length + 1;
    const m = /^\s{0,3}(`{3,}|~{3,})/.exec(line);
    if (m) {
      if (!inFence) {
        inFence = true;
        fence = m[1][0].repeat(m[1].length);
      } else if (line.trim().startsWith(fence)) {
        inFence = false;
        // a closed fence ends a block when a line follows it
        if (i < lines.length - 1) end = next;
      }
    } else if (!inFence && line.trim() === "" && i > 0 && i < lines.length - 1) {
      end = next;
    }
    pos = next;
  }
  return Math.min(end, text.length);
}

// ---------------------------------------------------------------- highlighting

type Lang = () => Promise<{ default: unknown }>;
const languages: Record<string, Lang> = {
  javascript: () => import("highlight.js/lib/languages/javascript"),
  typescript: () => import("highlight.js/lib/languages/typescript"),
  json: () => import("highlight.js/lib/languages/json"),
  css: () => import("highlight.js/lib/languages/css"),
  scss: () => import("highlight.js/lib/languages/scss"),
  xml: () => import("highlight.js/lib/languages/xml"),
  bash: () => import("highlight.js/lib/languages/bash"),
  powershell: () => import("highlight.js/lib/languages/powershell"),
  python: () => import("highlight.js/lib/languages/python"),
  go: () => import("highlight.js/lib/languages/go"),
  rust: () => import("highlight.js/lib/languages/rust"),
  java: () => import("highlight.js/lib/languages/java"),
  kotlin: () => import("highlight.js/lib/languages/kotlin"),
  c: () => import("highlight.js/lib/languages/c"),
  cpp: () => import("highlight.js/lib/languages/cpp"),
  csharp: () => import("highlight.js/lib/languages/csharp"),
  php: () => import("highlight.js/lib/languages/php"),
  ruby: () => import("highlight.js/lib/languages/ruby"),
  swift: () => import("highlight.js/lib/languages/swift"),
  sql: () => import("highlight.js/lib/languages/sql"),
  yaml: () => import("highlight.js/lib/languages/yaml"),
  ini: () => import("highlight.js/lib/languages/ini"),
  markdown: () => import("highlight.js/lib/languages/markdown"),
  diff: () => import("highlight.js/lib/languages/diff"),
  dockerfile: () => import("highlight.js/lib/languages/dockerfile"),
  makefile: () => import("highlight.js/lib/languages/makefile"),
  lua: () => import("highlight.js/lib/languages/lua"),
};
const aliases: Record<string, string> = {
  js: "javascript",
  jsx: "javascript",
  mjs: "javascript",
  cjs: "javascript",
  ts: "typescript",
  tsx: "typescript",
  html: "xml",
  svelte: "xml",
  vue: "xml",
  svg: "xml",
  sh: "bash",
  shell: "bash",
  zsh: "bash",
  console: "bash",
  ps1: "powershell",
  pwsh: "powershell",
  py: "python",
  golang: "go",
  rs: "rust",
  kt: "kotlin",
  h: "c",
  hpp: "cpp",
  "c++": "cpp",
  cs: "csharp",
  rb: "ruby",
  yml: "yaml",
  toml: "ini",
  md: "markdown",
  patch: "diff",
  docker: "dockerfile",
  make: "makefile",
};

interface HljsCore {
  registerLanguage(name: string, lang: unknown): void;
  getLanguage(name: string): unknown;
  highlight(code: string, opts: { language: string; ignoreIllegals: boolean }): { value: string };
}
let core: Promise<HljsCore> | undefined;
const loading = new Map<string, Promise<boolean>>();

async function ready(lang: string): Promise<HljsCore | undefined> {
  const name = aliases[lang] ?? lang;
  const load = languages[name];
  if (!load) return undefined;
  core ??= import("highlight.js/lib/core").then((m) => m.default as unknown as HljsCore);
  const hl = await core;
  if (!loading.has(name)) {
    loading.set(
      name,
      load().then(
        (m) => {
          hl.registerLanguage(name, m.default);
          return true;
        },
        () => false,
      ),
    );
  }
  return (await loading.get(name)) ? hl : undefined;
}

/** Colours the code blocks under root that have a known language. */
export async function highlightIn(root: HTMLElement): Promise<void> {
  const blocks = root.querySelectorAll<HTMLElement>("code[data-lang]:not([data-hl])");
  for (const el of blocks) {
    el.dataset.hl = "1";
    const lang = el.dataset.lang!;
    const text = el.textContent ?? "";
    if (text.length > 200_000) continue;
    const hl = await ready(lang);
    if (!hl || !el.isConnected) continue;
    el.innerHTML = hl.highlight(text, { language: aliases[lang] ?? lang, ignoreIllegals: true }).value;
  }
}

/** Colours one piece of code (a diff line) once its language is loaded; undefined while not. */
export async function highlightLine(text: string, lang: string): Promise<string | undefined> {
  const hl = await ready(lang);
  if (!hl) return undefined;
  return hl.highlight(text, { language: aliases[lang] ?? lang, ignoreIllegals: true }).value;
}

/** A file's language from its name ("web/settings.css" → css). */
export function langOf(path: string | undefined): string {
  const m = /\.([a-z0-9+]+)$/i.exec(path ?? "");
  if (!m) return "";
  const ext = m[1].toLowerCase();
  const name = aliases[ext] ?? ext;
  return languages[name] ? name : "";
}

// ---------------------------------------------------------------- streaming

/** Draws a growing Markdown text into an element by appending. */
export class StreamMd {
  private root: HTMLElement;
  private done = "";
  private codes = 0;
  private tail: HTMLElement;
  private tailCode: Text | undefined;
  private tailSrc = "";
  private caret: HTMLElement | undefined;
  private blink: ReturnType<typeof setTimeout> | undefined;

  constructor(root: HTMLElement) {
    this.root = root;
    this.tail = document.createElement("div");
    this.tail.className = "md-tail";
    root.append(this.tail);
  }

  /** The text now, and whether it is complete. */
  update(text: string, finished: boolean): void {
    if (!text.startsWith(this.done)) this.reset();
    const end = finished ? text.length : Math.max(this.done.length, stableEnd(text));
    if (end > this.done.length) {
      const part = text.slice(this.done.length, end);
      const { html, codes } = renderMarkdown(part, this.codes);
      this.codes += codes;
      const block = document.createElement("div");
      block.className = "md-block";
      block.innerHTML = html;
      this.root.insertBefore(block, this.tail);
      this.done = text.slice(0, end);
      this.tailSrc = "";
      this.tailCode = undefined;
      this.tail.textContent = "";
      if (codes) void highlightIn(block);
    }
    this.drawTail(text.slice(this.done.length), finished);
  }

  private drawTail(src: string, finished: boolean): void {
    if (src === this.tailSrc) {
      this.setCaret(!finished && !!src);
      return;
    }
    const fence = /^\s{0,3}(`{3,}|~{3,})([^\n]*)\n?/.exec(src);
    if (fence && this.tailCode && src.startsWith(this.tailSrc)) {
      // an open code block grows: its new text is a text node append
      this.tailCode.appendData(src.slice(this.tailSrc.length));
    } else if (fence) {
      const lang = fence[2].trim().split(/\s+/)[0] || "text";
      this.tail.innerHTML = `<figure class="md-code"><figcaption><span>${escapeHtml(lang)}</span></figcaption><pre><code></code></pre></figure>`;
      this.tailCode = document.createTextNode(src.slice(fence[0].length));
      this.tail.querySelector("code")!.append(this.tailCode);
    } else {
      this.tailCode = undefined;
      this.tail.innerHTML = src ? renderMarkdown(src, this.codes).html : "";
    }
    this.tailSrc = src;
    this.setCaret(!finished && !!src);
  }

  private setCaret(on: boolean): void {
    if (!on) {
      clearTimeout(this.blink);
      this.caret?.remove();
      this.caret = undefined;
      return;
    }
    this.caret ??= Object.assign(document.createElement("span"), { className: "md-caret", ariaHidden: "true" });
    // the caret sits after the last character written
    let host: Element = this.tail;
    while (host.lastElementChild && host.lastElementChild !== this.caret && !/^(PRE|TABLE|UL|OL)$/.test(host.lastElementChild.tagName)) host = host.lastElementChild;
    if (host.lastElementChild?.tagName === "PRE") host = host.lastElementChild.querySelector("code") ?? host;
    if (this.caret.parentElement === host && host.lastChild === this.caret) return;
    // Moved: it stays lit while the text flows and blinks once the text
    // rests. A blink started again at every frame never showed (each frame
    // began it lit) and cost a frame of its own to start each time.
    const caret = this.caret;
    caret.classList.remove("kd-caret");
    host.append(caret);
    clearTimeout(this.blink);
    this.blink = setTimeout(() => caret.classList.add("kd-caret"), 500);
  }

  private reset(): void {
    clearTimeout(this.blink);
    this.root.querySelectorAll(".md-block").forEach((b) => b.remove());
    this.done = "";
    this.codes = 0;
    this.tailSrc = "";
    this.tailCode = undefined;
    this.tail.textContent = "";
    this.caret = undefined;
  }
}
