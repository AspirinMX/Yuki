import type { SimpleIcon } from 'simple-icons';

interface SimpleBrandIconProps {
  icon: SimpleIcon;
  size?: number;
  className?: string;
}

export function SimpleBrandIcon({
  icon,
  size = 18,
  className = '',
}: SimpleBrandIconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="currentColor"
      aria-hidden="true"
      className={className}
    >
      <path d={icon.path} />
    </svg>
  );
}
