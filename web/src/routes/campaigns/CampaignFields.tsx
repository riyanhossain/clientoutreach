import { useMutation } from "@tanstack/react-query";
import { Globe, type LucideIcon, MapPin, Search, Users, X } from "lucide-react";
import { type ComponentProps, type ReactNode, useState } from "react";
import { Link } from "react-router";
import { api, ApiError } from "../../api/client";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { Pill } from "../../components/Pill";
import { addArea, type Area, type CampaignForm, categoryExamples, removeAt, segments, setAt, textRows } from "./campaign-form";

export interface Country {
  code: string;
  name: string;
  email_mode: string;
}

export interface SectionProps {
  form: CampaignForm;
  set: (patch: Partial<CampaignForm>) => void;
  errors: Record<string, string>;
}

export const selectClass = "h-10 w-full rounded-control border border-control bg-surface px-3 text-ink";

/** Section is one group of the campaign's fields: a panel with its title, what it does, then the fields. */
export function Section({ title, icon, desc, children }: { title: string; icon: LucideIcon; desc: ReactNode; children: ReactNode }) {
  return (
    <Panel title={title} icon={icon}>
      <p className="-mt-1.5 mb-4 text-small text-muted">{desc}</p>
      <div className="grid min-w-0 gap-4">{children}</div>
    </Panel>
  );
}

export function ErrorText({ children }: { children?: string }) {
  return children ? <p role="alert" className="text-small text-negative">{children}</p> : null;
}

function Select({ id, label, value, options, onChange, error }: {
  id: string; label: string; value: string; options: { value: string; label: string }[];
  onChange: (value: string) => void; error?: string;
}) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      <select id={id} className={selectClass} value={value} onChange={(e) => onChange(e.currentTarget.value)}>
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
      <ErrorText>{error}</ErrorText>
    </div>
  );
}

export function WhoToContact({ form, set, errors }: SectionProps) {
  return (
    <Section
      title="Who to contact"
      icon={Users}
      desc={form.channel === "linkedin"
        ? "People posting publicly on LinkedIn about what you help with. Every comment, connection request and message waits for you on Approvals."
        : "Small businesses whose website has a problem the bot can point to. Only leads scoring at or above the minimum are enrolled."}
    >
      <div className="grid gap-4 frame:grid-cols-3">
        <Field id="name" label="Name" value={form.name} error={errors.name} onChange={(e) => set({ name: e.currentTarget.value })} />
        <Select id="segment" label="Segment" value={form.segment} options={segments} error={errors.segment} onChange={(segment) => set({ segment })} />
        <Select id="channel" label="Channel" value={form.channel} error={errors.channel} onChange={(channel) => set({ channel })}
          options={[{ value: "email", label: "Email" }, { value: "linkedin", label: "LinkedIn" }]} />
        <Field id="daily_cap" label="New leads a day" inputMode="numeric" value={form.dailyCap} error={errors.daily_cap}
          onChange={(e) => set({ dailyCap: e.currentTarget.value })} />
        <Field id="min_score" label="Minimum score" inputMode="numeric" value={form.minScore} error={errors.min_score}
          onChange={(e) => set({ minScore: e.currentTarget.value })} />
        <Select id="status" label="Status" value={form.status} error={errors.status} onChange={(status) => set({ status })}
          options={[{ value: "draft", label: "Draft" }, { value: "active", label: "Active" }, { value: "paused", label: "Paused" }]} />
      </div>
    </Section>
  );
}

function TextRows({ label, values, max, min, onChange, ...input }: {
  label: string; values: string[]; max: number; min: number; onChange: (values: string[]) => void;
} & Omit<ComponentProps<"input">, "onChange">) {
  const rows = textRows(values, max, min);
  return rows.map((value, i) => (
    <Input key={i} aria-label={label} value={value} {...input} onChange={(e) => onChange(setAt(rows, i, e.currentTarget.value))} />
  ));
}

export function Phrases({ form, set, errors, saved }: SectionProps & { saved: string[] }) {
  return (
    <Section title="Search phrases on LinkedIn" icon={Search} desc="Once a day, the bot searches public LinkedIn posts for each phrase (1 to 10 phrases, up to 100 characters each) and records matching posts as signals.">
      {saved.length > 0 && (
        <div className="grid gap-2"><span className="text-small text-muted">Saved phrases</span>
          <div className="flex flex-wrap gap-2">{saved.map((p) => <Pill key={p}>{p}</Pill>)}</div>
        </div>
      )}
      <div className="grid gap-2">
        <Label>Phrases</Label>
        <TextRows label="Search phrase" values={form.phrases} max={10} min={3} maxLength={100}
          placeholder="e.g. patients calling to book" onChange={(phrases) => set({ phrases })} />
        <ErrorText>{errors.phrases}</ErrorText>
      </div>
    </Section>
  );
}

