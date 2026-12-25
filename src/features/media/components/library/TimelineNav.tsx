"use client";

import { useEffect, useRef } from "react";
import { Spinner } from "@phosphor-icons/react";
import { m } from "motion/react";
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
  const currentYear =
    activeYear !== null && years.some((y) => y.year === activeYear)
      ? activeYear
      : years[0]?.year ?? null;

  const railRef = useRef<HTMLDivElement>(null);
  const activeYearRef = useRef<HTMLButtonElement>(null);
  const activeMonthRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const rail = railRef.current;
    const active = activeMonthRef.current ?? activeYearRef.current;
    if (!rail || !active) return;
    const railRect = rail.getBoundingClientRect();
    const activeRect = active.getBoundingClientRect();
    const left =
      rail.scrollLeft +
      activeRect.left -
      railRect.left -
      (rail.clientWidth - activeRect.width) / 2;
    rail.scrollTo({ left: Math.max(0, left), behavior: "smooth" });
  }, [currentYear, activeMonth]);

  if (years.length === 0) return null;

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
      className="glass-pill timeline-nav-in sticky top-[calc(max(0.75rem,env(safe-area-inset-top))-1.5rem)] z-30 mb-4 flex w-fit max-w-[min(100%,30rem)] items-center rounded-full py-1.5 pl-3.5 pr-1.5 md:top-[-1.25rem]"
    >
      <div className="flex h-9 min-w-0 items-center gap-2">
        <div className="flex min-w-0 shrink-0 items-baseline gap-1.5 pr-0.5">
          <p
            key={`label-${currentYear}-${activeMonth ?? "all"}`}
            className="timeline-label-in truncate text-[12px] font-medium tracking-[-0.01em] text-main-text"
          >
            {label}
          </p>
          <span
            key={`count-${currentYear}-${activeMonth ?? "all"}-${activeCount}`}
            className="timeline-count-in inline-block text-[11px] tabular-nums text-muted-text"
          >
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

        <div
          ref={railRef}
          className="flex min-w-0 items-center gap-0.5 overflow-x-auto no-scrollbar"
        >
          {years.map((year) => {
            const isActive = year.year === currentYear;
            return (
              <button
                key={year.year}
                ref={isActive ? activeYearRef : undefined}
                type="button"
                onClick={() => onJump(year.year, year.months[0].month)}
                aria-label={`Jump to ${year.year}`}
                aria-pressed={isActive}
                title={`${year.year} · ${year.count}`}
                className={cn(
                  "relative isolate h-7 shrink-0 cursor-pointer rounded-full px-2 text-[11px] tabular-nums transition-[color,background-color,transform] duration-200 ease-[var(--ease-out-expo)] active:scale-95",
                  isActive
                    ? "text-app-bg"
                    : "text-muted-text hover:bg-main-text/6 hover:text-main-text",
                )}
              >
                {isActive && (
                  <m.span
                    layoutId="timeline-active-year"
                    className="absolute inset-0 -z-10 rounded-full bg-main-text"
                    transition={{
                      type: "spring",
                      stiffness: 480,
                      damping: 36,
                      mass: 0.65,
                    }}
                  />
                )}
                <span className="relative z-10">{year.year}</span>
              </button>
            );
          })}

          <span aria-hidden className="mx-1 h-4 w-px shrink-0 bg-main-border/60" />

          {yearBuckets.months.map((month) => {
            const isActive = activeMonth === month.month;
            return (
              <button
                key={month.month}
                ref={isActive ? activeMonthRef : undefined}
                type="button"
                onClick={() => onJump(currentYear, month.month)}
                aria-label={`Jump to ${TIMELINE_MONTH_NAMES[month.month - 1]} ${currentYear}`}
                aria-pressed={isActive}
                title={`${TIMELINE_MONTH_NAMES[month.month - 1]} ${currentYear} · ${month.count}`}
                className={cn(
                  "relative isolate h-7 shrink-0 cursor-pointer rounded-full px-2 text-[11px] tabular-nums transition-[color,background-color,transform] duration-200 ease-[var(--ease-out-expo)] active:scale-95",
                  isActive
                    ? "text-main-text"
                    : "text-muted-text hover:bg-main-text/6 hover:text-main-text",
                )}
              >
                {isActive && (
                  <m.span
                    layoutId="timeline-active-month"
                    className="absolute inset-0 -z-10 rounded-full bg-surface-bg"
                    transition={{
                      type: "spring",
                      stiffness: 480,
                      damping: 36,
                      mass: 0.65,
                    }}
                  />
                )}
                <span className="relative z-10">
                  {TIMELINE_MONTH_SHORT[month.month - 1]}
                </span>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}
