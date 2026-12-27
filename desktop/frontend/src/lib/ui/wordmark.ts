// The KYRO pixel wordmark (design spec 1b, 9d): its path, and its 192
// pixels for the opening (dust) and the turn-done wave.

export const WORDMARK_PATH =
  "M0 0h4v2h-4zM8 0h4v2h-4zM0 2h4v2h-4zM7 2h4v2h-4zM0 4h9v2h-9zM0 6h9v2h-9zM0 8h4v2h-4zM7 8h4v2h-4zM0 10h4v2h-4zM8 10h4v2h-4zM16 0h4v2h-4zM24 0h4v2h-4zM17 2h4v2h-4zM23 2h4v2h-4zM18 4h8v2h-8zM20 6h4v2h-4zM20 8h4v2h-4zM20 10h4v2h-4zM32 0h11v2h-11zM32 2h4v2h-4zM40 2h4v2h-4zM32 4h4v2h-4zM40 4h4v2h-4zM32 6h11v2h-11zM32 8h4v2h-4zM39 8h4v2h-4zM32 10h4v2h-4zM40 10h4v2h-4zM49 0h10v2h-10zM48 2h4v2h-4zM56 2h4v2h-4zM48 4h4v2h-4zM56 4h4v2h-4zM48 6h4v2h-4zM56 6h4v2h-4zM48 8h4v2h-4zM56 8h4v2h-4zM49 10h10v2h-10z";

const LETTERS = [
  ["####....####", "####...####.", "#########...", "#########...", "####...####.", "####....####"],
  ["####....####", ".####..####.", "..########..", "....####....", "....####....", "....####...."],
  ["###########.", "####....####", "####....####", "###########.", "####...####.", "####....####"],
  [".##########.", "####....####", "####....####", "####....####", "####....####", ".##########."],
];

export interface Pixel {
  key: string;
  left: number;
  top: number;
  w: number;
  h: number;
  color: string;
  dx: string;
  dy: string;
  dustDur: number;
  dustDelay: number;
  lockDelay: number;
  waveDelay: number;
}

function hash(n: number): number {
  let x = Math.imul(n ^ 0x5bd1e995, 0x27d4eb2d);
  x ^= x >>> 15;
  return (x >>> 0) / 4294967295;
}

function mix(a: string, b: string, t: number): string {
  const p = (s: string, i: number) => parseInt(s.slice(1 + 2 * i, 3 + 2 * i), 16);
  return "#" + [0, 1, 2].map((i) => Math.round(p(a, i) + (p(b, i) - p(a, i)) * t).toString(16).padStart(2, "0")).join("");
}

/** The pixels at u px per pixel column, coloured from a to b. */
export function pixels(u: number, a: string, b: string): Pixel[] {
  const out: Pixel[] = [];
  LETTERS.forEach((rows, li) =>
    rows.forEach((row, y) =>
      [...row].forEach((ch, x) => {
        if (ch !== "#") return;
        const px = li * 16 + x;
        const cell = Math.floor(px / 2);
        const k = px * 131 + y * 17;
        const start = Math.round(hash(k) * 240);
        const lock = 850 + 32 * cell + Math.round(hash(k + 7) * 120);
        out.push({
          key: px + "-" + y,
          left: px * u,
          top: y * 2 * u,
          // a hair wider than the pixel, so fractional sizes leave no seams
          w: u + 0.35,
          h: 2 * u + 0.35,
          color: mix(a, b, Math.min(1, (px + y * 2) / 66)),
          dx: ((hash(k + 3) - 0.5) * 18 * u).toFixed(1) + "px",
          dy: ((hash(k + 5) - 0.5) * 7 * u).toFixed(1) + "px",
          dustDur: lock - start,
          dustDelay: start,
          lockDelay: lock,
          waveDelay: 13 * cell + Math.round(hash(k + 11) * 60),
        });
      }),
    ),
  );
  return out;
}
