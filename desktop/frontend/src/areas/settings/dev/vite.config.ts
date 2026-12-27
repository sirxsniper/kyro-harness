// The settings dev page's own server, beside other dev servers of this
// project: its own dependency cache, the port given.
//   npx vite --config src/areas/settings/dev/vite.config.ts --port <free>
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

const root = new URL("../../../../", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1");

export default defineConfig({
  root,
  mode: "mock",
  cacheDir: root + "node_modules/.vite-settings-dev",
  server: { host: "127.0.0.1", strictPort: true },
  plugins: [svelte({ configFile: root + "svelte.config.js" })],
});
