<script lang="ts">
  // Appearance › Theme › Your own… (SettingsAppearance board, ST-47): the
  // user's own themes, a theme file imported (Kyro Desktop's or Kyro
  // Code's), and its colour roles edited. A theme keeps the window's roles
  // (its tokens) for dark and light; the editor edits the ones of the look
  // the window has now, a role left alone keeps Kyro's colour.
  import type { UserTheme } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";

  let {
    themes,
    chosen,
    dark,
    onchoose,
    onchanged,
  }: {
    /** The user's own themes (not the plugins'). */
    themes: UserTheme[];
    /** The id of the own theme in use ("" for none). */
    chosen: string;
    /** The window is dark now: the editor edits the dark roles. */
    dark: boolean;
    onchoose: (id: string) => void;
    /** A theme was imported or saved: read them again, then use this one. */
    onchanged: (t: UserTheme) => void;
  } = $props();

  const { backend } = settings();

  /** The roles the editor lists, as people name them. */
  const roles: [string, string][] = [
    ["chrome", "Title bar"],
    ["bg", "Page"],
    ["surface-1", "Rail and panel"],
    ["surface-2", "Cards and the message box"],
    ["surface-3", "Raised parts"],
    ["user", "Your messages"],
    ["selection", "Selection"],
    ["line", "Lines"],
    ["text", "Text"],
    ["text-2", "Second text"],
    ["text-3", "Quiet text"],
    ["accent", "Accent"],
    ["cyan", "Primary: focus and buttons"],
    ["ok", "Good"],
    ["warn", "Warning"],
    ["bad", "Bad"],
  ];

  let error = $state("");
  let busy = $state(false);
  let draft = $state<{ id: string; name: string; colours: Record<string, string>; from?: string; base: UserTheme | undefined } | undefined>();

  /** A colour as #rrggbb, from what the page draws now. */
  function hexOf(v: string): string {
    const s = v.trim();
    if (/^#[0-9a-f]{6}$/i.test(s)) return s.toLowerCase();
    if (/^#[0-9a-f]{3}$/i.test(s)) return ("#" + s[1] + s[1] + s[2] + s[2] + s[3] + s[3]).toLowerCase();
    const m = /^rgba?\((\d+)[ ,]+(\d+)[ ,]+(\d+)/.exec(s);
    return m ? "#" + [m[1], m[2], m[3]].map((n) => Number(n).toString(16).padStart(2, "0")).join("") : "";
  }

  /** The colours the window draws now, for the roles the editor lists. */
  function shown(): Record<string, string> {
    const css = getComputedStyle(document.documentElement);
    const out: Record<string, string> = {};
    for (const [r] of roles) {
      const v = hexOf(css.getPropertyValue("--" + r));
      if (v) out[r] = v;
    }
    return out;
  }

  async function importFile() {
    error = "";
    const [path] = await backend.pickFiles({ title: "Import a theme file", filters: [{ name: "Theme files", pattern: "*.json" }] }).catch(() => [] as string[]);
    if (!path) return;
    busy = true;
    try {
      onchanged(await backend.importTheme(path));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  function edit(t: UserTheme | undefined) {
    error = "";
    const base = shown();
    const mine = t ? (dark ? t.dark : t.light) : {};
    draft = { id: t?.from ? "" : (t?.id ?? ""), name: t?.name ?? "My theme", colours: { ...base, ...mine }, from: t?.from, base: t };
  }

  async function save() {
    if (!draft) return;
    error = "";
    busy = true;
    const t = draft.base;
    const roles = { ...(t ? (dark ? t.dark : t.light) : {}), ...draft.colours };
    try {
      const saved = await backend.saveTheme({
        id: draft.id,
        name: draft.name.trim(),
        description: t?.description,
        from: draft.from,
        dark: dark ? roles : { ...(t?.dark ?? {}) },
        light: dark ? { ...(t?.light ?? {}) } : roles,
      });
      draft = undefined;
      onchanged(saved);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  const mine = $derived(themes.find((t) => t.id === chosen));
</script>

<div class="own kd-unfold">
  {#if themes.length}
    <div class="own-list" role="radiogroup" aria-label="Your own themes">
      {#each themes as t (t.id)}
        <button type="button" role="radio" aria-checked={t.id === chosen} class="pill" onclick={() => onchoose(t.id)}>
          <span class="dots" aria-hidden="true">
            {#each ["bg", "accent", "ok"] as r (r)}<span style:background={(dark ? t.dark : t.light)[r] ?? "transparent"}></span>{/each}
          </span>{t.name}
        </button>
      {/each}
    </div>
  {:else}
    <p class="hint">No theme of your own yet: import a theme file (Kyro Desktop's, or one of Kyro Code's), or start from the colours shown now.</p>
  {/if}
  <div class="acts">
    <button type="button" class="btn small" disabled={busy} onclick={importFile}><Icon name="folder" size={14} />Import a theme file…</button>
    <button type="button" class="btn small" disabled={busy} onclick={() => edit(undefined)}><Icon name="plus" size={14} />Start from these colours</button>
    {#if mine}<button type="button" class="btn small primary" disabled={busy} onclick={() => edit(mine)}>Edit its colour roles</button>{/if}
  </div>
  {#if error}<p class="err" role="alert">{error}</p>{/if}

  {#if draft}
    <form
      class="editor kd-unfold"
      aria-label="The theme's colour roles"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}>
      <label class="name">
        <span>Name</span>
        <input class="input" bind:value={draft.name} required maxlength="60" />
      </label>
      <p class="hint">The {dark ? "dark" : "light"} colours, as the window is now: switch Light or dark below to edit the others. A colour left as it is keeps Kyro's.</p>
      <div class="roles">
        {#each roles as [r, label] (r)}
          <label class="role">
            <input type="color" value={draft.colours[r] ?? "#000000"} oninput={(e) => (draft!.colours[r] = (e.currentTarget as HTMLInputElement).value)} />
            <span class="rl">{label}</span>
            <span class="hex mono">{draft.colours[r] ?? ""}</span>
          </label>
        {/each}
      </div>
      <div class="acts end">
        <button type="button" class="btn small" onclick={() => (draft = undefined)}>Cancel</button>
        <button type="submit" class="btn small primary" disabled={busy || !draft.name.trim()}>Save the theme</button>
      </div>
    </form>
  {/if}
</div>

<style>
  .own {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 16px;
    border-radius: 12px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-s2);
  }
  .own-list {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .pill {
    height: 28px;
    padding: 0 10px 0 6px;
    border-radius: 8px;
    border: 1px solid var(--k-line);
    background: var(--k-s1);
    color: var(--k-text);
    font: 400 12.5px/1 var(--k-font);
    display: inline-flex;
    align-items: center;
    gap: 8px;
    white-space: nowrap;
  }
  .pill[aria-checked="true"] {
    border-color: var(--k-cyan);
    box-shadow: 0 0 0 1px var(--k-cyan);
  }
  .dots {
    display: inline-flex;
    gap: 3px;
  }
  .dots span {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    box-shadow: inset 0 0 0 1px rgba(127, 127, 127, 0.45);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .acts.end {
    justify-content: flex-end;
  }
  .hint {
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .err {
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-bad);
  }
  .editor {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding-top: 10px;
    border-top: 1px solid var(--k-line-soft);
  }
  .name {
    display: flex;
    align-items: center;
    gap: 10px;
    font: 500 13px/18px var(--k-font);
  }
  .name .input {
    width: 240px;
  }
  .roles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(230px, 1fr));
    gap: 6px 16px;
  }
  .role {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .role input[type="color"] {
    width: 28px;
    height: 22px;
    padding: 0;
    border: 1px solid var(--k-line);
    border-radius: 6px;
    background: transparent;
    flex: none;
  }
  .rl {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .hex {
    font: 400 11.5px/16px var(--k-mono);
    color: var(--k-text3);
  }
</style>
