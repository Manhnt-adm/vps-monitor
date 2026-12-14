import { useEffect, useId, useRef, useState } from 'react';
import { BarChart2 } from 'lucide-react';
import type { MetricPoint, TimeRange } from '../api/client';
import { formatBps } from '../utils/format';

export type ChartKind = 'cpu' | 'ram' | 'net' | 'latency';

interface MetricChartProps {
  title: string;
  kind: ChartKind;
  points: MetricPoint[];
  range: TimeRange;
  memTotalBytes?: number;
}

function formatAxisTime(ts: number, range: TimeRange): string {
  const d = new Date(ts * 1000);
  if (range === '7d') {
    return `${d.getDate()}/${d.getMonth() + 1} ${String(d.getHours()).padStart(2, '0')}:00`;
  }
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

export function MetricChart({
  title,
  kind,
  points,
  range,
  memTotalBytes = 0,
}: MetricChartProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(420);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const gradId = useId().replace(/:/g, '_');

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const w = Math.floor(el.clientWidth);
      if (w > 120) setWidth(w);
    };
    update();
    if (typeof ResizeObserver !== 'undefined') {
      const ro = new ResizeObserver(update);
      ro.observe(el);
      return () => ro.disconnect();
    }
    return undefined;
  }, []);

  const height = 148;
  const padL = 50;
  const padR = 10;
  const padT = 12;
  const padB = 22;
  const plotW = Math.max(80, width - padL - padR);
  const plotH = height - padT - padB;

  const series = points.map((p) => {
    if (kind === 'cpu') {
      return { ts: p.ts, primary: p.cpu_percent, secondary: p.cpu_max };
    }
    if (kind === 'ram') {
      const pct =
        memTotalBytes > 0
          ? Math.min(100, Math.max(0, (p.mem_used_bytes / memTotalBytes) * 100))
          : 0;
      return { ts: p.ts, primary: pct, secondary: null };
    }
    if (kind === 'latency') {
      return { ts: p.ts, primary: p.latency_ms ?? 0, secondary: null };
    }
    return { ts: p.ts, primary: p.net_rx_bps, secondary: p.net_tx_bps };
  });

  let maxY = 100;
  if (kind === 'net') {
    let peak = 1024;
    for (const s of series) {
      if (s.primary > peak) peak = s.primary;
      if (s.secondary !== null && s.secondary > peak) peak = s.secondary;
    }
    maxY = peak * 1.15;
  } else if (kind === 'latency') {
    let peak = 50;
    for (const s of series) {
      if (s.primary > peak) peak = s.primary;
    }
    maxY = Math.ceil(peak * 1.2);
  }

  const xAt = (i: number) =>
    series.length <= 1
      ? padL + plotW / 2
      : padL + (i / (series.length - 1)) * plotW;

  const yAt = (val: number) => {
    const ratio = maxY > 0 ? Math.min(1, Math.max(0, val / maxY)) : 0;
    return padT + plotH - ratio * plotH;
  };

  const buildPath = (vals: number[]) =>
    vals
      .map((v, i) => `${i === 0 ? 'M' : 'L'}${xAt(i).toFixed(1)},${yAt(v).toFixed(1)}`)
      .join(' ');

  const primaryVals = series.map((s) => s.primary);
  const primaryPath = series.length > 0 ? buildPath(primaryVals) : '';
  const areaPath =
    series.length > 1
      ? `${primaryPath} L${xAt(series.length - 1).toFixed(1)},${(padT + plotH).toFixed(1)} L${xAt(0).toFixed(1)},${(padT + plotH).toFixed(1)} Z`
      : '';

  const secondaryPath =
    series.length > 0 && series[0].secondary !== null
      ? buildPath(series.map((s) => s.secondary ?? 0))
      : '';

  const formatYLabel = (val: number) => {
    if (kind === 'net') return formatBps(val);
    if (kind === 'latency') return `${Math.round(val)} ms`;
    return `${Math.round(val)}%`;
  };

  const activePoint =
    hoverIdx !== null && hoverIdx >= 0 && hoverIdx < series.length
      ? series[hoverIdx]
      : series.length > 0
      ? series[series.length - 1]
      : null;

  const primaryColor =
    kind === 'net' ? '#10b981' : kind === 'latency' ? '#0ea5e9' : '#3b82f6';

  const pickIndexFromClientX = (clientX: number, rect: DOMRect) => {
    if (series.length === 0) return;
    const relX = ((clientX - rect.left) / rect.width) * width - padL;
    const ratio = Math.min(1, Math.max(0, relX / plotW));
    setHoverIdx(Math.round(ratio * (series.length - 1)));
  };

  return (
    <div
      ref={containerRef}
      className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg p-3"
    >
      <div className="flex items-center justify-between gap-2 mb-2 min-h-[18px]">
        <span className="text-xs font-medium text-[var(--text-primary)] truncate">
          {title}
        </span>
        {activePoint ? (
          <div className="flex items-center gap-2.5 text-[11px] font-mono tabular-nums shrink-0">
            <span className="text-[var(--text-muted)]">
              {formatAxisTime(activePoint.ts, range)}
            </span>
            {kind === 'cpu' && (
              <>
                <span className="text-[#3b82f6] font-medium">
                  TB {activePoint.primary.toFixed(1)}%
                </span>
                {activePoint.secondary !== null && (
                  <span className="text-[#f59e0b]">
                    Đỉnh {activePoint.secondary.toFixed(1)}%
                  </span>
                )}
              </>
            )}
            {kind === 'ram' && (
              <span className="text-[#3b82f6] font-medium">
                {activePoint.primary.toFixed(1)}%
              </span>
            )}
            {kind === 'latency' && (
              <span className="text-[#0ea5e9] font-medium">
                {Math.round(activePoint.primary)} ms
              </span>
            )}
            {kind === 'net' && (
              <>
                <span className="text-[#10b981] font-medium">
                  ↓ {formatBps(activePoint.primary)}
                </span>
                {activePoint.secondary !== null && (
                  <span className="text-[#3b82f6] font-medium">
                    ↑ {formatBps(activePoint.secondary)}
                  </span>
                )}
              </>
            )}
          </div>
        ) : (
          <span className="text-[11px] font-mono text-[var(--text-muted)]">--</span>
        )}
      </div>

      {series.length === 0 ? (
        <div className="h-[148px] flex flex-col items-center justify-center gap-1.5 text-xs text-[var(--text-muted)]">
          <BarChart2 className="w-4 h-4 opacity-50" />
          <span>Chưa có mẫu dữ liệu trong khoảng thời gian này.</span>
        </div>
      ) : (
        <svg
          width={width}
          height={height}
          viewBox={`0 0 ${width} ${height}`}
          className="w-full h-[148px] select-none overflow-visible touch-pan-y"
          onMouseLeave={() => setHoverIdx(null)}
          onMouseMove={(e) => {
            pickIndexFromClientX(e.clientX, e.currentTarget.getBoundingClientRect());
          }}
          onTouchStart={(e) => {
            if (e.touches[0]) {
              pickIndexFromClientX(
                e.touches[0].clientX,
                e.currentTarget.getBoundingClientRect()
              );
            }
          }}
          onTouchMove={(e) => {
            if (e.touches[0]) {
              pickIndexFromClientX(
                e.touches[0].clientX,
                e.currentTarget.getBoundingClientRect()
              );
            }
          }}
          onTouchEnd={() => setHoverIdx(null)}
        >
          <defs>
            <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={primaryColor} stopOpacity="0.20" />
              <stop offset="100%" stopColor={primaryColor} stopOpacity="0.01" />
            </linearGradient>
          </defs>

          {[0, 0.5, 1].map((t) => {
            const y = padT + plotH * (1 - t);
            return (
              <g key={t}>
                <line
                  x1={padL}
                  y1={y}
                  x2={padL + plotW}
                  y2={y}
                  stroke="var(--chart-grid)"
                  strokeWidth="1"
                />
                <text
                  x={padL - 6}
                  y={y + 3}
                  textAnchor="end"
                  fill="var(--text-muted)"
                  fontSize="9"
                  fontFamily="JetBrains Mono, ui-monospace, monospace"
                >
                  {formatYLabel(maxY * t)}
                </text>
              </g>
            );
          })}

          {areaPath && <path d={areaPath} fill={`url(#${gradId})`} />}

          {secondaryPath && (
            <path
              d={secondaryPath}
              fill="none"
              stroke={kind === 'net' ? '#3b82f6' : '#f59e0b'}
              strokeWidth="1.25"
              strokeOpacity={kind === 'net' ? 0.9 : 0.65}
              strokeDasharray={kind === 'cpu' ? '3 2' : undefined}
            />
          )}

          {primaryPath && (
            <path
              d={primaryPath}
              fill="none"
              stroke={primaryColor}
              strokeWidth="1.6"
              strokeLinejoin="round"
            />
          )}

          {hoverIdx !== null && series[hoverIdx] && (
            <g>
              <line
                x1={xAt(hoverIdx)}
                y1={padT}
                x2={xAt(hoverIdx)}
                y2={padT + plotH}
                stroke="var(--chart-hover)"
                strokeWidth="1"
              />
              <circle
                cx={xAt(hoverIdx)}
                cy={yAt(series[hoverIdx].primary)}
                r="3"
                fill={primaryColor}
              />
            </g>
          )}

          {series.length > 1 && (
            <>
              <text
                x={padL}
                y={height - 4}
                textAnchor="start"
                fill="var(--text-muted)"
                fontSize="9"
                fontFamily="JetBrains Mono, ui-monospace, monospace"
              >
                {formatAxisTime(series[0].ts, range)}
              </text>
              <text
                x={padL + plotW}
                y={height - 4}
                textAnchor="end"
                fill="var(--text-muted)"
                fontSize="9"
                fontFamily="JetBrains Mono, ui-monospace, monospace"
              >
                {formatAxisTime(series[series.length - 1].ts, range)}
              </text>
            </>
          )}
        </svg>
      )}
    </div>
  );
}
