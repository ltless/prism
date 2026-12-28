"use client";

import { useEffect, useState } from "react";
import Image from "next/image";
import { Play, Spinner, Warning, Star, Trash, Image as ImageIcon, FileVideo } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";

// Thumbnails are generated after the upload response returns, so the first
// fetch can 404. A few delayed retries cover that window instead of leaving a
// permanent placeholder.
const THUMB_RETRIES = 3;
const THUMB_RETRY_DELAY_MS = 1500;

export function MediaCardThumb({
  imageUrl, title, isVideo, priority, isDeleting, isSelected, isCut,
}: {
  imageUrl: string;
  title: string;
  isVideo: boolean;
  priority: boolean;
  isDeleting: boolean;
  isSelected: boolean;
  isCut: boolean;
}) {
  const [imgLoaded, setImgLoaded] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [failed, setFailed] = useState(false);
  const [prevUrl, setPrevUrl] = useState(imageUrl);

  if (prevUrl !== imageUrl) {
    setPrevUrl(imageUrl);
    setImgLoaded(false);
    setAttempt(0);
    setFailed(false);
  }

  useEffect(() => {
    if (!failed) return;
    if (attempt >= THUMB_RETRIES) return;
    const timer = setTimeout(() => {
      setFailed(false);
      setAttempt(a => a + 1);
    }, THUMB_RETRY_DELAY_MS * (attempt + 1));
    return () => clearTimeout(timer);
  }, [failed, attempt]);

  if (failed && attempt >= THUMB_RETRIES) {
    return (
      <div className="absolute inset-0 flex items-center justify-center bg-surface-bg">
        <div className="flex flex-col items-center gap-1.5">
          {isVideo ? <FileVideo size={28} weight="light" className="text-muted-text/30" /> : <ImageIcon size={28} weight="light" className="text-muted-text/30" />}
          <span className="text-[11px] text-muted-text/40 font-bold uppercase tracking-wider">
            {isVideo ? "Video" : "Image"}
          </span>
        </div>
      </div>
    );
  }

  return (
    <>
      <Image
        src={attempt > 0 ? `${imageUrl}&r=${attempt}` : imageUrl}
        alt={title}
        fill
        priority={priority}
        loading={priority ? "eager" : "lazy"}
        decoding="async"
        sizes="(max-width: 640px) 50vw, (max-width: 768px) 33vw, (max-width: 1024px) 25vw, 20vw"
        onError={() => setFailed(true)}
        onLoad={() => setImgLoaded(true)}
        className={cn(
          "pointer-events-none select-none object-cover transition-opacity duration-200",
          imgLoaded ? "opacity-100" : "opacity-0",
          isDeleting ? "opacity-50 grayscale blur-sm" : isSelected ? "opacity-80" : "",
          isCut ? "opacity-40 grayscale" : ""
        )}
        unoptimized
      />
      {!imgLoaded && (
        <div className="absolute inset-0 bg-surface-bg animate-pulse" />
      )}
    </>
  );
}

export function VideoBadges({ isVideo, duration, transcodeStatus }: {
  isVideo: boolean;
  duration: string | null;
  transcodeStatus: string | null | undefined;
}) {
  if (!isVideo) return null;

  return (
    <>
      <div className="absolute inset-0 flex items-center justify-center z-10 pointer-events-none">
        <div className="flex h-11 w-11 items-center justify-center rounded-full bg-black/45 ring-1 ring-white/30">
          <Play size={15} weight="fill" className="ml-0.5 text-white" />
        </div>
      </div>

      {duration && (
        <div className="absolute bottom-2.5 left-2.5 z-10 rounded-full bg-black/55 px-2 py-0.5 text-[10px] tabular-nums tracking-[0.08em] text-white">
          {duration}
        </div>
      )}

      {transcodeStatus === "processing" && (
        <div className="absolute left-2.5 top-2.5 z-10 flex items-center gap-1 rounded-full bg-black/60 px-1.5 py-0.5 text-[11px] text-white ring-1 ring-white/15">
          <Spinner size={8} weight="bold" className="animate-spin" />
          Encoding
        </div>
      )}
      {transcodeStatus === "failed" && (
        <div className="absolute left-2.5 top-2.5 z-10 flex items-center gap-1 rounded-full bg-black/60 px-1.5 py-0.5 text-[11px] text-white ring-1 ring-white/15">
          <Warning size={8} weight="fill" />
          Failed
        </div>
      )}
    </>
  );
}

export function CardHoverOverlay({
  visible, title, dimensions, isFav, isDeleting, onDelete, onToggleFavorite,
}: {
  visible: boolean;
  title: string;
  dimensions: string;
  isFav: boolean;
  isDeleting: boolean;
  onDelete: (e: React.MouseEvent) => void;
  onToggleFavorite: (e: React.MouseEvent) => void;
}) {
  return (
    <div
      className={cn(
        "pointer-events-none absolute inset-0 flex items-end bg-linear-to-t from-black/80 via-black/15 to-transparent p-3 transition-opacity duration-150",
        visible ? "opacity-100" : "opacity-0"
      )}
      aria-hidden={!visible}
    >
          <div className="flex w-full flex-col gap-1">
            <p className="truncate text-[13px] font-medium tracking-[-0.01em] text-white">{title}</p>
            <div className="flex items-center justify-between">
              <span className="text-[10px] uppercase tracking-[0.14em] text-white/65">{dimensions}</span>
              <div className="flex items-center gap-1">
                <button
                  onClick={onDelete}
                  disabled={isDeleting}
                  type="button"
                  className="pointer-events-auto p-1 text-white/40 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/70 rounded"
                  title="Move to Trash"
                  aria-label="Move to Trash"
                  tabIndex={visible ? 0 : -1}
                >
                  <Trash size={12} weight="light" />
                </button>
                <button
                  onClick={onToggleFavorite}
                  type="button"
                  className={cn("pointer-events-auto p-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/70 rounded", isFav ? "text-white" : "text-white/40 hover:text-white")}
                  title={isFav ? "Remove from Favorites" : "Add to Favorites"}
                  aria-label={isFav ? "Remove from Favorites" : "Add to Favorites"}
                  aria-pressed={isFav}
                  tabIndex={visible ? 0 : -1}
                >
                  <Star size={12} weight={isFav ? "fill" : "light"} />
                </button>
              </div>
            </div>
          </div>
    </div>
  );
}
