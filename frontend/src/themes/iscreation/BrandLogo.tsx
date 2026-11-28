import './BrandLogo.css';

export function BrandMark({ className }: { className?: string }) {
  return (
    <span className={['mk', className].filter(Boolean).join(' ')} aria-hidden="true">
      <span className="mk-in">
        <svg viewBox="0 0 22 50">
          <g>
            <path d="M11 4V46" strokeWidth="7" />
            <path d="M3 2.5H19M3 47.5H19" strokeWidth="5" />
          </g>
        </svg>
        <b>S</b>
      </span>
    </span>
  );
}

export function BrandLockup({ className }: { className?: string }) {
  return (
    <span
      className={['lock', className].filter(Boolean).join(' ')}
      role="img"
      aria-label="IScreation"
    >
      <BrandMark />
      <span aria-hidden="true">creation</span>
    </span>
  );
}
