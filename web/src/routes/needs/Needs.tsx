import { useQuery } from "@tanstack/react-query";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { PageHeader } from "../../components/PageHeader";
import { Panel } from "../../components/Panel";
import { NeedRow, type NeedItem } from "./NeedRow";

/** Needs lists everything waiting on the owner across agents, most urgent first. */
export function Needs() {
  const { data, isError } = useQuery({
    queryKey: ["needs"],
    queryFn: () => api<{ needs?: NeedItem[] | null }>("/api/needs"),
    refetchInterval: 30_000,
  });
  if (isError) return <p role="alert" className="text-negative">What needs you could not be read. Try again.</p>;
  if (!data) return null;
  const needs = data.needs ?? [];
  const n = needs.length;

  return (
    <>
      <PageHeader
        title="Needs you"
        sub={
          n === 0
            ? "Nothing is waiting on you."
            : `${n === 1 ? "1 item" : `${n} items`}, most urgent first. Each opens in its agent's own screens or its browser.`
        }
      />
      {n === 0 ? (
        <Empty>Nothing needs you right now.</Empty>
      ) : (
        <Panel className="max-w-3xl">
          <ul>
            {needs.map((need, i) => (
              <NeedRow key={i} need={need} />
            ))}
          </ul>
        </Panel>
      )}
    </>
  );
}
