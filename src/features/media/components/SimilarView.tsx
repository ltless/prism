"use client";

import { useState } from "react";
import Image from "next/image";
import Link from "next/link";
import { AnimatePresence } from "motion/react";
import { ArrowLeft, Folder as FolderIcon, Image as ImageIcon, Sparkle } from "@phosphor-icons/react";
import { Lightbox } from "./Lightbox";
import type { Folder, MediaItem } from "../types";
import { MEDIA_GRID_CLASS } from "./library/mediaGridLayout";
import { thumbUrl } from "../utils/mediaUrls";

interface SimilarViewProps {
  source: MediaItem | null;
  items: MediaItem[];
  folders: Folder[];
  notFound?: boolean;
}

export function SimilarView({ source, items, folders, notFound }: SimilarViewProps) {
  const [selectedIdx, setSelectedIdx] = useState<number | null>(null);

  if (!source) {
    return (
      <main className="flex-1 flex flex-col min-w-0 overflow-hidden">
        <div className="flex-1 overflow-y-auto pb-mobile-nav pt-20 md:pb-0 md:pt-24">
          <div className="mb-6 px-4 md:px-10">
            <h1 className="text-[2rem] font-medium leading-none tracking-[-0.045em] text-main-text">Similar photos &amp; videos</h1>
          </div>
          <div className="flex min-h-[50vh] items-center justify-center p-6">
            <div className="flex w-full max-w-md flex-col items-center gap-5 text-center">
              <div className="relative flex h-20 w-20 items-center justify-center">
                <div className="glass-chip absolute inset-0 rounded-full" />
                <ImageIcon size={32} weight="light" className="relative text-main-text/50" />
              </div>
              <div className="space-y-2">
                <p className="text-[15px] font-medium tracking-tight text-main-text">
                  {notFound ? "Photo or video not found" : "Choose a photo or video to start"}
                </p>
                <p className="mx-auto max-w-[300px] text-[13px] leading-relaxed text-muted-text">
                  {notFound
                    ? "This item may have been removed or is locked in the vault."
                    : "Open any photo or video in your library and choose Find similar to discover visually related items."}
                </p>
              </div>
              <Link
                href="/dashboard"
                className="glass-chip inline-flex h-9 items-center gap-2 rounded-full px-4 text-[12px] font-medium text-main-text hover:bg-main-text/5"
              >
                <ArrowLeft size={13} weight="light" />
                Back to library
              </Link>
            </div>
          </div>
        </div>
      </main>
    );
  }

  const folderMap: Record<string, string> = {};
  for (const f of folders) folderMap[f.id] = f.name;
  const sourceFolder = source.folderId ? folderMap[source.folderId] : undefined;

  return (
    <main className="flex-1 flex flex-col min-w-0 overflow-hidden">
      <div className="custom-scroll flex-1 overflow-y-auto pb-mobile-nav pt-20 md:pb-0 md:pt-24">
        <div className="mb-6 flex flex-wrap items-end justify-between gap-4 px-4 md:px-10">
          <div className="space-y-1.5">
            <h1 className="text-[2rem] font-medium leading-none tracking-[-0.045em] text-main-text">Similar photos &amp; videos</h1>
            <p className="text-[12px] text-muted-text">Visually related photos and videos, ranked by embedding similarity.</p>
          </div>
          <Link
            href="/dashboard"
            className="glass-chip inline-flex h-9 items-center gap-2 rounded-full px-4 text-[12px] font-medium text-muted-text hover:text-main-text"
          >
            <ArrowLeft size={13} weight="light" />
            Back to library
          </Link>
        </div>

        <section className="glass mx-4 mb-8 flex flex-col gap-4 rounded-[1.75rem] p-3 md:mx-10 md:flex-row md:items-center md:gap-6 md:p-4">
          <div className="relative aspect-[4/3] w-full shrink-0 overflow-hidden rounded-[1.25rem] bg-surface-bg md:h-28 md:w-40">
            <Image
              src={thumbUrl(source.filePath)}
              alt={source.title}
              fill
              sizes="(max-width: 768px) 100vw, 160px"
              className="object-cover"
              unoptimized
              priority
            />
          </div>
          <div className="min-w-0 flex-1 space-y-1">
            <p className="text-[10px] font-medium uppercase tracking-[0.16em] text-muted-text/70">Source</p>
            <h2 className="truncate text-[15px] font-medium tracking-tight text-main-text">{source.title}</h2>
            <p className="flex items-center gap-1.5 truncate text-[12px] text-muted-text">
              {source.width && source.height ? (
                <span className="tabular-nums">{source.width} × {source.height}</span>
              ) : null}
              <span className={source.width && source.height ? "text-muted-text/30" : "hidden"}>·</span>
              <FolderIcon size={11} weight="light" />
              <span className="truncate">{sourceFolder ?? (source.folderId ? "Unknown folder" : "Library")}</span>
            </p>
          </div>
          {items.length > 0 && (
            <span className="glass-chip shrink-0 self-start rounded-full px-3 py-1.5 text-[11px] font-medium tabular-nums text-muted-text md:self-center">
              {items.length} related
            </span>
          )}
        </section>

        {items.length === 0 ? (
          <div className="flex min-h-[30vh] items-center justify-center p-6">
            <div className="flex w-full max-w-md flex-col items-center gap-5 text-center">
              <div className="relative flex h-20 w-20 items-center justify-center">
                <div className="glass-chip absolute inset-0 rounded-full" />
                <Sparkle size={32} weight="light" className="relative text-main-text/50" />
              </div>
              <div className="space-y-2">
                <p className="text-[15px] font-medium tracking-tight text-main-text">No similar photos or videos yet</p>
                <p className="mx-auto max-w-[320px] text-[13px] leading-relaxed text-muted-text">
                  Similar photos and videos appear once AI indexing has embedded this item and other media in your library. Indexing runs in the background when enabled.
                </p>
              </div>
            </div>
          </div>
        ) : (
          <div className="px-4 pb-24 md:px-10 md:pb-32">
            <div className={MEDIA_GRID_CLASS}>
              {items.map((item, idx) => {
                const pct = Math.round((item.similarity ?? 0) * 100);
                const folderName = item.folderId ? (folderMap[item.folderId] ?? "Unknown folder") : "Library";
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-label={`Open ${item.title}, ${pct}% similar`}
                    onClick={() => setSelectedIdx(idx)}
                    className="glass-chip group cursor-pointer rounded-[1.75rem] p-1.5 text-left transition-colors hover:bg-main-text/[0.04]"
                  >
                    <div className="relative aspect-[4/5] overflow-hidden rounded-[calc(1.75rem-0.375rem)] bg-surface-bg/70">
                      <Image
                        src={thumbUrl(item.filePath)}
                        alt={item.title}
                        fill
                        sizes="(max-width: 768px) 50vw, (max-width: 1024px) 33vw, 20vw"
                        className="object-cover transition-transform duration-500 ease-[cubic-bezier(0.32,0.72,0,1)] group-hover:scale-[1.02]"
                        unoptimized
                        priority={idx < 5}
                      />
                      <span className="absolute right-2.5 top-2.5 rounded-full bg-black/55 px-2 py-1 text-[10px] font-medium tabular-nums text-white ring-1 ring-white/15">
                        {pct}%
                      </span>
                    </div>
                    <div className="space-y-1 px-1.5 pb-1 pt-2.5">
                      <p className="truncate text-[12px] font-medium text-main-text">{item.title}</p>
                      <p className="flex items-center gap-1 truncate text-[11px] text-muted-text/70">
                        <FolderIcon size={10} weight="light" />
                        <span className="truncate">{folderName}</span>
                      </p>
                    </div>
                  </button>
                );
              })}
            </div>
          </div>
        )}
      </div>

      <AnimatePresence>
        {selectedIdx !== null && items[selectedIdx] ? (
          <Lightbox
            item={items[selectedIdx]}
            onClose={() => setSelectedIdx(null)}
            onNext={selectedIdx < items.length - 1 ? () => setSelectedIdx(selectedIdx + 1) : undefined}
            onPrev={selectedIdx > 0 ? () => setSelectedIdx(selectedIdx - 1) : undefined}
            currentIndex={selectedIdx}
            totalItems={items.length}
            folders={folders}
          />
        ) : null}
      </AnimatePresence>
    </main>
  );
}
