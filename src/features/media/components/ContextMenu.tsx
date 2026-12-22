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
  const longPressTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const longPressTriggered = useRef(false);

  const closeMenu = useCallback(() => {
    setIsOpen(false);
    setActiveSubMenu(null);
  }, []);

  const handleContextMenu = (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    window.dispatchEvent(new CustomEvent(CLOSE_ALL_MENUS_EVENT));
    setPos({ x: e.clientX, y: e.clientY });
    setIsOpen(true);
  };

  const handleTouchStart = (e: React.TouchEvent) => {
    longPressTriggered.current = false;
    longPressTimer.current = setTimeout(() => {
      longPressTriggered.current = true;
      e.preventDefault();
      const touch = e.touches[0];
      window.dispatchEvent(new CustomEvent(CLOSE_ALL_MENUS_EVENT));
      setPos({ x: touch.clientX, y: touch.clientY });
      setIsOpen(true);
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
      window.addEventListener("click", closeMenu);
      window.addEventListener("wheel", closeMenu, wheelOpts);
      window.addEventListener("touchmove", closeMenu, wheelOpts);
      window.addEventListener("contextmenu", closeMenu);
      return () => {
        window.removeEventListener("click", closeMenu);
        window.removeEventListener("wheel", closeMenu, wheelOpts);
        window.removeEventListener("touchmove", closeMenu, wheelOpts);
        window.removeEventListener("contextmenu", closeMenu);
      };
    }
    return;
  }, [isOpen, closeMenu]);

  useEffect(() => {
    if (!isOpen) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") closeMenu();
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
      onContextMenu={handleContextMenu}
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
  closeMenu: () => void;
}

function ContextMenuPortal({ isOpen, menuRef, pos, items, activeSubMenu, setActiveSubMenu, submenuLeft, closeMenu }: ContextMenuPortalProps) {
  if (typeof document === "undefined") return null;

  return createPortal(
    <AnimatePresence>
          {isOpen && (
            <m.div
              ref={menuRef}
              initial={{ opacity: 0, y: -4 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: -4 }}
              transition={{ duration: 0.12, ease: [0.16, 1, 0.3, 1] }}
              style={{ position: "fixed", left: pos.x, top: pos.y, zIndex: "var(--z-context-menu)" }}
              className="glass-strong w-56 overflow-visible rounded-[1.5rem] p-1.5"
            >
              {items.map((item, idx) => (
                <div key={item.label} className="relative">
                  <button
                    type="button"
                    aria-haspopup={item.subItems ? "menu" : undefined}
                    aria-expanded={item.subItems ? activeSubMenu === idx : undefined}
                    onMouseEnter={() => item.subItems ? setActiveSubMenu(idx) : setActiveSubMenu(null)}
                    onFocus={() => item.subItems ? setActiveSubMenu(idx) : setActiveSubMenu(null)}
                    onClick={(e) => {
                      e.stopPropagation();
                      if (!item.subItems) {
                        item.onClick();
                        closeMenu();
                      }
                    }}
                    className={cn(
                      "flex h-9 w-full items-center justify-between gap-2 rounded-full px-3 text-[12px] font-medium transition-colors duration-150 cursor-pointer group",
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
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              sub.onClick();
                              closeMenu();
                            }}
                            className="group flex h-9 w-full cursor-pointer items-center gap-2.5 rounded-full px-3 text-[12px] font-medium text-muted-text transition-colors duration-150 hover:bg-main-text/[0.06] hover:text-main-text"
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

                  {item.divider && <div className="mx-3 my-1 h-px bg-main-border/50" />}
                </div>
              ))}
            </m.div>
          )}
        </AnimatePresence>,
        document.body
      );
}
