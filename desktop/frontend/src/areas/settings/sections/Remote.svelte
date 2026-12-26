<script lang="ts">
  // Remote control (SettingsSafety board, lower half): share the session on
  // screen with the Kyro console (/remote-control), its address as a QR
  // code, who watches, and what a page can do.
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Row from "../ui/Row.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import type { IconName } from "../icons";

  const { engine, open } = settings();
  const remote = $derived(engine.session?.t.state.desktop?.remote);
  const on = $derived(!!remote && remote.state !== "ended");

  const stateLine = $derived.by(() => {
    if (!remote || remote.state === "ended") return remote?.why ? `Off · ${remote.why}` : "Off";
    if (remote.state === "connecting") return "Connecting…";
    if (remote.state === "retrying") return `Not connected, trying again${remote.why ? ` · ${remote.why}` : ""}`;
    const n = remote.viewers ?? 0;
    return n === 0 ? "On · no page is open yet" : `On · ${n} ${n === 1 ? "page" : "pages"} watching`;
  });

  function set(v: boolean) {
    void engine.command("remote", "remote-control", v ? "" : "off").then((r) => {
      // The code only when it started: not when the engine said why it could not (no account sign-in, no console).
      const refused = r.said.some((s) => s.level === "warn" || s.level === "error");
      if (v && r.ok && !refused) open("remote");
    });
  }

  const can: [IconName, string][] = [
    ["text", "Send messages, pictures and files"],
    ["command", "Run commands (not copy, help, worktree, quit or remote control)"],
    ["options", "Change mode, effort, Ultracode, Filters, models and subagents"],
    ["checks", "Answer every card; the first answer wins"],
    ["close", "Stop, take back and answer now"],
    ["lock", "It never loads a model."],
  ];
</script>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group">
    <h3 class="caption">This session</h3>
    <div class="card">
      <Row
        label="Share this session to your phone"
        desc="Open it from your phone, or any browser signed in to your Kyro account, through the Kyro console."
        note="Needs your Kyro account sign-in (not an API key) and two-step sign-in on the console."
        noteLevel="quiet"
        said={engine.said.remote}>
        {#snippet extra()}
          <span class={["state", { live: remote?.state === "connected", wait: remote?.state === "retrying" || remote?.state === "connecting" }]}>
            <span class={["dot", remote?.state === "connected" ? "ok" : remote?.state === "retrying" ? "warn" : on ? "cyan" : ""]} aria-hidden="true"></span>
            {stateLine}
          </span>
        {/snippet}
        {#if on}
          <button type="button" class="btn small" onclick={() => open("remote")}><Icon name="qr" size={14} />Show the code</button>
        {/if}
        <span class="state-word">{on ? "On" : "Off"}</span>
        <Toggle
          label="Remote control for this session"
          checked={on}
          busy={engine.busy === "remote"}
          disabled={engine.busy !== "" && engine.busy !== "remote"}
          onchange={set} />
      </Row>
      <Row label="What a page can do" desc="A page goes through the same permission checks as this window.">
        {#snippet extra()}
          <ul class="can">
            {#each can as [icon, text] (text)}
              <li><Icon name={icon} size={14} />{text}</li>
            {/each}
          </ul>
        {/snippet}
      </Row>
    </div>
  </div>
{/if}

<style>
  .state {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    margin-top: 6px;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .state.live {
    color: var(--k-ok-text);
  }
  .state.wait {
    color: var(--k-warn-text);
  }
  .can {
    list-style: none;
    margin: 8px 0 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: 6px 16px;
    font: 400 13px/20px var(--k-font);
    color: var(--k-text);
  }
  .can li {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .can li :global(svg) {
    color: var(--k-text3);
  }
</style>
