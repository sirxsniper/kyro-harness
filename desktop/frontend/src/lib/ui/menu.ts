// A menu's rows (Menu.svelte): an action, a caption, or a separator.
import type { IconName } from "./icons";

export type MenuItem =
  | {
      label: string;
      icon?: IconName;
      /** A keycap on the right ("Ctrl+N"). */
      kbd?: string;
      /** A quiet value on the right (".md"). */
      hint?: string;
      danger?: boolean;
      disabled?: boolean;
      checked?: boolean;
      run: () => void;
    }
  | { caption: string }
  | { separator: true };
