import { useQuery } from "@tanstack/react-query";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import type { Need } from "../overview/figures";
import { NeedRow } from "./NeedRow";

/** Needs lists everything waiting on the owner across agents, most urgent first. */
export function Needs() {
  const { data, isError } = useQuery({
    queryKey: ["needs"],
    queryFn: () => api<{ needs?: Need[] | null }>("/api/needs"),
    refetchInterval: 30_000,
  });
  if (isError) return <p role="alert" className="text-negative">What needs you could not be read. Try again.</p>;
  if (!data) return null;
  const needs = data.needs ?? [];
  const n = needs.length;

  return (
    <>
      <div className="mb-6">
        <h1 className="text-title font-semibold">Needs you</h1>
        <p className="mt-1 text-muted">
          {n === 0
            ? "Nothing is waiting on you."
            : `${n === 1 ? "1 item" : `${n} items`}, most urgent first. Each opens in its agent's own screens or its browser.`}
        </p>
      </div>
      {n === 0 ? (
        <Empty>Nothing needs you right now.</Empty>
      ) : (
        <div className="max-w-3xl rounded-card border px-5">
          {needs.map((need, i) => (
            <NeedRow key={i} need={need} />
          ))}
        </div>
      )}
    </>
  );
}
