"use client";

import Image from "next/image";
import { UsersThree } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import type { PersonSummary } from "../../types";
import { faceCropUrl } from "../../utils/mediaUrls";
import { personLabel } from "./personLabel";

export function PersonAvatar({
  person,
  className,
  sizes,
  priority,
  decorative = false,
}: {
  person: PersonSummary;
  className?: string;
  sizes: string;
  priority?: boolean;
  decorative?: boolean;
}) {
  return (
    <div className={cn("relative overflow-hidden rounded-full bg-surface-bg/70", className)}>
      {person.coverFaceId ? (
        <Image
          src={faceCropUrl(person.coverFaceId)}
          alt={decorative ? "" : personLabel(person)}
          fill
          sizes={sizes}
          className="object-cover"
          unoptimized
          priority={priority}
        />
      ) : (
        <div className="flex h-full w-full items-center justify-center text-muted-text/50">
          <UsersThree size={28} weight="light" />
        </div>
      )}
    </div>
  );
}
