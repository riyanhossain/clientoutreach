import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { Label } from "../../components/ui/label";
import { count, relativeTime } from "../../lib/format";
import { agentOf } from "../../nav";
import { contactNote, pageRange, plural, stageTone } from "./format";

interface LeadsPage {
  summary: {
    total: number;
    qualified: number;
    contacted: number;
    replied: number;
  };
  total: number;
  page: number;
  per_page: number;
  stages: { value: string; label: string }[];
  segments: string[];
  countries: string[];
  leads: {
    id: number;
    name: string;
    domain: string;
    country: string;
    segment: string;
    source: string;
    stage: string;
    stage_label: string;
    score: number | null;
    updated_at: string;
    contact: { contactable: boolean; reason?: string };
  }[];
}

interface ImportAnswer {
  created: number;
  merged: number;
  skipped: number;
  errors: { line: number; message: string }[];
  problem?: string;
}

export const selectClass = "h-8 rounded-control border border-control bg-surface px-2 text-ink";
const filters = ["q", "stage", "segment", "country"] as const;

/** Leads lists one agent's leads, 50 a page, with search, filters, adding one by hand and a CSV import. */
export function Leads() {
  // from the raw path: useParams decodes %2F, which would let a link put ../ into the API path
  const agent = agentOf(useLocation().pathname) ?? "";
  const [params, setParams] = useSearchParams();
  const base = `/api/agents/${agent}/leads`;
  // a bare "?" fails api's same-path check, so no filters means no query string
  const withFilters = (path: string) => (params.size ? `${path}?${params}` : path);
  const { data } = useQuery({
    queryKey: ["leads", agent, params.toString()],
    queryFn: () => api<LeadsPage>(withFilters(base)),
    enabled: agent !== "",
  });
  const page = data?.page ?? 1;
  const goTo = (p: number) => {
    const next = new URLSearchParams(params);
    if (p > 1) next.set("page", String(p));
    else next.delete("page");
    setParams(next);
  };

  if (!agent) return null;
  return (
    <>
      <div className="mb-5">
        <h1 className="text-title font-semibold">Leads</h1>
        {data && (
          <p className="mt-1 text-muted tabular-nums">
            <b className="font-medium text-ink">{plural(data.summary.total, "lead", "leads")}.</b>{" "}
            {count(data.summary.qualified)} qualified, {count(data.summary.contacted)} contacted,{" "}
            {count(data.summary.replied)} replied.
          </p>
        )}
      </div>

      <form
        key={params.toString()}
        role="search"
        className="mb-4 flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const next = new URLSearchParams();
          for (const k of filters) if (f.get(k)) next.set(k, String(f.get(k)));
          setParams(next);
        }}
      >
        <input
          type="search"
          name="q"
          defaultValue={params.get("q") ?? ""}
          placeholder="Search name or website"
          aria-label="Search name or website"
          className={`${selectClass} w-full frame:w-60`}
        />
        <Filter name="stage" label="Stage" any="Any stage" value={params.get("stage")} options={data?.stages ?? []} />
        <Filter
          name="segment"
          label="Segment"
          any="Any segment"
          value={params.get("segment")}
          options={(data?.segments ?? []).map((s) => ({ value: s, label: s }))}
        />
        <Filter
          name="country"
          label="Country"
          any="Any country"
          value={params.get("country")}
          options={(data?.countries ?? []).map((c) => ({ value: c, label: c }))}
        />
        <Button type="submit">Filter</Button>
        <Button asChild>
          <a href={withFilters(`${base}.csv`)} download="leads.csv">Download</a>
        </Button>
        <span className="ml-auto text-small text-muted tabular-nums">
          {data && pageRange(page, data.per_page, data.leads.length, data.total)}
        </span>
      </form>

      {data && <LeadsTable leads={data.leads} />}
      <div className="mt-3 flex items-center gap-2">
        <span className="text-small text-muted">Newest first, 50 per page</span>
        <span className="flex-1" />
        {page > 1 && (
          <Button size="sm" onClick={() => goTo(page - 1)}>
            Previous 50
          </Button>
        )}
        {data && page * data.per_page < data.total && (
          <Button size="sm" onClick={() => goTo(page + 1)}>
            Next 50
          </Button>
        )}
      </div>

      <div className="mt-6 grid gap-4 frame:grid-cols-2">
        <AddLead base={base} />
        <ImportLeads base={base} />
      </div>
    </>
  );
}

