import { EventsOn } from "../wailsjs/runtime/runtime";

// After a group join (app_relay_join.go) the backend emits "relay:data-reload"
// when the data was emptied, merged or replaced: the shell reloads its sites,
// months and lists without restarting. Throttled: one reload in flight, at
// least minIntervalMs between two, a burst collapses into one trailing reload;
// unsubscribing cancels what is pending.

export const RELAY_DATA_RELOAD_EVENT = "relay:data-reload";

type Subscribe = (name: string, handler: () => void) => () => void;

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

const nativeSubscribe: Subscribe = (name, handler) => (isNative() ? EventsOn(name, handler) : () => undefined);

export function subscribeDataReload(
  reload: () => Promise<void>,
  { subscribe = nativeSubscribe, minIntervalMs = 2000 }: { subscribe?: Subscribe; minIntervalMs?: number } = {},
): () => void {
  let running = false;
  let wanted = false;
  let stopped = false;
  let last = -Infinity;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const run = async () => {
    timer = undefined;
    if (stopped || running) return;
    const wait = last + minIntervalMs - Date.now();
    if (wait > 0) {
      timer = setTimeout(() => void run(), wait);
      return;
    }
    running = true;
    wanted = false;
    last = Date.now();
    try {
      await reload();
    } catch {
      // The next event (or the next page load) tries again.
    } finally {
      running = false;
      if (wanted && !stopped && timer === undefined) void run();
    }
  };
  const unsubscribe = subscribe(RELAY_DATA_RELOAD_EVENT, () => {
    wanted = true;
    if (!running && timer === undefined) void run();
  });
  return () => {
    stopped = true;
    if (timer !== undefined) clearTimeout(timer);
    unsubscribe();
  };
}
