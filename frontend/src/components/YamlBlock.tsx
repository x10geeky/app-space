import { Check, Copy } from 'lucide-react';
import { useState } from 'react';

interface YamlBlockProps {
  title?: string;
  content: string;
  maxHeightClass?: string;
}

export function YamlBlock({
  title = 'docker-compose.yml',
  content,
  maxHeightClass = 'max-h-80',
}: YamlBlockProps) {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(content);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      // Clipboard API unavailable in non-HTTPS context
    }
  };

  return (
    <div className="rounded-xl overflow-hidden border border-slate-800/80 bg-[#0F172A] text-slate-100 shadow-sm">
      <div className="flex items-center justify-between px-3.5 py-2 bg-slate-900/90 border-b border-slate-800 text-xs text-slate-400">
        <span className="font-mono font-medium text-slate-300">{title}</span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-slate-200 transition-colors cursor-pointer"
        >
          {copied ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
          <span>{copied ? 'Copied' : 'Copy'}</span>
        </button>
      </div>
      <pre
        className={`p-3.5 text-xs leading-relaxed font-mono text-slate-200 overflow-auto ${maxHeightClass} whitespace-pre`}
      >
        {content || '# Empty configuration'}
      </pre>
    </div>
  );
}
