// A page to work on the settings area alone against the mock backend (npm
// run dev, then /src/areas/settings/dev/settings.html, ?firstrun for the
// first run, ?section=keyboard for a section). Not in the build.
import { mount } from "svelte";
import "../../../app.css";
import Harness from "./Harness.svelte";

mount(Harness, { target: document.getElementById("app")! });
