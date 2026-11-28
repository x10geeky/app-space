interface StatusBadgeProps {
  status: string;
  label?: string;
  size?: 'sm' | 'md';
}

export function StatusBadge({ status, label, size = 'sm' }: StatusBadgeProps) {
  const norm = (status || 'unknown').toLowerCase();
  const display = label || status || 'unknown';

  const styles =
    norm === 'running' || norm === 'ready' || norm === 'live' || norm === 'ok' || norm === 'success'
      ? 'bg-emerald-50 text-emerald-700 border-emerald-200/80 dot-emerald'
      : norm === 'simulated' || norm === 'simulation' || norm === 'updating' || norm === 'warning' || norm === 'preview'
        ? 'bg-amber-50 text-amber-700 border-amber-200/80 dot-amber'
        : norm === 'error' || norm === 'failed'
          ? 'bg-rose-50 text-rose-700 border-rose-200/80 dot-rose'
          : 'bg-slate-100 text-slate-600 border-slate-200 dot-slate';

  const dotColor =
    norm === 'running' || norm === 'ready' || norm === 'live' || norm === 'ok' || norm === 'success'
      ? 'bg-emerald-500'
      : norm === 'simulated' || norm === 'simulation' || norm === 'updating' || norm === 'warning' || norm === 'preview'
        ? 'bg-amber-500'
        : norm === 'error' || norm === 'failed'
          ? 'bg-rose-500'
          : 'bg-slate-400';

  const padding = size === 'md' ? 'px-2.5 py-1 text-xs' : 'px-2 py-0.5 text-[11px]';

  return (
    <span
      className={`inline-flex items-center gap-1.5 font-medium rounded-full border ${padding} ${styles}`}
    >
      <span className={`w-1.5 h-1.5 rounded-full ${dotColor}`} />
      <span className="capitalize">{display}</span>
    </span>
  );
}
