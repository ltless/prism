import { useEffect, useState } from "react";
import { MagnifyingGlass, X, Spinner, Sun, Moon, UploadSimple } from "@phosphor-icons/react";
import { SettingsModal } from "@/features/settings/components/SettingsModal";
import { useUploadQueue } from "@/features/media/hooks/useUploadQueue";
import { useSystemStats } from "@/shared/hooks/useSystemStats";
import { TopBarStats } from "@/components/topbar/TopBarStats";
import { UserMenu } from "@/components/topbar/UserMenu";
import { UploadStatusToast } from "@/components/topbar/UploadStatusToast";
import { useTheme } from "@/components/ThemeProvider";
import { useEffectiveSession } from "@/lib/auth/useEffectiveSession";
import { useTopBarSearch } from "@/components/topbar/useTopBarSearch";
import { useTopBarState } from "@/components/topbar/useTopBarState";
import { cn } from "@/core/utils/cn";

const iconBtn =
  "flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.07] hover:text-main-text cursor-pointer transition-colors";
const motion = "duration-500 ease-[cubic-bezier(0.32,0.72,0,1)]";
const fold = `grid transition-[grid-template-columns,margin] ${motion}`;
const EXPANDED = 672;

/** Width the pill collapses to: border + padding + buttons + gaps. */
function compactWidth(buttonCount: number): number {
  // 1px border on both sides + padding (p-1.5 = 12px) + buttons (h-9 = 36px) + gap-1 between visible buttons
  return 2 + 12 + buttonCount * 36 + (buttonCount - 1) * 4;
}

interface TopBarMobileSearchProps {
  inputRef: React.RefObject<HTMLInputElement | null>;
  value: string;
  onChange: (value: string) => void;
  onSubmit: React.FormEventHandler;
  onClose: () => void;
}

function TopBarMobileSearch({ inputRef, value, onChange, onSubmit, onClose }: TopBarMobileSearchProps) {
  return (
    <form onSubmit={onSubmit} className="fixed left-4 right-4 top-[calc(max(0.75rem,env(safe-area-inset-top))+3.5rem)] z-topbar md:hidden" role="search">
      <label htmlFor="mobile-search" className="sr-only">Search</label>
      <MagnifyingGlass className="pointer-events-none absolute left-3.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-text/70" weight="light" />
      <input
        id="mobile-search"
        ref={inputRef}
        type="search"
        name="search"
        autoComplete="off"
        spellCheck={false}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="Search library"
        className="glass-pill h-11 w-full rounded-full pl-10 pr-10 text-[13px] text-main-text placeholder:text-muted-text/60 focus:outline-none"
      />
      {value && (
        <button type="button" onClick={() => { onChange(""); onClose(); }} aria-label="Clear search" className="absolute right-1.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-full text-muted-text cursor-pointer">
          <X size={11} weight="light" />
        </button>
      )}
    </form>
  );
}

interface TopBarSearchFieldProps {
  id: string;
  inputRef: React.RefObject<HTMLInputElement | null>;
  value: string;
  onChange: (value: string) => void;
  onSubmit: React.FormEventHandler;
  inputClassName: string;
  onClear: () => void;
}

function TopBarSearchField({ id, inputRef, value, onChange, onSubmit, inputClassName, onClear }: TopBarSearchFieldProps) {
  return (
    <form onSubmit={onSubmit} className="relative w-full min-w-0" role="search">
      <label htmlFor={id} className="sr-only">Search</label>
      <MagnifyingGlass className="pointer-events-none absolute left-3.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-text/70" weight="light" />
      <input
        id={id}
        ref={inputRef}
        type="search"
        name="search"
        autoComplete="off"
        spellCheck={false}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="Search library"
        className={inputClassName}
      />
      {value ? (
        <button
          type="button"
          onClick={onClear}
          aria-label="Clear search"
          className="absolute right-1.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-full text-muted-text hover:text-main-text cursor-pointer"
        >
          <X size={11} weight="light" />
        </button>
      ) : (
        <kbd className="pointer-events-none absolute right-1.5 top-1/2 flex h-6 -translate-y-1/2 select-none items-center rounded-full bg-main-text/[0.06] px-2 text-[10px] font-medium tracking-[0.08em] text-muted-text">⌘K</kbd>
      )}
    </form>
  );
}

