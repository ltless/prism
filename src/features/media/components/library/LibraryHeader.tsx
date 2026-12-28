import { SquaresFour, Star } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import { MEDIA_SORT_OPTIONS } from "../../utils/sort";
import type { MediaSort } from "../../types";

export type LibraryMode = "library" | "favorite";

const MODE_OPTIONS: {
  id: LibraryMode;
  label: string;
  icon: React.ElementType;
}[] = [
  { id: "library", label: "Library", icon: SquaresFour },
  { id: "favorite", label: "Favorites", icon: Star },
];

interface LibraryHeaderProps {
  title: string;
  total: number;
  shown: number;
  selectedCount: number;
  onClearSelection: () => void;
  mode?: LibraryMode;
  onModeChange?: (mode: LibraryMode) => void;
  sort?: MediaSort;
  onSortChange?: (sort: MediaSort) => void;
}

export function LibraryHeader({
  title,
  total,
  shown,
  selectedCount,
  onClearSelection,
  mode = "library",
  onModeChange,
  sort = "timeline",
  onSortChange,
}: LibraryHeaderProps) {
  const countLabel = total > shown
    ? `${shown.toLocaleString()} of ${total.toLocaleString()}`
    : shown.toLocaleString();
  const modeTab = (active: boolean) => cn(
    "flex h-7 cursor-pointer items-center gap-1.5 rounded-full px-2.5 text-[11px] font-medium transition-colors",
    active
      ? "glass-chip text-main-text"
      : "text-muted-text hover:text-main-text",
  );

  return (
    <header className="mb-8 flex flex-col gap-6 md:mb-12 md:flex-row md:items-end md:justify-between">
      <div>
        <p className="glass-chip mb-4 inline-flex rounded-full px-3 py-1 text-[10px] font-medium uppercase tracking-[0.22em] text-muted-text">
          Archive
        </p>
        <h1 className="text-[2.5rem] font-medium leading-[0.92] tracking-[-0.045em] text-main-text md:text-[4.25rem]">
          {title}
        </h1>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {onModeChange && (
          <div
            role="group"
            aria-label="Library mode"
            className="glass-soft inline-flex items-center gap-0.5 rounded-full p-1"
          >
            {MODE_OPTIONS.map(({ id, label, icon: Icon }) => {
              const active = mode === id;
              return (
                <button
                  key={id}
                  type="button"
                  aria-label={label}
                  aria-pressed={active}
                  title={label}
                  onClick={() => onModeChange(id)}
                  className={modeTab(active)}
                >
                  <Icon size={13} weight={active ? "fill" : "light"} />
                  <span className="hidden sm:inline">{label}</span>
                </button>
              );
            })}
          </div>
        )}

        <div className="glass-soft inline-flex h-9 items-center rounded-full p-1">
          <div className="glass-chip flex h-7 items-center rounded-full px-3.5">
            <p className="text-[12px] tabular-nums tracking-[-0.01em] text-muted-text">
              <span className="font-medium text-main-text">{countLabel}</span>
              {" "}assets
            </p>
          </div>
        </div>

        {onSortChange && (
          <div className="glass-soft inline-flex h-9 items-center rounded-full p-1">
            <select
              aria-label="Sort order"
              value={sort}
              onChange={(e) => onSortChange(e.target.value as MediaSort)}
              className="glass-chip h-7 cursor-pointer rounded-full bg-transparent px-3 text-[12px] font-medium text-main-text outline-none focus-visible:ring-2 focus-visible:ring-main-text/50"
            >
              {MEDIA_SORT_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </div>
        )}

        {selectedCount > 0 && (
          <button
            type="button"
            onClick={onClearSelection}
            className="inline-flex h-9 items-center gap-2 rounded-full bg-main-text pl-4 pr-1.5 text-app-bg"
          >
            <span className="text-[12px] font-medium tabular-nums">{selectedCount} selected</span>
            <span className="flex h-7 items-center rounded-full bg-app-bg/15 px-2.5 text-[11px]">
              Deselect
            </span>
          </button>
        )}
      </div>
    </header>
  );
}
