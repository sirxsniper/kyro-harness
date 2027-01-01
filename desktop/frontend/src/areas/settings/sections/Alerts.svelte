<script lang="ts">
  // Alerts (SettingsAppearance board): when Kyro calls you (the engine's
  // Alerts row: it decides when) and how the window shows it (its prefs:
  // system notifications, the taskbar button).
  import { settings } from "../ctx.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";

  const { engine, prefs, app } = settings();
  // A Mac's notifications are macOS's, and it has no taskbar.
  const mac = $derived(app.platform === "darwin");

  // The engine's words (bell and notification, bell only, off) as the window says them.
  const alerts = $derived.by(() => {
    const v = engine.value("alerts").toLowerCase();
    if (!v) return undefined;
    return v.startsWith("off") ? "Off" : v.startsWith("bell only") ? "Bell only" : "Bell and notification";
  });
</script>

<div class="group">
  <h3 class="caption">When Kyro needs you</h3>
  <div class="card">
    {#if engine.usable}
      <Row
        label="Alerts"
        desc="When a card waits more than a minute into a turn, or work over a minute ends; not while you are looking; at most one every 15 s. The attention hook runs even when this is off."
        said={engine.said.alerts}>
        <Segmented
          label="Alerts"
          options={[
            { value: "Bell and notification", label: "Sound and notification" },
            { value: "Bell only", label: "Sound only" },
            { value: "Off", label: "Off" },
          ]}
          value={alerts}
          busy={engine.busy === "alerts"}
          disabled={engine.busy !== "" && engine.busy !== "alerts"}
          onchange={(v) => engine.change("alerts", [{ pick: v }])} />
      </Row>
    {/if}
    <Row
      label="Notifications"
      desc={mac
        ? "macOS's own notifications, titled as Kyro says (“Kyro needs you · kyro-console”); a click shows the session. macOS asks once whether to allow them."
        : "Windows' own notifications, titled as Kyro says (“Kyro needs you · kyro-console”); a click shows the session."}
      said={prefs.said.notify}>
      <Segmented
        label="Notifications"
        options={[
          { value: "background", label: "When the window is in the background" },
          { value: "always", label: "Always" },
          { value: "never", label: "Never" },
        ]}
        value={prefs.p.notify}
        onchange={(v) => prefs.set({ notify: v })} />
    </Row>
    {#if !mac}
      <Row
        label="Taskbar progress"
        desc="The taskbar button shows progress while Kyro works and turns yellow while a card needs you; it flashes when the window is in the background."
        said={prefs.said.taskbarProgress}>
        <span class="state-word">{prefs.p.taskbarProgress !== false ? "On" : "Off"}</span>
        <Toggle label="Taskbar progress" checked={prefs.p.taskbarProgress !== false} onchange={(v) => prefs.set({ taskbarProgress: v })} />
      </Row>
    {/if}
  </div>
</div>
