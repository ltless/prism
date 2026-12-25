"use client";

import { useEffect, useState } from "react";
import { COL_QUERIES } from "./mediaGridLayout";

export function useColumnCount(): number {
  const [cols, setCols] = useState(2);
  useEffect(() => {
    const ac = new AbortController();
    const mqls = COL_QUERIES.map(([q, n]) => ({ m: window.matchMedia(q), n }));
    const update = () => {
      for (const { m, n } of mqls) if (m.matches) return setCols(n);
      setCols(2);
    };
    update();
    mqls.forEach(({ m }) => m.addEventListener("change", update, { signal: ac.signal }));
    return () => ac.abort();
  }, []);
  return cols;
}
