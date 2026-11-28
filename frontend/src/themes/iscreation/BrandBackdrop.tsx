import './BrandBackdrop.css';

export default function BrandBackdrop() {
  return (
    <div className="brand-backdrop" aria-hidden="true">
      <div className="brand-orbits">
        <div className="brand-ring brand-ring-1">
          <span className="brand-dot brand-dot-paper" />
        </div>
        <div className="brand-ring brand-ring-2">
          <span className="brand-dot" />
        </div>
        <div className="brand-ring brand-ring-3">
          <span className="brand-dot brand-dot-paper" />
        </div>
        <div className="brand-ring brand-ring-4">
          <span className="brand-dot" />
        </div>
        <div className="brand-core" />
      </div>
    </div>
  );
}
