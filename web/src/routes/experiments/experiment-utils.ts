export function waitingCount(contacted: number, counted: number): number {
  return Math.max(0, contacted - counted);
}
