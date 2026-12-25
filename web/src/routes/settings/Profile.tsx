import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router";
import type { FormEvent } from "react";
import { api, ApiError } from "../../api/client";
import { PageHeader } from "../../components/PageHeader";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import { SettingsTabs } from "./Settings";

interface ProfileData {
  name: string;
  business_name: string;
  business_address: string;
  booking_url: string;
  services: string[];
  technologies: string[];
  portfolio: { title: string; url: string; summary: string }[];
  price_ranges: { service: string; from: number; to: number; currency: string }[];
  availability: string;
  tone_examples: string[];
}

function agentApi(id: string) {
  return `/api/agents/${encodeURIComponent(id)}/settings/profile`;
}

function ProfileError({ error }: { error: unknown }) {
  if (!error) return null;
  const message =
    error instanceof ApiError
      ? Object.values(error.fields).join(" ") || "Your profile could not be saved."
      : "Your profile could not be saved.";
  return <p role="alert" className="text-small text-negative">{message}</p>;
}

/** Profile stores the facts this agent may use in outreach drafts. */
export function Profile() {
  const id = agentOf(useLocation().pathname) ?? "";
  const queryClient = useQueryClient();
  const queryKey = ["agent", id, "profile"];
  const { data, isPending, error } = useQuery({
    queryKey,
    queryFn: () => api<ProfileData>(agentApi(id)),
  });
  const save = useMutation({
    mutationFn: (body: ProfileData) => api(agentApi(id), { method: "PATCH", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });

  if (isPending) return <p role="status" className="text-muted">Loading profile…</p>;
  if (error || !data) return <p role="alert" className="text-negative">Your profile could not be loaded.</p>;

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const values = (name: string) => form.getAll(name).map((value) => String(value).trim()).filter(Boolean);
    const portfolio = form.getAll("portfolio_title").map((title, index) => ({
      title: String(title).trim(),
      url: String(form.getAll("portfolio_url")[index] ?? "").trim(),
      summary: String(form.getAll("portfolio_summary")[index] ?? "").trim(),
    })).filter((item) => item.title || item.url || item.summary);
    const priceRanges = form.getAll("price_service").map((service, index) => ({
      service: String(service).trim(),
      from: Number(form.getAll("price_from")[index] ?? 0),
      to: Number(form.getAll("price_to")[index] ?? 0),
      currency: String(form.getAll("price_currency")[index] ?? "").trim(),
    })).filter((price) => price.service || price.from || price.to || price.currency);
    save.mutate({
      name: String(form.get("name") ?? "").trim(),
      business_name: String(form.get("business_name") ?? "").trim(),
      business_address: String(form.get("business_address") ?? "").trim(),
      booking_url: String(form.get("booking_url") ?? "").trim(),
      services: values("service"),
      technologies: values("technology"),
      portfolio,
      price_ranges: priceRanges,
      availability: String(form.get("availability") ?? "").trim(),
      tone_examples: values("tone"),
    });
  };

  const portfolio = [...(data.portfolio ?? []), { title: "", url: "", summary: "" }];
  const prices = [...(data.price_ranges ?? []), { service: "", from: 0, to: 0, currency: "USD" }];
  const services = [...(data.services ?? []), ""];
  const technologies = [...(data.technologies ?? []), ""];
  const tones = [...(data.tone_examples ?? []), ""];
  const missing = [
    !data.name && "Your name",
    !data.business_name && "Business name",
    !data.business_address && "Business address",
    data.services.length === 0 && "At least one service",
  ].filter(Boolean) as string[];

  return (
    <div className="space-y-5">
      <PageHeader
        title="Your profile"
        sub={
          <>
            <b>The agent may only state facts from this page</b> and what it saw on a lead's own site. Anything else, it
            asks you.
          </>
        }
      />
      <SettingsTabs id={id} current="profile" />
      <ProfileError error={save.error} />
      {missing.length ? (
        <div role="status" className="rounded-control border border-warning p-3 text-warning">
          <strong className="font-medium">Drafting can't start until these are filled in:</strong>
          <ul className="mt-1 list-inside list-disc">{missing.map((field) => <li key={field}>{field}</li>)}</ul>
        </div>
      ) : null}
      <form className="grid gap-5" onSubmit={submit}>
        <section className="grid gap-3 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
          <div>
            <h2 className="text-section font-semibold">Who you are</h2>
            <p className="mt-1 text-muted">This is added to the end of every email, followed by the opt-out line.</p>
            <p className="mt-3 border-t border-control pt-3">
              {data.name || "Your name"}<br />{data.business_name || "Business name"}<br />{data.business_address || "Business address"}
            </p>
          </div>
          <Panel>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="name" label="Your name" defaultValue={data.name} />
              <Field id="business_name" label="Business name" defaultValue={data.business_name} />
            </div>
            <div className="mt-4 grid gap-4">
              <Field id="business_address" label="Business address" defaultValue={data.business_address} />
              <Field id="booking_url" label="Booking link" defaultValue={data.booking_url} />
              <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save profile</Button></div>
            </div>
          </Panel>
        </section>
        <section className="grid gap-3 border-t border-border pt-5 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
          <div>
            <h2 className="text-section font-semibold">What you do</h2>
            <p className="mt-1 text-muted">The agent picks from these when it describes how you can help. Clear a row to remove it.</p>
          </div>
          <Panel>
            <div className="grid gap-4">
              <fieldset className="grid gap-2">
                <legend className="font-medium">Services</legend>
                {services.map((service, index) => <Field key={index} id={`service-${index}`} name="service" label={`Service ${index + 1}`} defaultValue={service} />)}
              </fieldset>
              <fieldset className="grid gap-2">
                <legend className="font-medium">Technologies</legend>
                {technologies.map((technology, index) => <Field key={index} id={`technology-${index}`} name="technology" label={`Technology ${index + 1}`} defaultValue={technology} />)}
              </fieldset>
              <Field id="availability" label="Availability" defaultValue={data.availability} />
              <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save profile</Button></div>
            </div>
          </Panel>
        </section>
        <section className="grid gap-3 border-t border-border pt-5 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
          <div>
            <h2 className="text-section font-semibold">Past work and prices</h2>
            <p className="mt-1 text-muted">Drafts may link only to these projects and quote only these prices.</p>
          </div>
          <Panel>
            <div className="grid gap-5">
              <fieldset className="grid gap-3">
                <legend className="mb-1 font-medium">Projects</legend>
                {portfolio.map((item, index) => (
                  <div key={index} className="grid gap-3 border-t border-rule pt-3 sm:grid-cols-2">
                    <Field id={`portfolio-title-${index}`} name="portfolio_title" label="Project" defaultValue={item.title} />
                    <Field id={`portfolio-url-${index}`} name="portfolio_url" label="Link" defaultValue={item.url} />
                    <div className="sm:col-span-2"><Field id={`portfolio-summary-${index}`} name="portfolio_summary" label="What you did" defaultValue={item.summary} /></div>
                  </div>
                ))}
              </fieldset>
              <fieldset className="grid gap-3">
                <legend className="mb-1 font-medium">Prices</legend>
                {prices.map((price, index) => (
                  <div key={index} className="grid gap-3 border-t border-rule pt-3 sm:grid-cols-2 frame:grid-cols-4">
                    <Field id={`price-service-${index}`} name="price_service" label="Service" defaultValue={price.service} />
                    <Field id={`price-from-${index}`} name="price_from" label="From" type="number" min="0" defaultValue={price.from || ""} />
                    <Field id={`price-to-${index}`} name="price_to" label="To" type="number" min="0" defaultValue={price.to || ""} />
                    <Field id={`price-currency-${index}`} name="price_currency" label="Currency" defaultValue={price.currency} />
                  </div>
                ))}
              </fieldset>
              <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save profile</Button></div>
            </div>
          </Panel>
        </section>
        <section className="grid gap-3 border-t border-border pt-5 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
          <div>
            <h2 className="text-section font-semibold">How you write</h2>
            <p className="mt-1 text-muted">A few lines in your own voice. Drafts copy the tone, never the facts.</p>
          </div>
          <Panel>
            <div className="grid gap-3">
              {tones.map((tone, index) => (
                <label key={index} className="grid gap-2">
                  <span className="font-medium">Tone example {index + 1}</span>
                  <textarea name="tone" rows={3} defaultValue={tone} className="w-full rounded-control border border-control bg-surface p-3" />
                </label>
              ))}
              <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save profile</Button></div>
            </div>
          </Panel>
        </section>
      </form>
    </div>
  );
}
