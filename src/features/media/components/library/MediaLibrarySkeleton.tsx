import { MediaGridSkeleton } from "./MediaGridSkeleton";

export function MediaLibrarySkeleton() {
  return (
    <div className="flex-1 overflow-hidden">
      <div className="px-4 pb-mobile-nav pt-20 md:px-10 md:pb-28 md:pt-24">
        <div className="mb-8 flex flex-col gap-6 md:mb-12 md:flex-row md:items-end md:justify-between">
          <div>
            <div className="mb-4 h-[22px] w-16 animate-pulse rounded-full bg-main-text/[0.045]" />
            <div className="h-10 w-48 animate-pulse rounded-2xl bg-main-text/[0.045] md:h-16 md:w-64" />
          </div>
          <div className="flex items-center gap-2">
            <div className="h-9 w-36 animate-pulse rounded-full bg-main-text/[0.045]" />
            <div className="h-9 w-28 animate-pulse rounded-full bg-main-text/[0.045]" />
          </div>
        </div>
        <MediaGridSkeleton />
      </div>
    </div>
  );
}
