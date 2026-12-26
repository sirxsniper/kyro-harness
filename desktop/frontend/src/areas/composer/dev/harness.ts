// A page to work on the composer alone against the mock backend (npm run
// dev, then /src/areas/composer/dev/harness.html). Not in the build.
import { mount } from "svelte";
import "../../../app.css";
import Harness from "./Harness.svelte";

mount(Harness, { target: document.getElementById("app")! });
