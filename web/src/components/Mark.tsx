/** Mark is the product mark: a sequence strip in small, two sends and a reply (design/web/data.js MARK). */
export function Mark({ className = "size-[22px]" }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" className={className}>
      <rect width="24" height="24" rx="6" fill="var(--mark)" />
      <path d="M4.5 12h15" stroke="#fff" strokeOpacity=".45" strokeWidth="1.5" />
      <circle cx="7" cy="12" r="2.2" fill="#fff" />
      <circle cx="12" cy="12" r="2.2" fill="#fff" />
      <rect x="15.4" y="9.9" width="4.2" height="4.2" rx=".6" transform="rotate(45 17.5 12)" fill="#fff" />
    </svg>
  );
}

/** Brand is the mark with the product's name. */
export function Brand() {
  return (
    <div className="flex h-9 items-center gap-2.5 text-[15px] font-semibold">
      <Mark />
      <span>Outreach</span>
    </div>
  );
}
