/** Shared pill/field styles. Flat fills + a single hairline border. */

export const pillPrimary =
  "rounded-full bg-primary px-4 py-2 text-[13px] font-medium tracking-tight text-primary-foreground transition-all duration-500 ease-spring hover:opacity-90 disabled:opacity-40 cursor-pointer";

export const pillGhost =
  "glass-chip rounded-full px-4 py-2 text-[13px] font-medium tracking-tight text-main-text transition-all duration-500 ease-spring hover:bg-main-text/[0.08] disabled:opacity-40 cursor-pointer";

export const pillDanger =
  "glass-chip rounded-full px-4 py-2 text-[13px] font-medium tracking-tight text-main-text transition-all duration-500 ease-spring hover:bg-main-text/[0.1] disabled:opacity-40 cursor-pointer";

export const pillDangerSolid =
  "rounded-full bg-main-text px-4 py-2 text-[13px] font-medium tracking-tight text-app-bg transition-all duration-500 ease-spring hover:opacity-90 disabled:opacity-40 cursor-pointer";

export const field =
  "glass-input w-full rounded-full px-4 text-[13px] text-main-text outline-none transition-all duration-500 ease-spring placeholder:text-muted-text/60 focus:ring-2 focus:ring-primary/60 focus-visible:outline-none";