export function WhereToHunt({ form, set, errors, agent, countries }: SectionProps & { agent: string; countries: Country[] }) {
  return (
    <Section title="Where to hunt" icon={MapPin} desc="The bot looks in open map data for businesses in these places and categories that list a website. It hunts once a day.">
      <div className="grid gap-2">
        <span className="text-small text-muted">Places</span>
        <div className="flex flex-wrap gap-2">
          {form.areas.length === 0 && <span className="text-muted">None yet</span>}
          {form.areas.map((a, i) => (
            <span key={a.osm_area_id} className="inline-flex items-center gap-1 rounded-md bg-pill-neutral py-1 pr-1 pl-2 text-small text-pill-neutral-ink">
              {a.name}, {a.country}
              <Button variant="ghost" size="icon" className="size-5" aria-label={`Remove ${a.name}`} onClick={() => set({ areas: removeAt(form.areas, i) })}><X /></Button>
            </span>
          ))}
        </div>
      </div>
      <PlaceSearch agent={agent} countries={countries} initialCountry={form.countries[0] ?? "US"}
        onFound={(area) => set({ areas: addArea(form.areas, area) })} />
      <div className="grid gap-2">
        <Label>Categories</Label>
        <TextRows label="Category" values={form.categories} max={Infinity} min={1} list="category-examples" spellCheck={false}
          placeholder="key=value, such as amenity=dentist" onChange={(categories) => set({ categories })} />
        <datalist id="category-examples">{categoryExamples.map((c) => <option key={c} value={c} />)}</datalist>
        <ErrorText>{errors.categories}</ErrorText>
      </div>
    </Section>
  );
}

function PlaceSearch({ agent, countries, initialCountry, onFound }: {
  agent: string; countries: Country[]; initialCountry: string; onFound: (area: Area) => void;
}) {
  const [place, setPlace] = useState("");
  const [country, setCountry] = useState(initialCountry);
  const find = useMutation({
    mutationFn: () => api<Area>(`/api/agents/${agent}/places/find`, { method: "POST", body: JSON.stringify({ place, country }) }),
    onSuccess: (area) => {
      onFound(area);
      setPlace("");
    },
  });
  const err = find.error instanceof ApiError ? find.error.fields.place ?? find.error.fields.country ?? find.error.message : find.error && "The place search did not answer. Try again in a moment.";
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap gap-2">
        <Input className="min-w-40 flex-1" aria-label="Town or city" placeholder="Add a town or city" value={place}
          onChange={(e) => setPlace(e.currentTarget.value)} onKeyDown={(e) => e.key === "Enter" && find.mutate()} />
        <select className={`${selectClass} frame:w-52`} aria-label="Country of the place" value={country} onChange={(e) => setCountry(e.currentTarget.value)}>
          {countries.map((c) => <option key={c.code} value={c.code}>{c.name}</option>)}
        </select>
        <Button size="lg" disabled={find.isPending} onClick={() => find.mutate()}>Find</Button>
      </div>
      <ErrorText>{err || undefined}</ErrorText>
    </div>
  );
}

function emailModeLabel(mode: string): string {
  if (mode === "on") return "Email on";
  if (mode === "published_only") return "Published addresses only";
  if (mode === "companies_only") return "Companies only";
  return "No email will be sent here";
}

export function Countries({ form, set, errors, agent, countries }: SectionProps & { agent: string; countries: Country[] }) {
  const toggle = (code: string, on: boolean) =>
    set({ countries: on ? [...form.countries, code] : form.countries.filter((c) => c !== code) });
  return (
    <Section title="Countries" icon={Globe} desc={<>Email goes only where the country's rule allows it. Change a country's rule in <Link className="underline" to={`/agents/${agent}/settings/countries`}>Settings</Link>.</>}>
      <div className="-mx-5 max-h-96 overflow-y-auto border-t border-rule">
        {countries.map((c) => (
          <label key={c.code} className="flex min-h-11 items-center gap-3 border-b border-rule px-5 last:border-b-0">
            <input type="checkbox" className="accent-(--primary)" checked={form.countries.includes(c.code)} onChange={(e) => toggle(c.code, e.currentTarget.checked)} />
            <span className={c.email_mode === "off" ? "text-muted" : ""}>{c.name}</span>
            <span className="ml-auto text-small text-muted">{emailModeLabel(c.email_mode)}</span>
          </label>
        ))}
      </div>
      <ErrorText>{errors.countries}</ErrorText>
    </Section>
  );
}
