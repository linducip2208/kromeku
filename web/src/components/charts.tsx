import { useId } from "react";
import { fmtCompact } from "../lib/format";

export interface Point {
  label: string;
  value: number;
}

export function AreaChart({
  data,
  height = 200,
  color = "#4f46e5",
  valueFormat = (v: number) => fmtCompact(v),
}: {
  data: Point[];
  height?: number;
  color?: string;
  valueFormat?: (v: number) => string;
}) {
  const gradientId = useId().replace(/:/g, "");
  const width = 720;
  const pad = { top: 16, right: 12, bottom: 26, left: 44 };
  const innerW = width - pad.left - pad.right;
  const innerH = height - pad.top - pad.bottom;
  const values = data.map((d) => d.value);
  const max = Math.max(1, ...values);
  const series = data.length === 1 ? [data[0]!, data[0]!] : data;
  const stepX = series.length > 1 ? innerW / (series.length - 1) : 0;
  const points = series.map((d, i) => ({
    x: pad.left + i * stepX,
    y: pad.top + innerH - (d.value / max) * innerH,
    ...d,
  }));
  const line = points.map((p, i) => `${i === 0 ? "M" : "L"}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
  const area = points.length
    ? `${line} L${points[points.length - 1]!.x.toFixed(1)},${(pad.top + innerH).toFixed(1)} L${points[0]!.x.toFixed(1)},${(pad.top + innerH).toFixed(1)} Z`
    : "";

  if (data.length === 0) {
    return <div className="chart-empty">No data for this period</div>;
  }

  return (
    <svg className="chart" viewBox={`0 0 ${width} ${height}`} role="img" aria-label="Time series chart">
      <defs>
        <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.22" />
          <stop offset="100%" stopColor={color} stopOpacity="0.01" />
        </linearGradient>
      </defs>
      {[0, 0.25, 0.5, 0.75, 1].map((ratio) => {
        const y = pad.top + innerH * ratio;
        return (
          <g key={ratio}>
            <line x1={pad.left} x2={width - pad.right} y1={y} y2={y} stroke="#e8ebf3" strokeWidth="1" />
            <text x={pad.left - 8} y={y + 3} textAnchor="end" className="chart-axis">
              {valueFormat(max * (1 - ratio))}
            </text>
          </g>
        );
      })}
      <path d={area} fill={`url(#${gradientId})`} />
      <path d={line} fill="none" stroke={color} strokeWidth="2.2" strokeLinejoin="round" strokeLinecap="round" />
      {points.length <= 40 &&
        points.map((p) => <circle key={p.x + p.label} cx={p.x} cy={p.y} r="2.4" fill={color} />)}
      {data.length === 1
        ? (() => {
            const p = points[0]!;
            return (
              <text x={p.x} y={height - 6} textAnchor="start" className="chart-axis">
                {p.label}
              </text>
            );
          })()
        : [0, Math.floor((data.length - 1) / 2), data.length - 1].map((idx, i) => {
            const p = points[idx];
            if (!p) return null;
            return (
              <text
                key={`${idx}-${i}`}
                x={p.x}
                y={height - 6}
                textAnchor={i === 0 ? "start" : idx === data.length - 1 ? "end" : "middle"}
                className="chart-axis"
              >
                {p.label}
              </text>
            );
          })}
    </svg>
  );
}

export function BarList({
  items,
  valueFormat = (v: number) => fmtCompact(v),
  color = "#4f46e5",
}: {
  items: { label: string; value: number; hint?: string }[];
  valueFormat?: (v: number) => string;
  color?: string;
}) {
  const max = Math.max(1, ...items.map((i) => i.value));
  if (items.length === 0) return <p className="muted small">No data yet.</p>;
  return (
    <div className="bar-list">
      {items.map((item) => (
        <div className="bar-row" key={item.label}>
          <div className="bar-meta">
            <span>{item.label}</span>
            <strong>{valueFormat(item.value)}</strong>
          </div>
          <div className="bar-track">
            <div className="bar-fill" style={{ width: `${(item.value / max) * 100}%`, background: color }} />
          </div>
          {item.hint && <span className="bar-hint">{item.hint}</span>}
        </div>
      ))}
    </div>
  );
}

const DONUT_COLORS = ["#4f46e5", "#0ea5e9", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#14b8a6"];

export function Donut({
  segments,
  center,
  caption,
}: {
  segments: { label: string; value: number }[];
  center: string;
  caption?: string;
}) {
  const total = segments.reduce((sum, s) => sum + s.value, 0);
  let acc = 0;
  const stops: string[] = [];
  segments.forEach((segment, i) => {
    const start = total > 0 ? (acc / total) * 100 : 0;
    acc += segment.value;
    const end = total > 0 ? (acc / total) * 100 : 0;
    stops.push(`${DONUT_COLORS[i % DONUT_COLORS.length]} ${start}% ${end}%`);
  });
  const background = total > 0 ? `conic-gradient(${stops.join(", ")})` : "#eef1f7";
  return (
    <div className="donut-wrap">
      <div className="donut" style={{ background }}>
        <div className="donut-hole">
          <strong>{center}</strong>
          {caption && <span>{caption}</span>}
        </div>
      </div>
      <ul className="legend">
        {segments.map((segment, i) => (
          <li key={segment.label}>
            <i style={{ background: DONUT_COLORS[i % DONUT_COLORS.length] }} />
            <span>{segment.label}</span>
            <strong>{segment.value}</strong>
          </li>
        ))}
      </ul>
    </div>
  );
}

export function Sparkline({ values, color = "#4f46e5", width = 120, height = 36 }: { values: number[]; color?: string; width?: number; height?: number }) {
  if (values.length === 0) return null;
  const max = Math.max(1, ...values);
  const step = values.length > 1 ? width / (values.length - 1) : 0;
  const path = values
    .map((v, i) => `${i === 0 ? "M" : "L"}${i * step},${height - (v / max) * (height - 4) - 2}`)
    .join(" ");
  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} aria-hidden="true">
      <path d={path} fill="none" stroke={color} strokeWidth="1.8" strokeLinecap="round" />
    </svg>
  );
}
