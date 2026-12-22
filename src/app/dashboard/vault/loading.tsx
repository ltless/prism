import { MediaGridSkeleton } from "@/features/media/components/library/MediaGridSkeleton";

export default function VaultLoading() {
  return (
    <div className="px-4 pt-20 md:px-10 md:pt-24">
      <MediaGridSkeleton />
    </div>
  );
}