interface TopBarPillProps {
  compact: boolean;
  expandedW: number;
  shellRef: React.RefObject<HTMLDivElement | null>;
  hold: () => void;
  release: () => void;
  fileInputRef: React.RefObject<HTMLInputElement | null>;
  onFileChange: React.ChangeEventHandler<HTMLInputElement>;
  isAdmin: boolean;
  stats: ReturnType<typeof useSystemStats>;
  searchQuery: string;
  onSearchChange: (value: string) => void;
  onSearchSubmit: React.FormEventHandler;
  desktopSearchRef: React.RefObject<HTMLInputElement | null>;
  openSearch: () => void;
  isUploading: boolean;
  uploadIcon: React.ReactNode;
  onUploadClick: () => void;
  themeLabel: string;
  themeIcon: React.ReactNode;
  onToggleTheme: () => void;
  session: ReturnType<typeof useEffectiveSession>["session"];
  onOpenSettings: () => void;
  onMenuOpenChange: (open: boolean) => void;
  authLoading: boolean;
}

function TopBarPill(props: TopBarPillProps) {
  const {
    compact, expandedW, shellRef, hold, release, fileInputRef, onFileChange, isAdmin, stats,
    searchQuery, onSearchChange, onSearchSubmit, desktopSearchRef, openSearch, isUploading,
    uploadIcon, onUploadClick, themeLabel, themeIcon, onToggleTheme, session, onOpenSettings,
    onMenuOpenChange, authLoading,
  } = props;
  const compactW = compactWidth(3 + (session || authLoading ? 1 : 0));

  return (
    <div
      ref={shellRef}
      className="pointer-events-none fixed inset-x-0 top-[max(0.75rem,env(safe-area-inset-top))] z-topbar flex justify-center px-4 transition-[padding] duration-[280ms] ease-[cubic-bezier(0.16,1,0.3,1)] md:top-5 md:px-10 md:pl-[calc(var(--sidebar-w)+2.5rem)]"
    >
      <header
        onMouseEnter={hold}
        onMouseLeave={release}
        style={{
          "--topbar-compact-w": `${compactW}px`,
          "--topbar-expanded-w": `${expandedW}px`,
        } as React.CSSProperties}
        className={cn(
          // Mobile has no inline search field to fill the expanded pill, so
          // let the content define the width instead of leaving a trailing gap.
          "glass-pill pointer-events-auto flex w-fit max-w-full items-center gap-1 rounded-full p-1.5",
          "transition-[width]",
          motion,
          compact
            ? "md:w-[var(--topbar-compact-w)]"
            : expandedW
              ? "md:w-[var(--topbar-expanded-w)]"
              : "md:w-[min(42rem,100%)]",
        )}
      >
        <input
          type="file"
          multiple
          className="hidden"
          ref={fileInputRef}
          onChange={onFileChange}
          accept="image/*,video/*"
        />

        {isAdmin && (
          <div className={cn("hidden lg:grid", fold, compact ? "-mr-1 grid-cols-[0fr]" : "grid-cols-[1fr]")}>
            <div className="overflow-hidden">
              <div className="glass-chip flex h-9 items-center whitespace-nowrap rounded-full px-3.5">
                <TopBarStats stats={stats} />
              </div>
            </div>
          </div>
        )}

        <div className={cn("hidden min-w-0 overflow-hidden transition-[margin] md:block md:flex-1", motion, compact && "-mr-1")}>
          <TopBarSearchField
            id="topbar-search"
            inputRef={desktopSearchRef}
            value={searchQuery}
            onChange={onSearchChange}
            onSubmit={onSearchSubmit}
            inputClassName="glass-input h-9 w-full min-w-0 rounded-full pl-10 pr-12 text-[13px] tracking-[-0.01em] text-main-text placeholder:text-muted-text/60 focus:outline-none"
            onClear={() => onSearchChange("")}
          />
        </div>

        <div className={cn(fold, "shrink-0 grid-cols-[1fr]", compact ? "md:grid-cols-[1fr]" : "md:-mr-1 md:grid-cols-[0fr]")}>
          <div className="overflow-hidden">
            <button
              type="button"
              onClick={openSearch}
              aria-label="Search"
              className={iconBtn}
            >
              <MagnifyingGlass size={15} weight="light" />
            </button>
          </div>
        </div>

        <button type="button" onClick={onUploadClick} aria-label="Upload files" className="flex h-9 shrink-0 items-center rounded-full bg-main-text text-app-bg cursor-pointer">
          <span className={cn(fold, compact ? "grid-cols-[0fr]" : "grid-cols-[1fr]")}>
            <span className="overflow-hidden">
              <span className="block whitespace-nowrap pl-3.5 text-[12px] font-medium tracking-[-0.01em]">{isUploading ? "Uploading" : "Upload"}</span>
            </span>
          </span>
          <span className="flex h-9 w-9 shrink-0 items-center justify-center">{uploadIcon}</span>
        </button>
        <button type="button" onClick={onToggleTheme} aria-label={themeLabel} className={iconBtn}>{themeIcon}</button>
        {session && <UserMenu session={session} onOpenSettings={onOpenSettings} onOpenChange={onMenuOpenChange} />}
        {authLoading && !session && <div className="h-9 w-9 shrink-0 animate-pulse rounded-full bg-main-text/10" aria-hidden="true" />}
      </header>
    </div>
  );
}

