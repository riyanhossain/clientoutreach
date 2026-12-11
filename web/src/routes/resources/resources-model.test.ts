import { describe, expect, it } from "vitest";
import { formatBytes, formatCpu, formatMicros, resourcePath } from "./resources-model";

describe("resource formatting", () => {
  it("formats model spend in dollars from micros", () => {
    expect(formatMicros(1_234_567)).toBe("$1.23");
  });

  it("formats memory in megabytes", () => {
    expect(formatBytes(42 * 1024 * 1024)).toBe("42 MB");
  });

  it("formats CPU tenths of a percent", () => {
    expect(formatCpu(6)).toBe("0.6%");
  });

  it("renders a visible point for a single resource sample", () => {
    expect(resourcePath(
      [{ at: "2026-01-02T00:00:00.000Z", cpu_milli: 135, mem_bytes: 240 * 1024 * 1024 }],
      "cpu_milli",
      "2026-01-01T00:00:00.000Z",
      "2026-01-02T00:00:00.000Z",
    )).toBe("M100.0 4.0 L100.0 4.0");
  });
});
