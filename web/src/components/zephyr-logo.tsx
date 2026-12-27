import { useId } from "react";

import { cn } from "@/lib/utils";

/**
 * ZephyrRT "Aero-Z" mark: a sharp geometric Z swept by an icy wind current.
 * Colors follow the current theme: the mark starts in foreground ink and
 * resolves into the icy accent, with two breeze dashes trailing behind.
 */
export function ZephyrMark({ className }: { className?: string }) {
  const gradientId = useId();
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 256 256"
      className={cn("size-6 shrink-0", className)}
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
    >
      <defs>
        <linearGradient id={gradientId} gradientUnits="userSpaceOnUse" x1="196" y1="60" x2="74" y2="196">
          <stop offset="0" stopColor="var(--foreground)" />
          <stop offset="0.42" stopColor="var(--foreground)" />
          <stop offset="0.66" stopColor="var(--zephyr-ice-soft)" />
          <stop offset="1" stopColor="var(--zephyr-ice)" />
        </linearGradient>
      </defs>
      <path
        d="M92 60 H196 L74 196 H186"
        stroke={`url(#${gradientId})`}
        strokeWidth="28"
        strokeLinejoin="miter"
        strokeLinecap="butt"
      />
      <line x1="26" y1="98" x2="54" y2="98" stroke="var(--zephyr-ice)" strokeWidth="10" strokeLinecap="round" />
      <line
        x1="40"
        y1="124"
        x2="58"
        y2="124"
        stroke="var(--zephyr-ice)"
        strokeWidth="10"
        strokeLinecap="round"
        opacity="0.72"
      />
    </svg>
  );
}

export function ZephyrWordmark({ className }: { className?: string }) {
  return (
    <span className={cn("font-semibold tracking-[-0.045em]", className)}>
      Zephyr<span className="text-[var(--zephyr-ice)]">RT</span>
    </span>
  );
}

export function ZephyrLogo({
  className,
  markClassName,
  wordmarkClassName,
}: {
  className?: string;
  markClassName?: string;
  wordmarkClassName?: string;
}) {
  return (
    <span className={cn("inline-flex items-center gap-2.5", className)}>
      <ZephyrMark className={cn("size-7", markClassName)} />
      <ZephyrWordmark className={cn("text-[17px] leading-none", wordmarkClassName)} />
    </span>
  );
}
