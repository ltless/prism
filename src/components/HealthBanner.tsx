"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { WifiSlash } from "@phosphor-icons/react";

const HEALTH_POLL_MS = 30_000;
const HEALTH_TIMEOUT_MS = 5_000;

/** Polls the Go backend health endpoint and warns when it is unreachable. */
export function HealthBanner() {
  const [offline, setOffline] = useState(false);
  const inFlight = useRef<AbortController | null>(null);

  const checkHealth = useCallback(async () => {
    inFlight.current?.abort();
    const controller = new AbortController();
    inFlight.current = controller;
    const timer = setTimeout(() => controller.abort(), HEALTH_TIMEOUT_MS);
    try {
      const res = await fetch("/api/v1/health", { cache: "no-store", signal: controller.signal });
      let ok = res.ok;
      if (ok) {
        const body = await res.json().catch(() => null);
        ok = body?.status === "ok";
      }
      setOffline(!ok);
    } catch {
      if (!controller.signal.aborted || inFlight.current === controller) {
        // Ignore aborts caused by a superseding check; a timeout still lands here.
        if (inFlight.current === controller) setOffline(true);
      }
    } finally {
      clearTimeout(timer);
    }
  }, []);

  useEffect(() => {
    const initial = setTimeout(() => void checkHealth(), 0);
    const interval = setInterval(() => void checkHealth(), HEALTH_POLL_MS);
    const onOnline = () => void checkHealth();
    const onOffline = () => setOffline(true);
    window.addEventListener("online", onOnline);
    window.addEventListener("offline", onOffline);
    return () => {
      clearTimeout(initial);
      clearInterval(interval);
      window.removeEventListener("online", onOnline);
      window.removeEventListener("offline", onOffline);
      inFlight.current?.abort();
    };
  }, [checkHealth]);

  if (!offline) return null;

  return (
    <div
      role="status"
      aria-live="polite"
      className="mx-4 mt-3 flex items-center justify-between gap-3 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-[12px] text-main-text md:mx-10"
    >
      <span className="flex items-center gap-2">
        <WifiSlash size={14} weight="regular" className="text-amber-500" />
        Can&apos;t reach the Prism server. Changes may not save.
      </span>
      <button
        type="button"
        onClick={() => void checkHealth()}
        className="cursor-pointer rounded-full px-2.5 py-1 text-[11px] font-medium text-muted-text hover:text-main-text"
      >
        Retry
      </button>
    </div>
  );
}
