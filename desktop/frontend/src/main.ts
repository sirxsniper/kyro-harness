// Starts the app with the backend of where it runs: Kyro Desktop's window
// (Wails), or the mock in a plain browser (npm run mock, ?mock). Production
// builds carry no mock (vite.config.ts swaps it for nothing).
import { mount } from "svelte";
import "./app.css";
import App from "./App.svelte";
import { backend } from "./lib/backend";
import { caretRests } from "./lib/ui/caret";

caretRests();
mount(App, { target: document.getElementById("app")!, props: { backend } });