function LeadsTable({ leads }: { leads: LeadsPage["leads"] }) {
  return leads.length === 0 ? (
    <Empty>No leads match.</Empty>
  ) : (
    <div className="overflow-x-auto rounded-card border">
      <table className="w-full text-left">
        <thead className="text-small text-muted">
          <tr className="border-b">
            <th className="px-4 py-2.5 font-medium">Lead</th>
            <th className="hidden px-4 py-2.5 font-medium frame:table-cell">Country</th>
            <th className="hidden px-4 py-2.5 font-medium frame:table-cell">Segment</th>
            <th className="px-4 py-2.5 font-medium">Stage</th>
            <th className="px-4 py-2.5 text-right font-medium">Score</th>
            <th className="hidden px-4 py-2.5 font-medium frame:table-cell">Source</th>
            <th className="hidden px-4 py-2.5 text-right font-medium frame:table-cell">Updated</th>
          </tr>
        </thead>
        <tbody>
          {leads.map((l) => {
            const note = contactNote(l);
            return (
              <tr key={l.id} className="border-b last:border-0">
                <td className="px-4 py-2.5">
                  <Link to={String(l.id)} className="font-medium hover:underline">
                    {l.name}
                  </Link>
                  {l.domain && <span className="block text-small text-muted">{l.domain}</span>}
                </td>
                <td className="hidden px-4 py-2.5 frame:table-cell">{l.country}</td>
                <td className="hidden px-4 py-2.5 frame:table-cell">{l.segment}</td>
                <td className="px-4 py-2.5">
                  <Pill tone={stageTone(l.stage)}>{l.stage_label}</Pill>
                  {note && <span className="mt-1 block text-small text-muted">{note}</span>}
                </td>
                <td className="px-4 py-2.5 text-right tabular-nums">{l.score ?? "–"}</td>
                <td className="hidden px-4 py-2.5 text-muted frame:table-cell">{l.source}</td>
                <td className="hidden px-4 py-2.5 text-right text-muted tabular-nums frame:table-cell">
                  {relativeTime(l.updated_at, new Date())}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function Filter({
  name,
  label,
  any,
  value,
  options,
}: {
  name: string;
  label: string;
  any: string;
  value: string | null;
  options: { value: string; label: string }[];
}) {
  return (
    <select name={name} aria-label={label} defaultValue={value ?? ""} className={selectClass}>
      <option value="">{any}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

function AddLead({ base }: { base: string }) {
  const navigate = useNavigate();
  const add = useMutation({
    mutationFn: (body: Record<string, string>) =>
      api<{ id: number }>(base, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: ({ id }) => navigate(String(id)),
  });
  const fields = add.error instanceof ApiError ? add.error.fields : {};

  return (
    <Panel title="Add a lead">
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          add.mutate(Object.fromEntries([...new FormData(e.currentTarget)].map(([k, v]) => [k, String(v)])));
        }}
      >
        <Field id="name" label="Name" required error={fields.name} />
        <div className="grid gap-3 frame:grid-cols-2">
          <Field id="website" label="Website" spellCheck={false} error={fields.website} />
          <Field id="email" label="Email" type="email" spellCheck={false} error={fields.email} />
        </div>
        <div className="grid gap-3 frame:grid-cols-3">
          <Field id="country" label="Country" placeholder="US" maxLength={2} error={fields.country} />
          <Field id="city" label="City" />
          <Field id="segment" label="Segment" />
        </div>
        {add.isError && !Object.keys(fields).length && (
          <p className="text-small text-negative">Something went wrong. Try again.</p>
        )}
        <div className="flex justify-end">
          <Button type="submit" variant="primary" disabled={add.isPending}>
            Add lead
          </Button>
        </div>
      </form>
    </Panel>
  );
}

function ImportLeads({ base }: { base: string }) {
  const queryClient = useQueryClient();
  const upload = useMutation({
    // the file goes as the body itself, so the server reads it as one CSV
    mutationFn: (file: File) =>
      api<ImportAnswer>(`${base}/import`, {
        method: "POST",
        body: file,
        headers: { "Content-Type": "text/csv" },
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["leads"] }),
  });
  const res = upload.data;
  const fileError = upload.error instanceof ApiError ? upload.error.fields.file : undefined;

  return (
    <Panel title="Import a CSV file">
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          const file = new FormData(e.currentTarget).get("file");
          if (file instanceof File) upload.mutate(file);
        }}
      >
        <p className="text-small text-muted">
          The first row names the columns: name (required), website, email, country, city and segment. Each row needs an
          email or a website. Up to 5 MB.
        </p>
        <div className="grid gap-2">
          <Label htmlFor="file">File</Label>
          <input id="file" name="file" type="file" accept=".csv,text/csv" required className="text-small" />
          {fileError && <p className="text-small text-negative">{fileError}</p>}
        </div>
        <div className="flex justify-end">
          <Button type="submit" disabled={upload.isPending}>
            Import
          </Button>
        </div>
      </form>
      {res && (
        <div className="mt-4 grid gap-2 border-t pt-4" role="status">
          {res.problem ? (
            <p className="text-negative">
              <b className="font-medium">The file was not imported.</b> {res.problem}
            </p>
          ) : (
            <p className="tabular-nums">
              <b className="font-medium">
                {count(res.created)} created, {count(res.merged)} merged, {count(res.skipped)} skipped.
              </b>{" "}
              <span className="text-muted">Merged rows matched a lead you already had.</span>
            </p>
          )}
          {res.errors.length > 0 && (
            <table className="w-full text-left text-small">
              <caption className="text-left text-muted">
                Rows skipped, or imported without an address. Line 1 is the header.
              </caption>
              <tbody>
                {res.errors.map((e) => (
                  <tr key={e.line} className="border-b last:border-0">
                    <td className="w-20 py-1.5 tabular-nums">Line {e.line}</td>
                    <td className="py-1.5">{e.message}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
    </Panel>
  );
}
