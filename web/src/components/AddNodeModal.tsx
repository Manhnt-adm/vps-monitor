import { useState, type FormEvent } from 'react';
import { api, ApiError, type NodeView } from '../api/client';
import { buildInstallCommand } from '../utils/format';

interface AddNodeModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (node: NodeView) => void;
}

export function AddNodeModal({ open, onClose, onCreated }: AddNodeModalProps) {
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [tags, setTags] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [issuedToken, setIssuedToken] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  if (!open) return null;

  const resetAndClose = () => {
    setName('');
    setRegion('');
    setTags('');
    setError(null);
    setIssuedToken(null);
    setCopied(false);
    onClose();
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      const res = await api.createNode({
        name: name.trim(),
        region: region.trim(),
        tags: tags.trim(),
      });
      onCreated(res.node);
      setIssuedToken(res.agent_token);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to create node.');
    } finally {
      setSubmitting(false);
    }
  };

  const installCmd = issuedToken
    ? buildInstallCommand(window.location.origin, issuedToken)
    : '';

  const copyCommand = async () => {
    if (!installCmd) return;
    try {
      await navigator.clipboard.writeText(installCmd);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 px-4">
      <div className="w-full max-w-lg bg-[#121417] border border-white/[0.08] rounded-md overflow-hidden">
        <div className="px-5 py-3.5 border-b border-white/[0.08] flex items-center justify-between">
          <h2 className="text-sm font-semibold text-[#f3f4f6]">
            {issuedToken ? 'Node Created — Install Agent' : 'Add Monitored Node'}
          </h2>
          <button
            type="button"
            onClick={resetAndClose}
            className="text-xs text-[#9ca3af] hover:text-white cursor-pointer"
          >
            Close
          </button>
        </div>

        {issuedToken ? (
          <div className="p-5 space-y-4">
            <div className="px-3 py-2 text-xs text-[#f59e0b] bg-[#f59e0b]/10 border border-[#f59e0b]/30 rounded">
              Save this command now. The agent token is shown only once and cannot be retrieved later.
            </div>

            <div>
              <div className="text-[11px] uppercase tracking-wider text-[#9ca3af] mb-1.5">
                Run on target VPS or Termux
              </div>
              <pre className="text-xs font-mono text-[#e5e7eb] bg-[#08090a] border border-white/[0.08] rounded p-3 overflow-x-auto whitespace-pre-wrap break-all">
                {installCmd}
              </pre>
            </div>

            <div className="flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={copyCommand}
                className="px-3.5 py-1.5 text-xs font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] rounded cursor-pointer"
              >
                {copied ? 'Copied!' : 'Copy Install Command'}
              </button>
              <button
                type="button"
                onClick={resetAndClose}
                className="px-3.5 py-1.5 text-xs text-[#d1d5db] border border-white/[0.08] rounded hover:bg-white/[0.05] cursor-pointer"
              >
                Done
              </button>
            </div>
          </div>
        ) : (
          <form onSubmit={handleSubmit} className="p-5 space-y-4">
            <div>
              <label className="block text-xs font-medium text-[#d1d5db] mb-1">
                Node Name
              </label>
              <input
                type="text"
                autoFocus
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="e.g. vps-oracle-2"
                className="w-full px-3 py-2 text-sm bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] placeholder-[#6b7280] focus:outline-none focus:border-[#3b82f6]"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-[#d1d5db] mb-1">
                  Region
                </label>
                <input
                  type="text"
                  value={region}
                  onChange={(e) => setRegion(e.target.value)}
                  placeholder="e.g. sg-1"
                  className="w-full px-3 py-2 text-sm bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] placeholder-[#6b7280] focus:outline-none focus:border-[#3b82f6]"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-[#d1d5db] mb-1">
                  Tags (comma-separated)
                </label>
                <input
                  type="text"
                  value={tags}
                  onChange={(e) => setTags(e.target.value)}
                  placeholder="e.g. oracle,1c1g"
                  className="w-full px-3 py-2 text-sm bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] placeholder-[#6b7280] focus:outline-none focus:border-[#3b82f6]"
                />
              </div>
            </div>

            {error && (
              <div className="px-3 py-2 text-xs text-[#ef4444] bg-[#ef4444]/10 border border-[#ef4444]/30 rounded">
                {error}
              </div>
            )}

            <div className="flex items-center justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={resetAndClose}
                className="px-3.5 py-1.5 text-xs text-[#d1d5db] border border-white/[0.08] rounded hover:bg-white/[0.05] cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={submitting || !name.trim()}
                className="px-3.5 py-1.5 text-xs font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] disabled:opacity-50 rounded cursor-pointer"
              >
                {submitting ? 'Creating...' : 'Create Node'}
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
