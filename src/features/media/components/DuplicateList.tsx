"use client";

import Image from "next/image";
import { MediaItem } from "../types/index";
import { Check, Spinner, Folder, Sparkle } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import { formatBytes } from "@/core/utils/format";
import { DuplicateCompareModal } from "./DuplicateCompareModal";
import { useDuplicateList } from "../hooks/useDuplicateList";
import { thumbUrl } from "../utils/mediaUrls";

export interface DuplicateGroup {
  id: string;
  hash: string;
  items: MediaItem[];
  isNearDuplicate: boolean;
}

const EMPTY_FOLDER_MAP: Record<string, string> = {};

export function DuplicateList({ groups, folderMap = EMPTY_FOLDER_MAP }: { groups: DuplicateGroup[]; folderMap?: Record<string, string> }) {
  const {
    resolvingId, compareModal, setCompareModal, imgErrors, setImgErrors,
    handleKeep, groupScores, totalGroups, totalItems, totalSavings,
  } = useDuplicateList(groups);

 if (groups.length === 0) {
 return (
 <div className="flex min-h-[50vh] items-center justify-center p-6">
 <div className="flex w-full max-w-md flex-col items-center gap-6 text-center">
 <div className="relative flex h-20 w-20 items-center justify-center">
 <div className="glass-chip absolute inset-0 rounded-full" />
 <div className="relative text-main-text/50">
 <Check size={34} weight="light" />
 </div>
 </div>

 <div className="space-y-2">
 <p className="text-[15px] font-medium tracking-tight text-main-text">All Clear</p>
 <p className="mx-auto max-w-[280px] text-[13px] leading-relaxed text-muted-text">
 No exact or near-duplicates found. Your library is clean and organized.
 </p>
 </div>

 <div className="glass-chip mx-auto max-w-[320px] rounded-2xl px-4 py-3">
 <p className="text-[12px] leading-relaxed text-muted-text/80">
 Tip: Enable auto-tagging in Settings to let AI organize your photos automatically.
 </p>
 </div>
 </div>
 </div>
 );
 }

 return (
 <div className="space-y-4 px-4 pb-24 md:px-10 md:pb-32">
 {/* Stats Row */}
 <div className="flex flex-wrap items-center gap-6 py-3">
 <div className="flex items-baseline gap-1.5">
 <span className="text-lg font-semibold text-main-text">{totalGroups}</span>
 <span className="text-[11px] text-muted-text">groups</span>
 </div>
 <div className="w-px h-4 bg-main-border/50" />
 <div className="flex items-baseline gap-1.5">
 <span className="text-lg font-semibold text-main-text">{formatBytes(totalSavings)}</span>
 <span className="text-[11px] text-muted-text">recoverable</span>
 </div>
 <div className="w-px h-4 bg-main-border/50" />
 <span className="text-[11px] text-muted-text">{totalItems} items total</span>
 </div>

 {/* Groups */}
 <div className="space-y-6">
 {groups.map((group, groupIdx) => {
 const { scores, best } = groupScores[groupIdx];
 const bestIdx = best ? group.items.findIndex(i => i.id === best.item.id) : 0;

 return (
 <div
 key={group.id}
 className="glass overflow-hidden rounded-[1.75rem]"
 >
 {/* Group Header */}
 <div className="flex items-center justify-between gap-3 border-b border-main-border/40 px-5 py-3">
 <div className="flex min-w-0 items-center gap-2.5">
 <div className={cn(
 "rounded-full px-2.5 py-1 text-[11px] font-medium tabular-nums",
 group.isNearDuplicate
 ? "glass-chip text-main-text"
 : "bg-main-text text-app-bg"
 )}>
 {group.isNearDuplicate ? "Near-Duplicate" : `#${group.hash.substring(0, 8)}`}
 </div>
 <span className="truncate text-[11px] text-muted-text">
 {group.items.length} versions
 </span>
 </div>
 <span className="hidden shrink-0 text-[11px] text-muted-text/60 sm:block">
 Click any version to compare
 </span>
 </div>

 {/* Thumbnail Row */}
 <div className="flex divide-x divide-main-border/30">
 {group.items.map((item, idx) => {
 const isBest = idx === bestIdx;
 const itemScore = scores[idx];
  const folderName = item.folderId ? (folderMap[item.folderId] ?? "Unknown") : "Library";

 return (
 <div
 	key={item.id}
 	className={cn(
 		"flex-1 min-w-0 group cursor-pointer transition-colors duration-200 hover:bg-main-text/[0.04]",
 		resolvingId === item.id && "bg-primary/5",
 		isBest && "bg-primary/[0.02]"
 	)}
 	role="button"
 	tabIndex={0}
 	onClick={() => setCompareModal({ groupId: group.id, index: idx })}
 	onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") setCompareModal({ groupId: group.id, index: idx }); }}
 >
  {/* Thumbnail */}
  <div className="relative aspect-[4/3] bg-surface-bg overflow-hidden">
  {imgErrors.has(item.id) ? (
  <div className="absolute inset-0 flex items-center justify-center">
  <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" className="text-muted-text/20">
  <rect x="2" y="2" width="20" height="20" rx="2" strokeLinecap="round" strokeLinejoin="round"/>
  <circle cx="8.5" cy="8.5" r="1.5" strokeLinecap="round" strokeLinejoin="round"/>
  <path d="M21 15L16 10L5 21" strokeLinecap="round" strokeLinejoin="round"/>
  </svg>
  </div>
  ) : (
  <Image
  src={thumbUrl(item.filePath)}
  alt={item.title}
  fill
  sizes="120px"
  className="object-cover"
  unoptimized
  priority={idx === 0}
  loading={idx === 0 ? "eager" : "lazy"}
  decoding="async"
  onError={() => setImgErrors(prev => new Set(prev).add(item.id))}
  onLoad={() => setImgErrors(prev => { const n = new Set(prev); n.delete(item.id); return n; })}
  />
  )}
  {isBest && (
 <div className="absolute top-2 left-2 px-1.5 py-0.5 bg-primary rounded-md text-[11px] font-medium text-primary-foreground">
 Best
 </div>
 )}
 <div className="absolute top-2 right-2 opacity-0 group-hover:opacity-100 transition-opacity">
 <div className={cn(
 "px-1.5 py-0.5 rounded-md text-[11px] font-medium",
 "bg-black/60 text-white ring-1 ring-white/15"
 )}>
 {(itemScore.total * 100).toFixed(0)}%
 </div>
 </div>
 </div>

 {/* Info Strip */}
 <div className="px-3 py-2.5 space-y-2">
 <p className="text-[11px] font-medium text-main-text truncate">{item.title}</p>
 <div className="flex items-center gap-1.5 text-xs text-muted-text">
 <span>{formatBytes(item.size)}</span>
 {item.width && item.height && (
 <>
 <span className="text-muted-text/30">·</span>
 <span>{item.width}x{item.height}</span>
 </>
 )}
 </div>
 <div className="flex items-center gap-1 text-xs text-muted-text/60">
 <Folder size={9} weight="light" />
 <span className="truncate">{folderName}</span>
 </div>

 {/* Score Bar */}
 <div className="flex items-center gap-1.5">
 <Sparkle size={8} weight="fill" className="text-muted-text" />
 <div className="flex-1 h-1 bg-main-border/30 rounded-full overflow-hidden">
 <div
 className="h-full rounded-full bg-main-text/60"
 style={{ width: `${Math.min(itemScore.total * 100, 100)}%` }}
 />
 </div>
 </div>

 {/* Keep Button */}
 <button
 onClick={(e) => { e.stopPropagation(); handleKeep(item, group.items); }}
 disabled={!!resolvingId}
 type="button"
 className={cn(
 "w-full h-8 rounded-lg flex items-center justify-center gap-1.5 text-[11px] font-medium cursor-pointer transition-colors duration-200",
 resolvingId === item.id
 ? "bg-primary text-primary-foreground"
 : isBest
 ? "bg-primary/10 text-primary hover:bg-primary hover:text-primary-foreground"
 : "glass-chip text-muted-text hover:text-main-text"
 )}
 >
 {resolvingId === item.id ? (
 <Spinner size={11} weight="light" className="animate-spin" />
 ) : (
 <Check size={11} weight="fill" />
 )}
 <span>{resolvingId === item.id ? "Resolving..." : "Keep"}</span>
 </button>
 </div>
 </div>
 );
 })}
 </div>
 </div>
 );
 })}
 </div>

 {/* Compare Modal */}
 {compareModal && (() => {
 const group = groups.find(g => g.id === compareModal.groupId);
 if (!group) return null;
 const { scores: modalScores, best: modalBest } = groupScores[groups.indexOf(group)];
 return (
 <DuplicateCompareModal
 isOpen={true}
 onClose={() => setCompareModal(null)}
 items={group.items}
 scores={modalScores}
 bestIndex={modalBest ? group.items.findIndex(i => i.id === modalBest.item.id) : 0}
 folderMap={folderMap}
 onKeep={(item) => { setCompareModal(null); handleKeep(item, group.items); }}
 isResolving={!!resolvingId}
 />
 );
 })()}
 </div>
 );
}
