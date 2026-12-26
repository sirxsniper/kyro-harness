// One clock for the times that tick (a running command, the turn's time):
// it runs only while something that ticks is on screen, once a second,
// and not while the window is hidden. Use it in an effect:
//   $effect(() => (running ? clock.use() : undefined));

class Clock {
  now = $state(Date.now());
  private users = 0;
  private timer: ReturnType<typeof setInterval> | undefined;

  use(): () => void {
    if (this.users++ === 0) {
      this.now = Date.now();
      this.timer = setInterval(() => {
        if (document.visibilityState !== "hidden") this.now = Date.now();
      }, 1000);
    }
    return () => {
      if (--this.users === 0) {
        clearInterval(this.timer);
        this.timer = undefined;
      }
    };
  }
}

export const clock = new Clock();
