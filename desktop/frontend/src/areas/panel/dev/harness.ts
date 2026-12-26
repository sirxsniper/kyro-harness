// The panel area's harness (development only, never built): the right
// panel and the views against the mock backend, a session filled with work
// in progress. Open /src/areas/panel/dev/harness.html on `npm run dev`;
// ?view=work|changes|sessions|pictures picks the main view, ?tab= the panel's
// tab, ?theme=light the light theme.
import { mount } from "svelte";
import "../../../app.css";
import Harness from "./Harness.svelte";

mount(Harness, { target: document.getElementById("app")! });
