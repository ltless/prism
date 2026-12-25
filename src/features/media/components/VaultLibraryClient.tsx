"use client";

import { useState, useEffect, useRef, useCallback } from "react";
import { Lock, WarningCircle, Gear } from "@phosphor-icons/react";
import { m, AnimatePresence } from "motion/react";
import { PinInput } from "@/features/settings/components/PinInput";
import { verifyVaultPinAction } from "@/features/profile/services/profileActions";
import { getVaultMediaAction, lockVaultAction } from "../services/mediaVaultActions";
import { VaultPinProvider } from "../context/VaultPinContext";
import MediaLibraryClient from "./MediaLibraryClient";
import type { MediaItem, Folder } from "../types";
import { toast } from "sonner";
import { SettingsModal } from "@/features/settings/components/SettingsModal";

interface VaultLibraryClientProps {
  initialItems: MediaItem[];
  folders: Folder[];
  hasPin: boolean;
}

export default function VaultLibraryClient({
  initialItems,
  folders,
  hasPin: initialHasPin,
}: VaultLibraryClientProps) {
  const [isUnlocked, setIsUnlocked] = useState(false);
  const [items, setItems] = useState<MediaItem[]>(initialItems);
  const [isLoadingItems, setIsLoadingItems] = useState(false);
  const [pin, setPin] = useState("");
  const [error, setError] = useState("");
  const [isVerifying, setIsVerifying] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const idleTimeoutRef = useRef<NodeJS.Timeout | null>(null);

  // F1: revokes the server-side unlock token too, so auto-lock is a real
  // lock, not just a hidden UI. Fire-and-forget; the next PIN entry re-mints.
  const lockVault = useCallback(() => {
    setIsUnlocked(false);
    setPin("");
    setError("");
    setItems([]);
    void lockVaultAction().catch(() => {});
  }, []);

  useEffect(() => {
    const handleVisibilityChange = () => {
      if (document.visibilityState === "hidden" && isUnlocked) {
        lockVault();
        toast.info("Vault locked automatically");
      }
    };

    document.addEventListener("visibilitychange", handleVisibilityChange);
    return () => document.removeEventListener("visibilitychange", handleVisibilityChange);
  }, [isUnlocked, lockVault]);

  useEffect(() => {
    if (!isUnlocked) {
      if (idleTimeoutRef.current) clearTimeout(idleTimeoutRef.current);
      return;
    }

    const resetIdleTimer = () => {
      if (idleTimeoutRef.current) clearTimeout(idleTimeoutRef.current);

      idleTimeoutRef.current = setTimeout(() => {
        lockVault();
        toast.warning("Vault locked due to inactivity");
      }, 3 * 60 * 1000);
    };

    const events = ["mousemove", "mousedown", "keydown", "touchstart", "scroll"];
    events.forEach((evt) => window.addEventListener(evt, resetIdleTimer));

    return () => {
      events.forEach((evt) => window.removeEventListener(evt, resetIdleTimer));
      if (idleTimeoutRef.current) clearTimeout(idleTimeoutRef.current);
    };
  }, [isUnlocked, lockVault]);

  const handlePinChange = async (newPin: string) => {
    setPin(newPin);
    setError("");

    if (newPin.length === 6) {
      setIsVerifying(true);
      try {
        const res = await verifyVaultPinAction(newPin);
        if (!res.success) {
          setError("Incorrect PIN code");
          return;
        }
        // Unlock is server-side now: fetch the vault list only after the PIN
        // verification response carried the unlock cookie to the browser.
        setIsLoadingItems(true);
        const itemsRes = await getVaultMediaAction();
        if (itemsRes.success && !itemsRes.locked) {
          setItems(itemsRes.items);
          setIsUnlocked(true);
          toast.success("Vault decrypted successfully");
        } else if (itemsRes.success) {
          setError("Session expired, try again");
          setPin("");
        } else {
          setError(itemsRes.error || "Failed to load vault");
          setPin("");
        }
      } catch (err) {
        const errorMsg = err instanceof Error ? err.message : "Failed to verify PIN";
        setError(errorMsg);
        setPin("");
      } finally {
        setIsVerifying(false);
        setIsLoadingItems(false);
      }
    }
  };

  // Case 1: PIN is not configured yet
  if (!initialHasPin) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="glass-strong flex w-full max-w-sm flex-col items-center gap-6 rounded-[2rem] p-7 text-center sm:p-8">
          <span className="glass-chip flex h-12 w-12 items-center justify-center rounded-2xl text-main-text">
            <WarningCircle size={22} weight="light" />
          </span>
          <div className="space-y-2">
            <h2 className="text-[15px] font-medium tracking-tight text-main-text">Vault PIN Required</h2>
            <p className="text-[12px] leading-relaxed text-muted-text">
              Your secure vault must be protected by a PIN. Please set a 6-digit Vault PIN in your account security settings first.
            </p>
          </div>
          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="glass-chip flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-full text-[12px] font-medium text-main-text transition-colors ease-out-expo hover:bg-main-text/[0.06]"
          >
            <Gear size={13} weight="light" />
            Configure Vault PIN
          </button>
        </div>
        <SettingsModal
          isOpen={settingsOpen}
          onClose={() => setSettingsOpen(false)}
          initialTab="security"
        />
      </div>
    );
  }

  // Case 2: Unlocked State -> render media library. The verified PIN is
  // provided so un-vault actions can satisfy the server-side check.
  if (isUnlocked) {
    return (
      <VaultPinProvider pin={pin}>
        <MediaLibraryClient
          initialItems={items}
          folders={folders}
          total={isLoadingItems ? 0 : items.length}
          title="Vault"
          enableTimelineLayout={false}
        />
      </VaultPinProvider>
    );
  }

  // Case 3: Locked State -> show numeric padlock PIN prompt
  return (
    <div className="flex flex-1 select-none items-center justify-center p-6">
      <AnimatePresence mode="wait">
        <m.div
          initial={{ opacity: 0, scale: 0.95 }}
          animate={{ opacity: 1, scale: 1 }}
          exit={{ opacity: 0, scale: 0.95 }}
          transition={{ duration: 0.25, ease: "easeOut" }}
          className="glass-strong flex w-full max-w-sm flex-col items-center gap-6 rounded-[2rem] p-7 sm:p-8"
        >
          <span className="glass-chip flex h-12 w-12 items-center justify-center rounded-2xl text-main-text">
            <Lock size={18} weight="light" className={isVerifying ? "animate-pulse" : ""} />
          </span>

          <div className="space-y-1 text-center">
            <h2 className="text-[15px] font-medium tracking-tight text-main-text">Secure Vault</h2>
            <p className="text-[12px] leading-none text-muted-text">
              Isolated Encrypted Section
            </p>
          </div>

          <div className="w-full">
            <PinInput
              value={pin}
              onChange={handlePinChange}
              maxLength={6}
              error={error}
              label={isVerifying ? "Decrypting Vault..." : "Enter 6-Digit PIN Code"}
            />
          </div>
        </m.div>
      </AnimatePresence>
    </div>
  );
}