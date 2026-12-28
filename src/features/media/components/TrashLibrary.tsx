"use client";

import { useState } from "react";
import { MediaCard } from "./MediaCard";
import { Lightbox } from "./Lightbox";
import { ArrowClockwise, TrashSimple, Warning, ShieldWarning, Download, Hash, Broom, Folder as FolderIcon, FolderSimple } from "@phosphor-icons/react";
import { emptyTrashAction, restoreFromTrashAction } from "../services/mediaTrashActions";
import { moveMediaToFolderAction } from "../services/mediaFolderActions";
import { deleteMediaAction } from "../services/mediaCrud";
import { useRouter } from "next/navigation";
import { cn } from "@/core/utils/cn";
import { downloadUrl } from "@/core/utils/download";
import { MEDIA_GRID_CLASS } from "./library/mediaGridLayout";
import { ContextMenu } from "./ContextMenu";
import { MediaItem, Folder } from "../types";
import { toast } from "sonner";
import { useConfirm } from "../../../shared/hooks/useConfirm";
import { AnimatePresence } from "motion/react";
import { fileUrl } from "../utils/mediaUrls";

export default function TrashLibrary({ initialItems, folders = [] }: { initialItems: MediaItem[]; folders?: Folder[] }) {
 const { confirm, ConfirmDialog } = useConfirm();
 const router = useRouter();
 const [selectedIdx, setSelectedIdx] = useState<number | null>(null);
 const [isProcessing, setIsProcessing] = useState<string | null>(null);

  const handleRestore = async (id: string) => {
  setIsProcessing(id);
  const result = await restoreFromTrashAction(id);
  if (!result.success) {
  toast.error(result.error || "Restore failed");
  } else {
  toast.success("Item restored from trash");
  router.refresh();
  }
  setIsProcessing(null);
  };

  const handleMoveToFolder = async (id: string, folderId: string | null) => {
  setIsProcessing(id);
  const result = await moveMediaToFolderAction([id], folderId);
  if (!result.success) {
  toast.error(result.error || "Move failed");
  setIsProcessing(null);
  return;
  }
  const restored = await restoreFromTrashAction(id);
  if (!restored.success) {
  toast.error(restored.error || "Restore failed");
  setIsProcessing(null);
  return;
  }
  toast.success(folderId ? "Restored to folder" : "Restored to library");
  router.refresh();
  setIsProcessing(null);
  };

  const handlePermanentDelete = async (id: string) => {
  const ok = await confirm("Are you sure you want to permanently delete this file? This action cannot be undone.");
  if (!ok) return;
 
  setIsProcessing(id);
  const result = await deleteMediaAction(id);
  if (!result.success) {
  toast.error(result.error || "Delete failed");
  } else {
  toast.success("File permanently deleted");
  router.refresh();
  }
  setIsProcessing(null);
  };

 const [isEmptying, setIsEmptying] = useState(false);
 const handleEmptyTrash = async () => {
 const ok = await confirm(`Permanently delete all ${initialItems.length} items in trash? This cannot be undone.`);
 if (!ok) return;
 setIsEmptying(true);
 const res = await emptyTrashAction();
 if (res.success) {
 toast.success("Trash emptied. You are now free.");
 router.refresh();
 } else {
 toast.error("Empty trash failed: " + res.error);
 }
 setIsEmptying(false);
 };

 return (
 <div className="flex flex-col h-full w-full">
 <div className="mb-6 flex flex-col justify-between gap-3 px-4 pt-20 md:mb-8 md:flex-row md:items-end md:px-10 md:pt-24">
 <div>
 <p className="glass-chip mb-4 inline-flex rounded-full px-3 py-1 text-[10px] font-medium uppercase tracking-[0.22em] text-muted-text">Archive</p>
 <div className="flex items-center gap-3">
 <h1 className="text-[2rem] font-medium leading-none tracking-[-0.045em] text-main-text">Trash</h1>
 <span className="glass-chip rounded-full px-2.5 py-1 text-[11px] font-medium tabular-nums text-muted-text">
 {initialItems.length} items
 </span>
 </div>
 <p className="mt-3 flex items-center gap-2 text-[12px] text-muted-text">
 <Warning size={13} weight="light" className="shrink-0 text-muted-text" />
 Items in trash will be automatically deleted after 30 days
 </p>
 </div>

 {initialItems.length > 0 && (
 <button
 type="button"
 onClick={handleEmptyTrash}
 disabled={isEmptying}
 className="glass-chip flex h-9 cursor-pointer items-center justify-center gap-2 self-start rounded-full px-4 text-[12px] font-medium text-main-text transition-colors ease-out-expo hover:bg-main-text/[0.06] disabled:opacity-50 md:self-auto"
 >
 <Broom size={14} weight="light" className={cn(isEmptying && "animate-spin")} />
 {isEmptying ? "Emptying..." : "Empty Trash"}
 </button>
 )}
 </div>

 <div className="flex-1 min-h-0 px-4 pb-mobile-nav md:px-10 md:pb-0">
 {initialItems.length === 0 ? (
 <div className="glass-soft flex min-h-[50vh] flex-col items-center justify-center gap-4 rounded-[1.75rem] border border-dashed border-main-border">
 <span className="glass-chip flex h-14 w-14 items-center justify-center rounded-2xl text-muted-text/40">
 <TrashSimple size={26} weight="light" />
 </span>
 <div className="text-center">
 <p className="text-[14px] font-medium text-main-text">Trash is empty</p>
 <p className="mt-1.5 text-[12px] text-muted-text">Deleted items will appear here</p>
 </div>
 </div>
 ) : (
  <div className={MEDIA_GRID_CLASS}>
 {initialItems.map((item, idx) => {
const menuItems = [
  { label: "Restore", icon: ArrowClockwise, onClick: () => handleRestore(item.id), variant: "success" as const },
  { label: "Move to Folder", icon: FolderSimple, onClick: () => {}, divider: true, subItems: [
  { label: "Library Root", icon: FolderIcon, onClick: () => handleMoveToFolder(item.id, null) },
  ...folders.filter(f => !f.smartFilter).map(f => ({
  label: f.name,
  icon: FolderIcon,
  onClick: () => handleMoveToFolder(item.id, f.id)
  }))
  ]},
  { label: "Copy Hash", icon: Hash, onClick: () => navigator.clipboard.writeText(item.hash || "") },
  { label: "Download", icon: Download, onClick: () => {
  downloadUrl(fileUrl(item.filePath), item.title);
  }, divider: true },
  { label: "Delete Permanently", icon: TrashSimple, onClick: () => handlePermanentDelete(item.id), variant: "danger" as const }
];

 return (
 <div key={item.id} className="relative group/trash-card" role="button" tabIndex={0} onClick={() => setSelectedIdx(idx)} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") setSelectedIdx(idx); }}>
<ContextMenu items={menuItems}>
  <MediaCard item={item} hideContextMenu />
  </ContextMenu>
 
 <div className="absolute top-3 right-3 flex flex-col gap-2 opacity-100 md:opacity-0 md:group-hover/trash-card:opacity-100 transition-opacity z-10">
 <button
 onClick={(e) => { e.stopPropagation(); handleRestore(item.id); }}
 disabled={!!isProcessing}
 type="button"
 className="glass-pill flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-main-text transition-colors ease-out-expo hover:bg-main-text hover:text-app-bg disabled:opacity-50"
 title="Restore"
 >
 <ArrowClockwise size={16} weight="light" className={cn(isProcessing === item.id && "animate-spin")} />
 </button>
 <button
 onClick={(e) => { e.stopPropagation(); handlePermanentDelete(item.id); }}
 disabled={!!isProcessing}
 type="button"
 className="glass-pill flex h-9 w-9 cursor-pointer items-center justify-center rounded-full text-main-text transition-colors ease-out-expo hover:bg-main-text hover:text-app-bg disabled:opacity-50"
 title="Delete Permanently"
 >
 <ShieldWarning size={16} weight="light" />
 </button>
 </div>
 </div>
 );
 })}
 </div>
 )}
 </div>

 <AnimatePresence>
 {selectedIdx !== null && (
  <Lightbox
  item={initialItems[selectedIdx]}
  onClose={() => setSelectedIdx(null)}
  onNext={selectedIdx < initialItems.length - 1 ? () => setSelectedIdx(selectedIdx + 1) : undefined}
  onPrev={selectedIdx > 0 ? () => setSelectedIdx(selectedIdx - 1) : undefined}
  currentIndex={selectedIdx}
  totalItems={initialItems.length}
  />
 )}
 </AnimatePresence>
 {ConfirmDialog}
 </div>
 );
}
