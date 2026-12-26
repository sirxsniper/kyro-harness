// The backend the app uses: the real one inside Kyro Desktop's window, the
// mock in a plain browser (npm run mock, the frontend tests) or with ?mock
// in the address.

import type { Backend } from "../contract/api";
import { mockBackend } from "./mock";
import { wailsBackend } from "./wails";

export function inWindow(): boolean {
  const w = window as unknown as { chrome?: { webview?: unknown }; webkit?: { messageHandlers?: unknown } };
  return !!(w.chrome?.webview || w.webkit?.messageHandlers);
}

export function useMock(): boolean {
  return import.meta.env.MODE === "mock" || new URLSearchParams(location.search).has("mock") || !inWindow();
}

export const backend: Backend = useMock() ? mockBackend() : wailsBackend();
