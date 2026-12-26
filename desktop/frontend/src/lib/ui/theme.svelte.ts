// The theme the window shows now (dark or light, after "system" is
// resolved) and the motion it allows: the shell keeps these up to date;
// components that compute colours or choose motion read them.

export const look = $state({
  resolved: "dark" as "dark" | "light",
  /** full, reduced (the system's wish counts), off */
  motion: "full" as "full" | "reduced" | "off",
});
