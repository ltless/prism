"use client";

import { useEffect, type CSSProperties } from "react";
import { Toaster } from "sonner";
import { CheckCircle, Info, Spinner, Warning, X } from "@phosphor-icons/react";
import { useTheme } from "./ThemeProvider";

/**
 * lives at the bottom of the layout tree, doing client-side things
 * that server components cant touch. toaster. theme color meta tag.
 * the whole "wait this needs to run in the browser" bucket.
 */
export function ThemeAwareLayoutClient() {
 const { theme } = useTheme();

 // sync themeColor meta tag so mobile browsers dont look stupid
 useEffect(() => {
 const meta = document.querySelector('meta[name="theme-color"]');
  const color = theme === "dark" ? "#0A0A09" : "#FAF9F6";
 if (meta) {
  meta.setAttribute("content", color);
 } else {
 const m = document.createElement("meta");
 m.name = "theme-color";
 m.content = color;
 document.head.appendChild(m);
 }
 }, [theme]);

 return (
 <Toaster
 theme={theme}
 position="bottom-right"
 closeButton
 offset={{ bottom: 20, right: 20 }}
 mobileOffset={{ bottom: "calc(var(--mobile-nav-h, 3.5rem) + 16px)", left: 16, right: 16 }}
 style={{ "--width": "320px" } as CSSProperties}
 icons={{
   success: <CheckCircle size={15} weight="fill" />,
   error: <Warning size={15} weight="fill" />,
   warning: <Warning size={15} weight="fill" />,
   info: <Info size={15} weight="fill" />,
   loading: <Spinner size={15} weight="bold" className="animate-spin" />,
   close: <X size={12} weight="light" />,
 }}
 toastOptions={{ duration: 4000 }}
 />
 );
}
