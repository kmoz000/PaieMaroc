import { useEffect, useState } from "react";
import { GetEmployeePhoto, GetEmployeePhotoThumbs } from "../wailsjs/go/main/App";

// Employee photo thumbnails for the lists: fetched once per id (one request
// in flight, only ids not yet known), kept for the session and replaced when
// this window changes a photo. "" = the employee has no photo.

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

const thumbs = new Map<string, string>();
const listeners = new Set<() => void>();
let inFlight: Promise<void> | null = null;
let queued = new Set<string>();
const loading = new Set<string>();

function emit() {
  listeners.forEach((listener) => listener());
}

async function drain(): Promise<void> {
  while (queued.size) {
    const ids = [...queued].slice(0, 1000);
    ids.forEach((id) => {
      queued.delete(id);
      loading.add(id);
    });
    try {
      const found = ((await GetEmployeePhotoThumbs(ids)) ?? {}) as Record<string, string>;
      ids.forEach((id) => thumbs.set(id, found[id] ?? ""));
    } catch {
      ids.forEach((id) => thumbs.set(id, "")); // no photo shown rather than retry loops
    }
    ids.forEach((id) => loading.delete(id));
    emit();
  }
}

/** Requests the thumbnails of ids not yet known. */
export function loadEmployeeThumbs(ids: string[]): Promise<void> {
  if (!isNative()) return Promise.resolve();
  ids.forEach((id) => {
    if (id && !thumbs.has(id) && !loading.has(id)) queued.add(id);
  });
  if (!queued.size) return inFlight ?? Promise.resolve();
  if (!inFlight) {
    inFlight = drain().finally(() => {
      inFlight = null;
    });
  }
  return inFlight;
}

/** Records a photo change made here (thumbnail derived again on next load). */
export function forgetEmployeeThumb(id: string) {
  thumbs.delete(id);
  void loadEmployeeThumbs([id]);
}

/** Test hook: empties the cache. */
export function resetEmployeeThumbs() {
  thumbs.clear();
  queued = new Set();
  loading.clear();
  inFlight = null;
}

let scheduled = false;

/**
 * Lookup for virtual lists: asking for a row's thumbnail queues its id (the
 * rendered rows only, one batched request), and the list re-renders when
 * thumbnails arrive. Returns undefined while unknown or without photo.
 */
export function useEmployeeThumbLookup(): (id: string) => string | undefined {
  const [, setVersion] = useState(0);
  useEffect(() => {
    const listener = () => setVersion((v) => v + 1);
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  }, []);
  return (id: string) => {
    const thumb = thumbs.get(id);
    if (thumb === undefined && id && isNative() && !queued.has(id) && !loading.has(id)) {
      queued.add(id);
      if (!scheduled) {
        scheduled = true;
        setTimeout(() => {
          scheduled = false;
          void loadEmployeeThumbs([]);
        }, 0);
      }
    }
    return thumb || undefined;
  };
}

/** Full-size photo (base64 JPEG, "" = none). */
export async function fetchEmployeePhoto(id: string): Promise<string> {
  if (!isNative()) return "";
  return (await GetEmployeePhoto(id)) ?? "";
}
