export function YukiMark({ className = 'h-7 w-7' }: { className?: string }) {
  return (
    <img
      src="/logo.svg"
      alt=""
      aria-hidden="true"
      width={28}
      height={28}
      className={`rounded-[7px] object-cover ${className}`}
    />
  );
}
