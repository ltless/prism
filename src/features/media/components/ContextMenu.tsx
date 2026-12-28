"use client";

import { useState, useEffect, useLayoutEffect, useRef, useCallback } from "react";
import { createPortal } from "react-dom";
import { m, AnimatePresence } from "motion/react";
import { CaretRight } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";

export interface ContextMenuItem {
  label: string;
  icon?: React.ElementType;
  onClick: () => void;
  variant?: "default" | "danger" | "success";
  divider?: boolean;
  subItems?: ContextMenuItem[];
}

interface ContextMenuProps {
  items: ContextMenuItem[];
  children: React.ReactNode;
  className?: string;
}

const CLOSE_ALL_MENUS_EVENT = "prism-close-all-context-menus";

export function ContextMenu({ items, children, className }: ContextMenuProps) {
  const [isOpen, setIsOpen] = useState(false);
  const [activeSubMenu, setActiveSubMenu] = useState<number | null>(null);
  const [pos, setPos] = useState({ x: 0, y: 0 });
  const [submenuLeft, setSubmenuLeft] = useState(true);
  const menuRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLDivElement>(null);
  const longPressTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const longPressTriggered = useRef(false);

  const closeMenu = useCallback((restoreFocus = false) => {
    setIsOpen(false);
    setActiveSubMenu(null);
    if (restoreFocus) triggerRef.current?.focus();
  }, []);

  const openAt = (x: number, y: number) => {
    window.dispatchEvent(new CustomEvent(CLOSE_ALL_MENUS_EVENT));
    setPos({ x, y });
    setIsOpen(true);
  };

  const handleContextMenu = (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    openAt(e.clientX, e.clientY);
  };

  // Keyboard path: Shift+F10 or the context-menu key opens the menu anchored
  // to the trigger's bottom-left corner.
  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
      e.preventDefault();
      e.stopPropagation();
      const rect = triggerRef.current?.getBoundingClientRect();
      openAt(rect?.left ?? 0, rect?.bottom ?? 0);
    }
  };

  const handleTouchStart = (e: React.TouchEvent) => {
    longPressTriggered.current = false;
    longPressTimer.current = setTimeout(() => {
      longPressTriggered.current = true;
      e.preventDefault();
      const touch = e.touches[0];
      openAt(touch.clientX, touch.clientY);
    }, 500);
  };

  const handleTouchEnd = () => {
    if (longPressTimer.current) {
      clearTimeout(longPressTimer.current);
      longPressTimer.current = null;
    }
  };

  const handleTouchMove = () => {
    if (longPressTimer.current) {
      clearTimeout(longPressTimer.current);
      longPressTimer.current = null;
    }
  };

  useEffect(() => {
    const handleGlobalClose = () => { if (isOpen) closeMenu(); };
    window.addEventListener(CLOSE_ALL_MENUS_EVENT, handleGlobalClose);
    return () => window.removeEventListener(CLOSE_ALL_MENUS_EVENT, handleGlobalClose);
  }, [isOpen, closeMenu]);

  useEffect(() => {
    if (isOpen) {
      const wheelOpts: AddEventListenerOptions = { passive: true };
      const onDismiss = () => closeMenu();
      window.addEventListener("click", onDismiss);
      window.addEventListener("wheel", onDismiss, wheelOpts);
      window.addEventListener("touchmove", onDismiss, wheelOpts);
      window.addEventListener("contextmenu", onDismiss);
      return () => {
        window.removeEventListener("click", onDismiss);
        window.removeEventListener("wheel", onDismiss, wheelOpts);
        window.removeEventListener("touchmove", onDismiss, wheelOpts);
        window.removeEventListener("contextmenu", onDismiss);
      };
    }
    return;
  }, [isOpen, closeMenu]);

  useEffect(() => {
    if (!isOpen) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        closeMenu(true);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [isOpen, closeMenu]);

  useLayoutEffect(() => {
    if (isOpen && menuRef.current) {
      const menu = menuRef.current;
      const rect = menu.getBoundingClientRect();
      const padding = 10;
      let newX = pos.x;
      let newY = pos.y;

      if (pos.x + rect.width > window.innerWidth - padding) newX = window.innerWidth - rect.width - padding;
      if (pos.y + rect.height > window.innerHeight - padding) newY = window.innerHeight - rect.height - padding;

      if (newX !== pos.x || newY !== pos.y) setPos({ x: newX, y: newY });
    }
  }, [isOpen, pos.x, pos.y]);

  // Clamp submenu to viewport — open left if main menu near right edge
  useLayoutEffect(() => {
    if (!isOpen || activeSubMenu === null || !menuRef.current) return;
    const menu = menuRef.current;
    const rect = menu.getBoundingClientRect();
    const subW = 176;
    setSubmenuLeft(rect.left + rect.width + subW + 12 <= window.innerWidth);
  }, [isOpen, activeSubMenu]);

  return (
    <div
      ref={triggerRef}
      tabIndex={-1}
      onContextMenu={handleContextMenu}
      onKeyDown={handleKeyDown}
      onTouchStart={handleTouchStart}
      onTouchEnd={handleTouchEnd}
      onTouchMove={handleTouchMove}
      className={cn("relative", className)}
    >
      {children}

      <ContextMenuPortal
        isOpen={isOpen}
        menuRef={menuRef}
        pos={pos}
        items={items}
        activeSubMenu={activeSubMenu}
        setActiveSubMenu={setActiveSubMenu}
        submenuLeft={submenuLeft}
        closeMenu={closeMenu}
      />
    </div>
  );
}

