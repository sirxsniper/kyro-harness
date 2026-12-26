// The session protocol's events applied to a transcript and a state: plain
// data, no framework, so the store (store.svelte.ts) and the tests share it.
// The rules are the console page's (internal/remote: mirror.go, link.go).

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

/** Applies one event; returns the command result it carried, if any. */
export function apply(t: Transcript, ev: ProtocolEvent): CommandAckEvent | undefined {
  switch (ev.type) {
    case "snapshot":
      t.items = ev.items.map((it) => ({ ...it, fields: { ...(it.fields as object) } }) as Item);
      t.omitted = ev.omitted ?? 0;
      t.state = { ...(ev.state ?? {}) };
      return;
    case "item_add": {
      const i = t.items.findIndex((x) => x.id === ev.id);
      const it = { id: ev.id, kind: ev.kind, parent: ev.parent, fields: { ...ev.fields } } as Item;
      if (i >= 0) t.items[i] = it;
      else t.items.push(it);
      return;
    }
    case "item_update": {
      const it = t.items.find((x) => x.id === ev.id);
      if (!it) return;
      const f = it.fields as Record<string, unknown>;
      for (const [k, v] of Object.entries(ev.fields)) {
        if (v === null) delete f[k];
        else f[k] = v;
      }
      return;
    }
    case "item_append": {
      const it = t.items.find((x) => x.id === ev.id);
      if (!it) return;
      const f = it.fields as Record<string, unknown>;
      const cur = f[ev.field];
      f[ev.field] = (typeof cur === "string" ? cur : "") + ev.text;
      return;
    }
    case "item_remove":
      t.items = without(t.items, new Set([ev.id]));
      return;
    case "item_truncate": {
      const from = t.items.findIndex((x) => x.id === ev.id && !x.parent);
      if (from < 0) return;
      const gone = new Set(t.items.slice(from).filter((x) => !x.parent).map((x) => x.id));
      t.items = without(t.items, gone);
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

/** The prompt the session waits on: the newest prompt item not resolved. */
export function openPrompt(t: Transcript): Item | undefined {
  for (let i = t.items.length - 1; i >= 0; i--) {
    const it = t.items[i];
    if ((it.kind === "permission" || it.kind === "question" || it.kind === "field" || it.kind === "picker") && !(it.fields as { resolved?: unknown }).resolved) {
      return it;
    }
  }
  return undefined;
}
