import { useState } from 'react';

const GRADIENTS = [
  'from-blue-500 to-indigo-600',
  'from-emerald-500 to-teal-600',
  'from-violet-500 to-purple-600',
  'from-amber-500 to-orange-600',
  'from-sky-500 to-cyan-600',
  'from-rose-500 to-pink-600',
];

function pickGradient(seed: string): string {
  let hash = 0;
  for (let i = 0; i < seed.length; i++) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0;
  }
  return GRADIENTS[hash % GRADIENTS.length];
}

interface AppIconProps {
  src?: string;
  name: string;
  size?: 'sm' | 'md' | 'lg' | 'xl';
  className?: string;
}

export function AppIcon({ src, name, size = 'md', className = '' }: AppIconProps) {
  const [failed, setFailed] = useState(false);

  const dims =
    size === 'sm'
      ? 'w-9 h-9 rounded-xl text-xs'
      : size === 'lg'
        ? 'w-14 h-14 rounded-2xl text-lg'
        : size === 'xl'
          ? 'w-16 h-16 rounded-2xl text-xl'
          : 'w-12 h-12 rounded-2xl text-base';

  const initials = (name || 'A')
    .trim()
    .split(/[\s-_]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]?.toUpperCase() ?? '')
    .join('');

  if (!src || failed) {
    return (
      <div
        className={`${dims} ${className} shrink-0 bg-gradient-to-br ${pickGradient(name)} text-white font-semibold flex items-center justify-center shadow-sm ring-1 ring-black/5 select-none`}
      >
        {initials || 'A'}
      </div>
    );
  }

  return (
    <div
      className={`${dims} ${className} shrink-0 bg-white border border-slate-200/80 p-1.5 flex items-center justify-center shadow-xs overflow-hidden`}
    >
      <img
        src={src}
        alt={name}
        className="w-full h-full object-contain rounded-lg"
        loading="lazy"
        onError={() => setFailed(true)}
      />
    </div>
  );
}
