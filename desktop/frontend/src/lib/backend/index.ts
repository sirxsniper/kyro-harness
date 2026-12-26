// The backend the app uses: the real one inside Kyro Desktop's window, the
// mock in a plain browser (npm run mock, npm run dev, the frontend tests) or
// with ?mock in the address. A production build never carries the mock:
// MODE is fixed at build time, so its import is dropped and no chunk of it
// is made (the window always has the real backend).

import type { Backend } from "../contract/api";
import { wailsBackend } from "./wails";

export function inWindow(): boolean {
  const w = window as unknown as { chrome?: { webview?: unknown }; webkit?: { messageHandlers?: unknown } };
  return !!(w.chrome?.webview || w.webkit?.messageHandlers);
}

export function useMock(): boolean {
  if (import.meta.env.MODE === "production") return false;
  return import.meta.env.MODE === "mock" || new URLSearchParams(location.search).has("mock") || !inWindow();
}

export const backend: Backend =
  import.meta.env.MODE !== "production" && useMock() ? (await import("./mock")).mockBackend() : wailsBackend();
