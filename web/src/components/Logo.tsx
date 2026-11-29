import { useId } from "react";

/** Kromeku mark: a gradient tile with a geometric K. Used across web surfaces. */
export function LogoMark({
  size = 38,
  className,
  title = "Kromeku",
}: {
  size?: number;
  className?: string;
  title?: string;
}) {
  const raw = useId().replace(/[^a-zA-Z0-9_-]/g, "");
  const gradient = `km-gradient-${raw}`;
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 40 40"
      className={className}
      role="img"
      aria-label={title}
      focusable="false"
    >
      <defs>
        <linearGradient id={gradient} x1="2" y1="2" x2="38" y2="38" gradientUnits="userSpaceOnUse">
          <stop stopColor="#4f46e5" />
          <stop offset="0.55" stopColor="#7c3aed" />
          <stop offset="1" stopColor="#06b6d4" />
        </linearGradient>
      </defs>
      <rect width="40" height="40" rx="11" fill={`url(#${gradient})`} />
      <rect x="0.6" y="0.6" width="38.8" height="38.8" rx="10.4" fill="none" stroke="#fff" strokeOpacity="0.16" />
      <path
        d="M13.6 10.8v18.4M27.6 10.8 16.6 20l11 9.2"
        fill="none"
        stroke="#fff"
        strokeWidth="3.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="30.1" cy="9.9" r="1.9" fill="#a5f3fc" />
    </svg>
  );
}
