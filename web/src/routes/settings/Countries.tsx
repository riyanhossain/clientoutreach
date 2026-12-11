import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router";
import { api, ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import { SettingsTabs } from "./Settings";

interface Country {
  code: string;
  name: string;
  tier: number;
  email_mode: "on" | "published_only" | "companies_only" | "off";
  note: string;
  verified_at?: string;
}

interface CountriesData {
  on: number;
  total: number;
  countries: Country[];
}

const modes: { value: Country["email_mode"]; label: string }[] = [
  { value: "on", label: "On" },
  { value: "published_only", label: "Published addresses only" },
  { value: "companies_only", label: "Companies only" },
  { value: "off", label: "Off" },
];

function agentApi(id: string) {
  return `/api/agents/${encodeURIComponent(id)}/settings/countries`;
}

function tierLabel(tier: number): string {
  if (tier === 1) return "Tier 1, start here";
  if (tier === 2) return "Tier 2, large and non-English";
  if (tier === 3) return "Tier 3, smaller markets";
  return "Other countries";
}

function CountryRow({
  country,
  save,
  isPending,
  error,
}: {
  country: Country;
  save: (code: string, value: { email_mode: string; note: string }) => void;
  isPending: boolean;
  error: string | null;
}) {
  return (
    <form
      className="grid gap-3 border-t border-rule py-4 sm:grid-cols-[minmax(120px,1fr)_minmax(200px,230px)_minmax(160px,1fr)_auto] sm:items-center"
      onSubmit={(event) => {
        event.preventDefault();
        const form = new FormData(event.currentTarget);
        save(country.code, {
          email_mode: String(form.get("email_mode")),
          note: String(form.get("note") ?? ""),
        });
      }}
    >
      <div>
        <div className="font-medium">{country.name}</div>
        <div className="text-small text-muted">Tier {country.tier}</div>
      </div>
      <label className="grid gap-1">
        <span className="text-small text-muted">Cold email</span>
        <select name="email_mode" defaultValue={country.email_mode} aria-label={`Cold email in ${country.name}`} className="h-9 w-full rounded-control border border-control bg-surface px-3">
          {modes.map((mode) => <option key={mode.value} value={mode.value}>{mode.label}</option>)}
        </select>
      </label>
      <label className="grid gap-1">
        <span className="text-small text-muted">Why</span>
        <input name="note" defaultValue={country.note} placeholder="Name the official source" aria-label={`Why, for ${country.name}`} className="h-9 w-full rounded-control border border-control bg-surface px-3" />
        {error && <span role="alert" className="text-small text-negative">{error}</span>}
      </label>
      <div className="flex items-center justify-between gap-3 sm:flex-col sm:items-end">
        <span className="text-small tabular-nums text-muted">
          {country.verified_at
            ? new Intl.DateTimeFormat("en", { day: "numeric", month: "short" }).format(new Date(country.verified_at))
            : "Not checked"}
        </span>
        <Button type="submit" disabled={isPending}>Save</Button>
      </div>
    </form>
  );
}

/** Countries shows the checked email modes for this agent's target markets. */
export function Countries() {
  const id = agentOf(useLocation().pathname) ?? "";
  const queryClient = useQueryClient();
  const queryKey = ["agent", id, "countries"];
  const { data, isPending, error } = useQuery({
    queryKey,
    queryFn: () => api<CountriesData>(agentApi(id)),
  });
  const save = useMutation({
    mutationFn: ({ code, value }: { code: string; value: { email_mode: string; note: string } }) => {
      if (!/^[A-Z]{2}$/.test(code)) throw new Error("Invalid country code.");
      return api(`${agentApi(id)}/${code}`, { method: "PATCH", body: JSON.stringify(value) });
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });

  if (isPending) return <p role="status" className="text-muted">Loading countries…</p>;
  if (error || !data) return <p role="alert" className="text-negative">Countries could not be loaded.</p>;

  const groups = [...new Set(data.countries.map((country) => country.tier))];
  const errorMessage =
    save.error instanceof ApiError
      ? Object.values(save.error.fields).join(" ") || "This country could not be saved."
      : save.error
        ? "This country could not be saved."
        : null;

  return (
    <div className="grid gap-5">
      <header>
        <h1 className="text-title font-semibold">Countries</h1>
        <p className="mt-1 text-muted">
          <strong className="font-medium text-ink">Cold email is on in {data.on} of {data.total} countries.</strong>{" "}
          The other {data.total - data.on} stay off until their rule has been checked against an official source.
        </p>
      </header>
      <SettingsTabs id={id} current="countries" />
      {groups.length ? (
        groups.map((tier) => (
          <section key={tier} className="grid gap-2">
            <h2 className="text-section font-semibold">{tierLabel(tier)}</h2>
            <Panel className="p-4">
              {data.countries.filter((country) => country.tier === tier).map((country) => (
                <CountryRow
                  key={country.code}
                  country={country}
                  save={(code, value) => save.mutate({ code, value })}
                  isPending={save.isPending && save.variables?.code === country.code}
                  error={save.variables?.code === country.code ? errorMessage : null}
                />
              ))}
            </Panel>
          </section>
        ))
      ) : <Empty>No target countries are configured.</Empty>}
      <p className="max-w-3xl text-small text-muted">
        Social outreach runs in all target countries because it answers people's own posts. Turning email on for a country needs a note naming the official source, such as the regulator's own guidance.
      </p>
    </div>
  );
}
