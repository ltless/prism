"use client";

import { Heart, Copy, Scissors, Trash, X, Download } from "@phosphor-icons/react";

interface BulkActionBarProps {
 selectedIds: Set<string>;
 isSelecting: boolean;
 onFavorite: () => void;
 onCopy: () => void;
 onCut: () => void;
 onTrash: () => void;
 onClear: () => void;
 onDownload: () => void;
}

export function BulkActionBar({ selectedIds, isSelecting, onFavorite, onCopy, onCut, onTrash, onClear, onDownload }: BulkActionBarProps) {
 const count = selectedIds.size;
 if (count === 0 || isSelecting) return null;
 return (
 <div
   className="glass-pill fixed bottom-[calc(var(--mobile-nav-h)+1rem)] left-1/2 z-40 flex max-w-[calc(100vw-1rem)] -translate-x-1/2 items-center gap-1 rounded-full p-1.5 md:bottom-8 md:max-w-none"
 >
 <div className="hidden h-9 items-center rounded-full bg-main-text px-4 text-app-bg md:flex">
 <span className="text-[12px] font-medium tabular-nums">{count} selected</span>
 </div>

 <div className="flex items-center gap-0.5 md:gap-1">
 <button
 type="button"
 onClick={onFavorite}
 aria-label="Favorite selected items"
 className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <Heart size={15} weight="light" />
 </button>
 <button
 type="button"
 onClick={onCopy}
 aria-label="Copy selected items"
 className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <Copy size={15} weight="light" />
 </button>
 <button
 type="button"
 onClick={onCut}
 aria-label="Cut selected items"
 className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <Scissors size={15} weight="light" />
 </button>
 <button
 type="button"
 onClick={onDownload}
 aria-label="Download selected items"
 className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <Download size={15} weight="light" />
 </button>
 <button
 type="button"
 onClick={onTrash}
 aria-label="Move selected items to trash"
 className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <Trash size={15} weight="light" />
 </button>
 </div>

 <div className="mx-0.5 h-5 w-px bg-main-text/10" />

 <button
 type="button"
 onClick={onClear}
 aria-label="Cancel selection"
 className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-muted-text hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <X size={15} weight="light" />
 </button>
 </div>
 );
}
