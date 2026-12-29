<script lang="ts">
  // The picture viewer over the conversation (app.ui.picture): a picture Kyro
  // Cloud made, clicked in its row or in a reopened conversation's history,
  // opens here, among the session's pictures (the Pictures tab's: ← → through
  // them) when the tab lists it, else on its own. The conversation under it
  // is not touched: a song plays on, the place it was read at is kept, and
  // closing the viewer leaves it as it was. The list is taken as it is when
  // opened (a picture coming in meanwhile does not move the one shown).
  import { getApp } from "../shell/app.svelte";
  import { viewerList } from "./media";

  const app = getApp();
  const want = app.ui.picture;
  const session = want ? app.sessions.get(want.session) : undefined;
  const start = viewerList(session?.t.state.desktop?.pictures ?? [], want?.blob ?? "", want?.alone);
  const pictures = $state.raw(start.pictures);
  let index = $state(start.index);

  function closed() {
    if (app.ui.picture === want) app.ui.picture = undefined;
  }
</script>

{#if pictures.length}
  {#await import("../panel/pictures/Lightbox.svelte") then m}
    <m.default {pictures} bind:index onclose={closed} root={session?.info?.folder} />
  {/await}
{/if}