interface ContextMenuPortalProps {
  isOpen: boolean;
  menuRef: React.RefObject<HTMLDivElement | null>;
  pos: { x: number; y: number };
  items: ContextMenuItem[];
  activeSubMenu: number | null;
  setActiveSubMenu: (idx: number | null) => void;
  submenuLeft: boolean;
  closeMenu: (restoreFocus?: boolean) => void;
}

function ContextMenuPortal({ isOpen, menuRef, pos, items, activeSubMenu, setActiveSubMenu, submenuLeft, closeMenu }: ContextMenuPortalProps) {
  const itemRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const subItemRefs = useRef<Record<number, Array<HTMLButtonElement | null>>>({});

  // Move focus into the menu when it opens so arrow keys / Enter work.
  useEffect(() => {
    if (isOpen && menuRef.current && !menuRef.current.contains(document.activeElement)) {
      itemRefs.current[0]?.focus();
    }
  }, [isOpen, menuRef]);

  if (typeof document === "undefined") return null;

  const focusItem = (idx: number) => {
    const next = (idx + items.length) % items.length;
    itemRefs.current[next]?.focus();
  };

  const handleMenuKeyDown = (e: React.KeyboardEvent) => {
    const current = itemRefs.current.findIndex((el) => el === document.activeElement);
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        focusItem(current === -1 ? 0 : current + 1);
        break;
      case "ArrowUp":
        e.preventDefault();
        focusItem(current === -1 ? items.length - 1 : current - 1);
        break;
      case "Home":
        e.preventDefault();
        focusItem(0);
        break;
      case "End":
        e.preventDefault();
        focusItem(items.length - 1);
        break;
      case "ArrowRight":
        if (current !== -1 && items[current]?.subItems) {
          e.preventDefault();
          e.stopPropagation();
          setActiveSubMenu(current);
          requestAnimationFrame(() => {
            const refs = subItemRefs.current[current] ?? [];
            if (refs.length > 0) refs[0]?.focus();
          });
        }
        break;
      case "ArrowLeft":
        if (activeSubMenu !== null) {
          e.preventDefault();
          setActiveSubMenu(null);
          itemRefs.current[activeSubMenu]?.focus();
        }
        break;
      case "Tab":
        closeMenu(true);
        break;
    }
  };

  const handleSubmenuKeyDown = (e: React.KeyboardEvent, parentIdx: number) => {
    const subItems = items[parentIdx]?.subItems ?? [];
    const refs = subItemRefs.current[parentIdx] ?? [];
    const current = refs.findIndex((el) => el === document.activeElement);
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        e.stopPropagation();
        if (subItems.length > 0) {
          refs[(current === -1 ? 0 : current + 1) % subItems.length]?.focus();
        }
        break;
      case "ArrowUp":
        e.preventDefault();
        e.stopPropagation();
        if (subItems.length > 0) {
          refs[(current === -1 ? subItems.length - 1 : (current - 1 + subItems.length) % subItems.length)]?.focus();
        }
        break;
      case "Home":
        e.preventDefault();
        e.stopPropagation();
        refs[0]?.focus();
        break;
      case "End":
        e.preventDefault();
        e.stopPropagation();
        refs[subItems.length - 1]?.focus();
        break;
      case "ArrowLeft":
      case "Escape":
        e.preventDefault();
        e.stopPropagation();
        setActiveSubMenu(null);
        itemRefs.current[parentIdx]?.focus();
        break;
      case "ArrowRight":
        e.preventDefault();
        e.stopPropagation();
        break;
      case "Tab":
        e.stopPropagation();
        closeMenu(true);
        break;
    }
  };

  return createPortal(
    <AnimatePresence>
          {isOpen && (
            <m.div
              ref={menuRef}
              role="menu"
              aria-label="Context menu"
              onKeyDown={handleMenuKeyDown}
              onContextMenu={(e) => e.preventDefault()}
              initial={{ opacity: 0, y: -4 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: -4 }}
              transition={{ duration: 0.12, ease: [0.16, 1, 0.3, 1] }}
              style={{ position: "fixed", left: pos.x, top: pos.y, zIndex: "var(--z-context-menu)" }}
              className="glass-strong w-56 overflow-visible rounded-[1.5rem] p-1.5"
            >
              {items.map((item, idx) => (
                <div key={item.label} role="none" className="relative">
                  <button
                    ref={(el) => { itemRefs.current[idx] = el; }}
                    type="button"
                    role="menuitem"
                    aria-haspopup={item.subItems ? "menu" : undefined}
                    aria-expanded={item.subItems ? activeSubMenu === idx : undefined}
                    onMouseEnter={() => item.subItems ? setActiveSubMenu(idx) : setActiveSubMenu(null)}
                    onFocus={() => setActiveSubMenu(null)}
                    onClick={(e) => {
                      e.stopPropagation();
                      if (item.subItems) {
                        setActiveSubMenu(idx);
                        requestAnimationFrame(() => {
                          subItemRefs.current[idx]?.[0]?.focus();
                        });
                        return;
                      }
                      item.onClick();
                      closeMenu(true);
                    }}
                    className={cn(
                      "flex h-9 w-full items-center justify-between gap-2 rounded-full px-3 text-[12px] font-medium transition-colors duration-150 cursor-pointer group outline-none focus-visible:ring-2 focus-visible:ring-main-text/50",
                      item.variant === "danger"
                        ? "bg-main-text/[0.05] text-main-text hover:bg-main-text/[0.1]"
                        : item.variant === "success"
                          ? "text-main-text hover:bg-main-text/[0.06]"
                          : "text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
                    )}
                  >
                    <div className="flex items-center gap-2.5">
                      {item.icon && (
                        <item.icon
                          size={14}
                          weight="light"
                          className={cn(
                            "transition-colors duration-150",
                            item.variant === "danger" || item.variant === "success" ? "text-main-text" : "text-muted-text group-hover:text-main-text"
                          )}
                        />
                      )}
                      <span>{item.label}</span>
                    </div>
                    {item.subItems && (
                      <CaretRight size={10} weight="bold" className="text-muted-text/40 group-hover:text-muted-text transition-colors duration-150" />
                    )}
                  </button>

                  <AnimatePresence>
                    {item.subItems && activeSubMenu === idx && (
                      <m.div
                        role="menu"
                        aria-label={item.label}
                        onKeyDown={(e) => handleSubmenuKeyDown(e, idx)}
                        initial={{ opacity: 0, x: submenuLeft ? -4 : 4 }}
                        animate={{ opacity: 1, x: 0 }}
                        exit={{ opacity: 0, x: submenuLeft ? -4 : 4 }}
                        transition={{ duration: 0.12, ease: [0.16, 1, 0.3, 1] }}
                        className="glass-strong absolute top-0 z-context-menu w-44 rounded-[1.5rem] p-1.5"
                        style={{ left: submenuLeft ? "calc(100% + 4px)" : "auto", right: submenuLeft ? "auto" : "calc(100% + 4px)" }}
                      >
                        {item.subItems.map((sub, sIdx) => (
                          <button
                            key={sIdx}
                            ref={(el) => {
                              if (!subItemRefs.current[idx]) subItemRefs.current[idx] = [];
                              subItemRefs.current[idx][sIdx] = el;
                            }}
                            type="button"
                            role="menuitem"
                            onClick={(e) => {
                              e.stopPropagation();
                              sub.onClick();
                              closeMenu(true);
                            }}
                            className="group flex h-9 w-full cursor-pointer items-center gap-2.5 rounded-full px-3 text-[12px] font-medium text-muted-text transition-colors duration-150 hover:bg-main-text/[0.06] hover:text-main-text outline-none focus-visible:ring-2 focus-visible:ring-main-text/50"
                          >
                            {sub.icon && <sub.icon size={13} weight="light" className="text-muted-text group-hover:text-main-text transition-colors duration-150" />}
                            <span className="truncate">{sub.label}</span>
                          </button>
                        ))}
                        {item.subItems.length === 0 && (
                          <p className="p-3 text-center text-[12px] text-muted-text/50">No folders</p>
                        )}
                      </m.div>
                    )}
                  </AnimatePresence>

                  {item.divider && <div role="separator" className="mx-3 my-1 h-px bg-main-border/50" />}
                </div>
              ))}
            </m.div>
          )}
        </AnimatePresence>,
        document.body
      );
}