export function TopBar() {
  const { session, isLoading: authLoading } = useEffectiveSession();
  const [settingsOpen, setSettingsOpen] = useState(false);
  const stats = useSystemStats(session?.user?.role === "admin" && !authLoading);
  const { theme, setTheme } = useTheme();
  const { isUploading, uploadProgress, uploadResult, waitingCount, fileInputRef, startUpload, setUploadResult } = useUploadQueue();
  const { searchQuery, handleSearchChange, handleSearchSubmit } = useTopBarSearch();
  const {
    scrolled, pinned, mobileSearchOpen, setMobileSearchOpen, shellW, shellRef,
    desktopSearchRef, mobileSearchRef, openSearch, hold, release,
  } = useTopBarState();
  const [menuOpen, setMenuOpen] = useState(false);

  const compact = scrolled && !pinned && !menuOpen && !mobileSearchOpen && !searchQuery;

  useEffect(() => {
    const onUpload = (e: CustomEvent) => { if (e.detail?.files) startUpload(e.detail.files); };
    window.addEventListener("prism-upload" as `${string}`, onUpload as EventListener);
    return () => window.removeEventListener("prism-upload" as `${string}`, onUpload as EventListener);
  }, [startUpload]);

  const toggleTheme = () => setTheme(theme === "dark" ? "light" : "dark");
  const themeLabel = theme === "dark" ? "Switch to light mode" : "Switch to dark mode";
  const themeIcon = theme === "dark" ? <Sun size={15} weight="light" /> : <Moon size={15} weight="light" />;
  const uploadIcon = isUploading
    ? <Spinner size={14} weight="bold" className="animate-spin" />
    : <UploadSimple size={15} weight="light" />;

  const expandedW = shellW ? Math.min(EXPANDED, shellW) : 0;

  return (
    <>
      <TopBarPill
        compact={compact}
        expandedW={expandedW}
        shellRef={shellRef}
        hold={hold}
        release={release}
        fileInputRef={fileInputRef}
        onFileChange={(e) => { if (e.target.files) startUpload(e.target.files); }}
        isAdmin={session?.user?.role === "admin"}
        stats={stats}
        searchQuery={searchQuery}
        onSearchChange={handleSearchChange}
        onSearchSubmit={handleSearchSubmit}
        desktopSearchRef={desktopSearchRef}
        openSearch={openSearch}
        isUploading={isUploading}
        uploadIcon={uploadIcon}
        onUploadClick={() => fileInputRef.current?.click()}
        themeLabel={themeLabel}
        themeIcon={themeIcon}
        onToggleTheme={toggleTheme}
        session={session}
        onOpenSettings={() => setSettingsOpen(true)}
        onMenuOpenChange={setMenuOpen}
        authLoading={authLoading}
      />

      {mobileSearchOpen && (
        <TopBarMobileSearch
          inputRef={mobileSearchRef}
          value={searchQuery}
          onChange={handleSearchChange}
          onSubmit={handleSearchSubmit}
          onClose={() => setMobileSearchOpen(false)}
        />
      )}

      <UploadStatusToast
        isUploading={isUploading}
        uploadProgress={uploadProgress}
        uploadResult={uploadResult}
        waitingCount={waitingCount}
        onDismiss={() => setUploadResult(null)}
      />
      <SettingsModal isOpen={settingsOpen} onClose={() => setSettingsOpen(false)} />
    </>
  );
}
