"use client";

import { Spinner } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import {
  TIMELINE_MONTH_NAMES,
  TIMELINE_MONTH_SHORT,
  groupBucketsByYear,
  type TimelineBucket,
} from "../../utils/timeline";

interface TimelineNavProps {
  buckets: TimelineBucket[];
  activeYear: number | null;
  activeMonth: number | null;
  loadingKey: string | null;
  onJump: (year: number, month: number) => void;
  navRef?: React.RefObject<HTMLDivElement | null>;
}

/**
 * Sticky date header + quick-jump rail. The left side mirrors the month
 * currently at the top of the viewport; the year/month chips jump straight to
 * any bucket in the full summary.
 */
export function TimelineNav({
  buckets,
  activeYear,
  activeMonth,
  loadingKey,
  onJump,
  navRef,
}: TimelineNavProps) {
  const years = groupBucketsByYear(buckets);
  if (years.length === 0) return null;

  const currentYear =
    activeYear !== null && years.some((y) => y.year === activeYear)
      ? activeYear
      : years[0].year;
  const yearBuckets = years.find((y) => y.year === currentYear) ?? years[0];
  const activeBucket =
    activeMonth !== null
      ? buckets.find((b) => b.year === currentYear && b.month === activeMonth)
      : undefined;
  const label =
    activeMonth !== null
      ? `${TIMELINE_MONTH_NAMES[activeMonth - 1]} ${currentYear}`
      : String(currentYear);
  const activeCount = activeBucket?.count ?? yearBuckets.count;

  return (
    <div
      ref={navRef}
      aria-busy={loadingKey !== null}
      className="glass-bar sticky top-20 z-30 -mx-4 mb-5 border-b border-main-border/40 px-4 md:top-24 md:-mx-10 md:px-10"
    >
      <div className="flex h-14 items-center gap-3">
        <div className="flex min-w-0 items-baseline gap-1.5 pr-1">
          <p className="truncate text-[12px] font-medium tracking-[-0.01em] text-main-text">
            {label}
          </p>
          <span className="text-[11px] tabular-nums text-muted-text">
            {activeCount}
          </span>
          {loadingKey && (
            <Spinner
              size={12}
              weight="light"
              className="animate-spin self-center text-muted-text"
            />
          )}
        </div>

        <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto no-scrollbar">
          {years.map((year) => {
            const isActive = year.year === currentYear;
            return (
              <button
                key={year.year}
                type="button"
                onClick={() => onJump(year.year, year.months[0].month)}
                aria-label={`Jump to ${year.year}`}
                aria-pressed={isActive}
                title={`${year.year} · ${year.count}`}
                className={cn(
                  "h-7 shrink-0 cursor-pointer rounded-full px-2.5 text-[11px] tabular-nums transition-colors",
                  isActive
                    ? "bg-main-text text-app-bg"
                    : "text-muted-text hover:bg-main-text/6 hover:text-main-text",
                )}
              >
                {year.year}
              </button>
            );
          })}

          <span aria-hidden className="mx-1 h-4 w-px shrink-0 bg-main-border/60" />

          {yearBuckets.months.map((month) => {
            const isActive = activeMonth === month.month;
            return (
              <button
                key={month.month}
                type="button"
                onClick={() => onJump(currentYear, month.month)}
                aria-label={`Jump to ${TIMELINE_MONTH_NAMES[month.month - 1]} ${currentYear}`}
                aria-pressed={isActive}
                title={`${TIMELINE_MONTH_NAMES[month.month - 1]} ${currentYear} · ${month.count}`}
                className={cn(
                  "h-7 shrink-0 cursor-pointer rounded-full px-2.5 text-[11px] tabular-nums transition-colors",
                  isActive
                    ? "glass-chip text-main-text"
                    : "text-muted-text hover:bg-main-text/6 hover:text-main-text",
                )}
              >
                {TIMELINE_MONTH_SHORT[month.month - 1]}
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}
