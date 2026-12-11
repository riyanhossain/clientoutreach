const dollars = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});
const megabytes = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const percent = new Intl.NumberFormat("en-US", { maximumFractionDigits: 1 });

export interface ResourceSample {
  at: string;
  cpu_milli: number;
  mem_bytes: number;
}

export type ResourceMetric = "cpu_milli" | "mem_bytes";

export function formatMicros(micros: number): string {
  return dollars.format(micros / 1_000_000);
}

export function formatBytes(bytes: number): string {
  return `${megabytes.format(bytes / (1024 * 1024))} MB`;
}

export function formatCpu(cpuMilli: number): string {
  return `${percent.format(cpuMilli / 10)}%`;
}

export function resourcePath(
  samples: ResourceSample[],
  metric: ResourceMetric,
  since: string,
  updatedAt: string,
): string {
  const start = Date.parse(since);
  const span = Date.parse(updatedAt) - start;
  const max = Math.max(1, ...samples.map((sample) => sample[metric]));
  const points = samples.map((sample) => ({
    x: ((Date.parse(sample.at) - start) / span) * 100,
    y: 28 - (sample[metric] / max) * 24,
  }));
  const path = points.map((point, index) =>
    `${index === 0 ? "M" : "L"}${point.x.toFixed(1)} ${point.y.toFixed(1)}`
  ).join(" ");
  if (points.length === 1) {
    const point = points[0];
    return `${path} L${point.x.toFixed(1)} ${point.y.toFixed(1)}`;
  }
  return path;
}
