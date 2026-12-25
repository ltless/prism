"use client";

import { useEffect, useLayoutEffect, useRef, useState } from "react";

const SCROLL_THRESHOLD = 8;
const SCROLL_DELTA = 6;
const LEAVE_DELAY_MS = 120;

/**
 * Presentation state for the floating top bar: scroll-driven compaction,
 * hover pinning, global search shortcut, and measured shell width.
 */
export function useTopBarState() {
  const [scrolled, setScrolled] = useState(false);
  const [pinned, setPinned] = useState(false);
  const [mobileSearchOpen, setMobileSearchOpen] = useState(false);
  const desktopSearchRef = useRef<HTMLInputElement>(null);
  const mobileSearchRef = useRef<HTMLInputElement>(null);
  const shellRef = useRef<HTMLDivElement>(null);
  const [shellW, setShellW] = useState(0);
  const focusSearch = useRef(false);
  const leaveTimer = useRef(0);
  const lastScrollY = useRef(0);

  const openSearch = () => {
    if (window.matchMedia("(min-width: 768px)").matches) {
      focusSearch.current = true;
      setPinned(true);
      return;
    }
    setMobileSearchOpen(true);
  };

  useEffect(() => {
    const root = document.getElementById("main-content");
    const onScroll = (e: Event) => {
      const target = e.target;
      if (!(target instanceof HTMLElement)) return;
      // Ignore horizontal strips (e.g. tag rows) and small inner scrollers.
      if (target.scrollHeight <= target.clientHeight + 1) return;
      if (target.clientHeight < window.innerHeight * 0.35) return;
      const y = target.scrollTop;
      if (y <= SCROLL_THRESHOLD) setScrolled(false);
      else if (y > lastScrollY.current + SCROLL_DELTA) setScrolled(true);
      lastScrollY.current = y;
    };
    if (root) {
      root.addEventListener("scroll", onScroll, { capture: true, passive: true });
      return () => root.removeEventListener("scroll", onScroll, true);
    }
    const onWindowScroll = () => {
      const y = window.scrollY;
      if (y <= SCROLL_THRESHOLD) setScrolled(false);
      else if (y > lastScrollY.current + SCROLL_DELTA) setScrolled(true);
      lastScrollY.current = y;
    };
    window.addEventListener("scroll", onWindowScroll, { passive: true });
    return () => window.removeEventListener("scroll", onWindowScroll);
  }, []);

  useEffect(() => () => window.clearTimeout(leaveTimer.current), []);

  useLayoutEffect(() => {
    const shell = shellRef.current;
    if (!shell) return;
    // Measure the content box (padding excluded) so the expanded pill never
    // overflows the centered shell or gets flex-shrunk.
    const measure = () => {
      const cs = window.getComputedStyle(shell);
      const padX = (parseFloat(cs.paddingLeft) || 0) + (parseFloat(cs.paddingRight) || 0);
      setShellW(Math.max(0, shell.clientWidth - padX));
    };
    measure();
    const ro = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (entry) setShellW(Math.max(0, entry.contentRect.width));
      else measure();
    });
    ro.observe(shell);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== "k") return;
      e.preventDefault();
      openSearch();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    if (!mobileSearchOpen) return;
    const id = window.setTimeout(() => mobileSearchRef.current?.focus(), 0);
    return () => window.clearTimeout(id);
  }, [mobileSearchOpen]);

  useEffect(() => {
    if (!pinned || !focusSearch.current) return;
    focusSearch.current = false;
    desktopSearchRef.current?.focus();
    desktopSearchRef.current?.select();
  }, [pinned]);

  const hold = () => {
    window.clearTimeout(leaveTimer.current);
    setPinned(true);
  };
  const release = () => {
    leaveTimer.current = window.setTimeout(() => setPinned(false), LEAVE_DELAY_MS);
  };

  return {
    scrolled,
    pinned,
    mobileSearchOpen,
    setMobileSearchOpen,
    shellW,
    shellRef,
    desktopSearchRef,
    mobileSearchRef,
    openSearch,
    hold,
    release,
  };
}
