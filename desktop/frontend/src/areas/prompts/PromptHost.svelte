<script lang="ts">
  // The open prompt of the session on screen (design spec 6h, 8g): a
  // permission card, an every-time guard, a question ("Kyro asks": a plan, a
  // goal's criteria, a change of checks, a workflow's stop), a field or a
  // picker, docked where the message box was; the trust question and the
  // fork question as dialogs. Every answer goes through the contract's
  // answer command. Keys typed in the first 600 ms, or while the message is
  // being written, go into the message (held), never into the card.
  import { untrack } from "svelte";
  import type { Item, Mode } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import PermissionCard from "./cards/PermissionCard.svelte";
  import QuestionCard from "./cards/QuestionCard.svelte";
  import FieldCard from "./cards/FieldCard.svelte";
  import PickerCard from "./cards/PickerCard.svelte";
  import TrustDialog from "./dialogs/TrustDialog.svelte";
  import ForkDialog from "./dialogs/ForkDialog.svelte";
  import SignInDialog from "./dialogs/SignInDialog.svelte";
  import ReplaceGoalDialog from "./dialogs/ReplaceGoalDialog.svelte";
  import { claimed, giveBack, popoverAsks, typedKey, typing, watchTyping, type Answer, type Gate } from "./held.svelte";
  import { nextMode, pickerKind, settleMs, tail, typingHoldMs } from "./logic";
  import { shell } from "./app";
  import { draftOf } from "../composer/draft.svelte";

  let { session }: { session: Session } = $props();
  const app = shell();

  type Card = { onkey: (e: KeyboardEvent) => void; focusFirst: () => void };

  const prompt = $derived(session.prompt);
  // a picker a composer popover asked for is the popover's to answer
  const open = $derived(prompt && !claimed.has(prompt.id) && !(prompt.kind === "picker" && popoverAsks.has(session.id)) ? prompt : undefined);
  const openId = $derived(open?.id);
  const mode = $derived((session.status?.mode ?? "ask") as Mode);
  const folder = $derived(session.status?.folder || session.info?.folder || "");
  // The subagent a permission card asks for ("agent 4"): the running agent
  // of the role the card names, the newest when there are more.
  const agentName = $derived.by(() => {
    const sub = open?.kind === "permission" ? (open as Item<"permission">).fields.sub : "";
    if (!sub) return "";
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      const f = it.fields as { role?: string; state?: string; title?: string };
      if (it.kind === "agent" && f.role === sub && f.state === "running") return f.title ?? "";
    }
    return "";
  });
  // Cards waiting behind this one (a field the engine may send; see the report).
  const waiting = $derived(Number((open?.fields as { waiting?: number } | undefined)?.waiting ?? 0));
  const modal = $derived(open?.kind === "picker" && pickerKind((open as Item<"picker">).fields) !== "picker");
  // Only what arrives unasked holds keys (the terminal holds its permission
  // and question boxes): a picker or a field the user just opened takes them
  // at once; the trust question, which opens by itself, settles too.
  const holds = $derived(
    open?.kind === "permission" || open?.kind === "question" || (open?.kind === "picker" && pickerKind((open as Item<"picker">).fields) === "trust"),
  );

  let card = $state<Card>();
  let pending = $state(false);
  let error = $state("");
  let taken = $state(false);
  let heldText = $state("");
  let heldAt = $state(-Infinity);
  let tick = $state(0);
  let shownAt = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const now = () => performance.now();
  const typedAt = () => Math.max(typing.at, heldAt);

  const gate: Gate = {
    settling: () => holds && now() - shownAt < settleMs,
    holding: () => holds && (now() - shownAt < settleMs || (!taken && now() - typedAt() < typingHoldMs)),
    hold(e) {
      if (typedKey(e)) {
        e.preventDefault();
        heldText = e.key === "Backspace" ? heldText.slice(0, -1) : heldText + e.key;
        heldAt = now();
        schedule();
      } else if (e.key === "Enter" || e.key === "Escape" || /^[0-9]$/.test(e.key)) {
        e.preventDefault(); // neither sends nor answers while the card holds
      }
    },
    take() {
      taken = true;
    },
  };

  // Typing held by the card: the end of the message with the keys kept for
  // it, while they are typed: what the message box holds (its draft, with
  // the letters typed before the card took its place) and the keys held
  // after them. (Typing that stays in the message box, which keeps the
  // focus while it is written, is the composer's to show.)
  const heldShown = $derived.by(() => {
    void tick;
    if (taken || !heldText || now() - heldAt >= typingHoldMs) return "";
    const text = draftOf(session.id).text + heldText;
    return text.trim() ? tail(text, 40) : "";
  });

  /** Wakes when the hold ends: the card takes the keys then. */
  function schedule() {
    clearTimeout(timer);
    const until = Math.max(shownAt + settleMs, taken ? 0 : typedAt() + typingHoldMs);
    timer = setTimeout(
      () => {
        tick++;
        if (gate.holding()) schedule();
        else takeFocus();
      },
      Math.max(0, until - now()) + 20,
    );
  }

  function composerFocused(): boolean {
    const a = document.activeElement;
    return a instanceof HTMLTextAreaElement && !a.closest("[data-kdp]");
  }

  function takeFocus() {
    const a = document.activeElement;
    // Someone moved on to another field (the find bar, a dialog): leave them there.
    if (a && a !== document.body && !composerFocused() && !a.closest("[data-kdp]")) return;
    card?.focusFirst();
  }

  $effect(() => {
    const id = openId;
    if (!id) return;
    untrack(() => {
      shownAt = now();
      taken = false;
      heldText = "";
      heldAt = -Infinity;
      pending = false;
      error = "";
      watchTyping();
      // A card closes any popover (design spec 6h).
      for (const p of document.querySelectorAll<HTMLElement>(":popover-open")) p.hidePopover?.();
      queueMicrotask(() => {
        // The card takes the keys once it settles; until then they are held
        // (the message box keeps its own while it has the focus).
        if (!untrack(() => holds)) {
          takeFocus();
          return;
        }
        if (!composerFocused() && !untrack(() => modal)) (document.querySelector<HTMLElement>(`[data-kdp-prompt="${CSS.escape(id)}"] [data-kdp]`) ?? null)?.focus();
        schedule();
      });
    });
    return () => {
      clearTimeout(timer);
      const text = untrack(() => heldText);
      if (text) giveBack(session.id, text);
    };
  });

  // The composer gives a docked card its place (the shell's ui.docked).
  $effect(() => {
    if (!app) return;
    app.ui.docked = !!open && !modal;
    return () => {
      app.ui.docked = false;
    };
  });

  // Keys that reach the window with nothing focused go to the card.
  function stray(e: KeyboardEvent) {
    if (!card || modal || e.defaultPrevented) return;
    const t = e.target as HTMLElement | null;
    if (t && t !== document.body && t !== document.documentElement) return;
    card.onkey(e);
  }

  async function answer(a: Answer) {
    const p = open;
    if (!p || pending) return;
    pending = true;
    error = "";
    try {
      const ack = await session.send({ type: "answer", request_id: p.id, ...a });
      if (ack.status === "refused") {
        error = ack.message || "That answer was not taken.";
        pending = false;
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
      pending = false;
    }
  }

  /** Closes the open picker, then runs a command (the bench with your own prompt). */
  async function runAfter(name: string, args: string) {
    await answer({ dismiss: true });
    if (error) return;
    const ack = await session.send({ type: "run_command", name, args }).catch((e) => ({ status: "refused" as const, message: String(e) }));
    if (ack.status === "refused") error = ack.message || "Kyro did not run that.";
  }

  async function cycleMode() {
    const ack = await session.send({ type: "set_control", name: "mode", value: nextMode(mode) }).catch((e) => ({ status: "refused", message: String(e) }));
    if (ack.status === "refused") error = ack.message || "The mode did not change.";
  }
</script>

<svelte:window onkeydown={stray} />

{#snippet held()}
  {#if heldShown}
    <div class="kdp-held" aria-live="polite">
      <span class="mark" aria-hidden="true">›</span><span class="typed">{heldShown}</span><span>· kept in your message · the card answers when you stop typing</span>
    </div>
  {/if}
{/snippet}

{#if open}
  {#key open.id}
    <div class={["dock", { modal }]} data-kdp-prompt={open.id}>
      {#if open.kind === "permission"}
        <PermissionCard bind:this={card} item={open as Item<"permission">} agent={agentName} {mode} {folder} {waiting} {pending} {error} {gate} {answer} {cycleMode} {held} />
      {:else if open.kind === "question"}
        <QuestionCard bind:this={card} item={open as Item<"question">} {waiting} {pending} {error} {gate} {answer} {held} />
      {:else if open.kind === "field"}
        <FieldCard bind:this={card} item={open as Item<"field">} {pending} {error} {gate} {answer} {held} />
      {:else if open.kind === "picker"}
        {const kind = $derived(pickerKind((open as Item<"picker">).fields))}
        {#if kind === "trust"}
          <TrustDialog item={open as Item<"picker">} {folder} {pending} {error} {gate} {answer} />
        {:else if kind === "fork"}
          <ForkDialog item={open as Item<"picker">} {pending} {error} {gate} {answer} />
        {:else if kind === "signin"}
          <SignInDialog item={open as Item<"picker">} {pending} {error} {gate} {answer} />
        {:else if kind === "replace-goal"}
          <ReplaceGoalDialog item={open as Item<"picker">} {pending} {error} {gate} {answer} />
        {:else}
          <PickerCard bind:this={card} item={open as Item<"picker">} {pending} {error} {gate} {answer} {held} command={runAfter} />
        {/if}
      {/if}
    </div>
  {/key}
{/if}

<style>
  .dock {
    flex: none;
    padding: 8px 28px 12px;
  }
  .dock.modal {
    display: contents;
  }
  @media (max-width: 720px) {
    .dock {
      padding: 8px 12px 12px;
    }
  }
</style>
