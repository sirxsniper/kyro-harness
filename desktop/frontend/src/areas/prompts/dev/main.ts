// The prompts area's own page for work and checks in a plain browser
// (npm run dev, then /src/areas/prompts/dev/): every card, dialog and line
// against the mock backend. Not part of the app's build.
import { mount } from "svelte";
import "../../../app.css";
import Dev from "./Dev.svelte";

mount(Dev, { target: document.getElementById("app")! });
