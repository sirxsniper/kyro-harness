// The session protocol's events applied to a transcript and a state: plain
// data, no framework, so the store (store.svelte.ts) and the tests share it.
// The rules are the console page's (internal/remote: mirror.go, link.go).
//
// A streamed reply comes as many appends to one item: each finds its item
// through an index by id (not a walk of the whole transcript), and the open
// prompt is looked for among the prompts alone, so a long session costs
// the same per frame as a short one.

import type { CommandAckEvent, Item, ProtocolEvent, StateParts } from "../contract";

export interface Transcript {
  /** Every item, in the order added: an item always after its parent. */
  items: Item[];
  /** Items left out at the top of a long transcript. */
  omitted: number;
  state: Partial<StateParts>;
}

export function emptyTranscript(): Transcript {
  return { items: [], omitted: 0, state: {} };
}

const promptKinds = new Set(["permission", "question", "field", "picker"]);

/** A transcript's index: its items by id, and its prompts in order. The
 * items are the transcript's own (through the store's reactive proxy when
 * it has one), so changing one through the index is seen. */
interface Index {
  items: Item[]; // the array it was built from
  byId: Map<string, Item>;
  prompts: Item[];
}

const indexes = new WeakMap<Transcript, Index>();

function build(t: Transcript): Index {
  const ix: Index = { items: t.items, byId: new Map(), prompts: [] };
  for (let i = 0; i < t.items.length; i++) {
    const it = t.items[i];
    ix.byId.set(it.id, it);
    if (promptKinds.has(it.kind)) ix.prompts.push(it);
  }
  indexes.set(t, ix);
  return ix;
}

/** The index of t, built again when its items were replaced. */
function index(t: Transcript): Index {
  const ix = indexes.get(t);
  return ix && ix.items === t.items ? ix : build(t);
}

/** The item called id, or undefined. */
export function itemOf(t: Transcript, id: string): Item | undefined {
  return index(t).byId.get(id);
}

/** Applies one event; returns the command result it carried, if any. */
export function apply(t: Transcript, ev: ProtocolEvent): CommandAckEvent | undefined {
  switch (ev.type) {
    case "snapshot":
      t.items = ev.items.map((it) => ({ ...it, fields: { ...(it.fields as object) } }) as Item);
      t.omitted = ev.omitted ?? 0;
      t.state = { ...(ev.state ?? {}) };
      build(t);
      return;
    case "item_add": {
      const ix = index(t);
      const it = { id: ev.id, kind: ev.kind, parent: ev.parent, fields: { ...ev.fields } } as Item;
      const old = ix.byId.get(ev.id);
      if (old) {
        const i = t.items.indexOf(old);
        t.items[i] = it;
        const added = t.items[i]; // the store's proxy of it
        ix.byId.set(ev.id, added);
        const p = ix.prompts.indexOf(old);
        if (p >= 0) ix.prompts.splice(p, 1);
        if (promptKinds.has(ev.kind)) {
          ix.prompts = t.items.filter((x) => promptKinds.has(x.kind));
        }
        return;
      }
      t.items.push(it);
      const added = t.items[t.items.length - 1];
      ix.byId.set(ev.id, added);
      if (promptKinds.has(ev.kind)) ix.prompts.push(added);
      return;
    }
    case "item_update": {
      const it = itemOf(t, ev.id);
      if (!it) return;
      const f = it.fields as Record<string, unknown>;
      for (const [k, v] of Object.entries(ev.fields)) {
        if (v === null) delete f[k];
        else f[k] = v;
      }
      return;
    }
    case "item_append": {
      const it = itemOf(t, ev.id);
      if (!it) return;
      const f = it.fields as Record<string, unknown>;
      const cur = f[ev.field];
      f[ev.field] = (typeof cur === "string" ? cur : "") + ev.text;
      return;
    }
    case "item_remove":
      t.items = without(t.items, new Set([ev.id]));
      build(t);
      return;
    case "item_truncate": {
      const from = t.items.findIndex((x) => x.id === ev.id && !x.parent);
      if (from < 0) return;
      const gone = new Set(t.items.slice(from).filter((x) => !x.parent).map((x) => x.id));
      t.items = without(t.items, gone);
      build(t);
      return;
    }
    case "state": {
      const { type: _type, ...parts } = ev;
      Object.assign(t.state, parts);
      return;
    }
    case "command_ack":
      return ev;
  }
}

/** items without the ones in gone and everything under them. */
function without(items: Item[], gone: Set<string>): Item[] {
  return items.filter((x) => {
    if (gone.has(x.id) || (x.parent && gone.has(x.parent))) {
      gone.add(x.id);
      return false;
    }
    return true;
  });
}

/** The prompt the session waits on: the newest prompt item not resolved.
 * In a reactive context it depends on the transcript's length (a prompt
 * added or gone) and on its prompts' resolved alone. */
export function openPrompt(t: Transcript): Item | undefined {
  void t.items.length;
  const prompts = index(t).prompts;
  for (let i = prompts.length - 1; i >= 0; i--) {
    const it = prompts[i];
    if (!(it.fields as { resolved?: unknown }).resolved) return it;
  }
  return undefined;
}

/** Every prompt the session waits on, the oldest first: the newest is
 * openPrompt; the rest wait behind it ("1 more waiting"). */
export function openPrompts(t: Transcript): Item[] {
  void t.items.length;
  return index(t).prompts.filter((it) => !(it.fields as { resolved?: unknown }).resolved);
}
