"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  cleanDomain,
  cleanLocalPart,
  DOMAIN_MAX,
  LOCAL_PART_MAX,
  recordFound,
  statusTone,
  type DnsRecord,
  type SendingDomain,
} from "@/lib/email/sending-domain";

type Add = (locale: string, body: unknown) => Promise<ActionResult>;
type Change = (locale: string, body: unknown) => Promise<ActionResult>;
type Remove = (locale: string) => Promise<ActionResult>;

/**
 * The workspace's sending domain (decision 0091): add one, see the DNS
 * records to add and which are found, change the part before the @, or
 * remove it. Staff see where email comes from; owners and admins change it.
 */
export function SendingDomainPanel({
  domain,
  canManage,
  timeZone,
  add,
  change,
  remove,
}: {
  domain: SendingDomain | null;
  canManage: boolean;
  timeZone: string;
  add: Add;
  change: Change;
  remove: Remove;
}) {
  const t = useTranslations("App.email.sendingDomain");
  if (!domain) {
    return (
      <div className="flex flex-col gap-4">
        <p className="text-[15px] leading-[1.55]">{t("fromWrit")}</p>
        {canManage ? <AddForm add={add} /> : <p className="text-[15px] text-muted">{t("askManager")}</p>}
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-6">
      <Status domain={domain} timeZone={timeZone} />
      {domain.records.length > 0 && domain.status !== "failed" && <Records domain={domain} />}
      {canManage && (
        <div className="flex flex-col gap-4 border-t border-line pt-6">
          {domain.status !== "failed" && <ChangeForm domain={domain} change={change} />}
          <RemoveButton domain={domain} remove={remove} />
        </div>
      )}
    </div>
  );
}

function Status({ domain, timeZone }: { domain: SendingDomain; timeZone: string }) {
  const t = useTranslations("App.email.sendingDomain");
  const format = useFormatter();
  const tone = statusTone(domain.status);
  const toneClass = tone === "good" ? "bg-good/10 text-good" : tone === "bad" ? "bg-bad/10 text-bad" : "bg-warning/10 text-ink";
  const when = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeStyle: "short", timeZone });
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-[17px] font-semibold break-all">{domain.domain}</span>
        <span className={`rounded-full px-2.5 py-0.5 text-[13px] font-medium ${toneClass}`}>{t(`status.${domain.status}`)}</span>
      </div>
      <p className="text-[15px] leading-[1.55]">
        {domain.status === "verified"
          ? t("explain.verified", { address: domain.address })
          : domain.status === "failed"
            ? t(`explain.failed.${domain.failure ?? "rejected"}`)
            : t(`explain.${domain.status}`, { address: domain.address })}
      </p>
      {domain.status === "pending" && domain.expires_at && <p className="text-[14px] text-muted">{t("expires", { when: when(domain.expires_at) })}</p>}
      {domain.last_checked_at && <p className="text-[14px] text-muted">{t("lastChecked", { when: when(domain.last_checked_at) })}</p>}
      {domain.dmarc ? (
        <p className="text-[14px] text-muted">
          {t("dmarcFound")} <code className="font-mono text-[13px] break-all text-ink">{domain.dmarc}</code>
        </p>
      ) : (
        domain.status !== "preparing" && domain.status !== "failed" && <p className="text-[14px] text-muted">{t("dmarcNone")}</p>
      )}
    </div>
  );
}

function Records({ domain }: { domain: SendingDomain }) {
  const t = useTranslations("App.email.sendingDomain");
  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-[15px] font-semibold">{t("records.title")}</h3>
      <p className="text-[14px] leading-[1.55] text-muted">{t("records.intro")}</p>
      <ul className="flex flex-col gap-3">
        {domain.records.map((r) => (
          <RecordRow key={`${r.type} ${r.name} ${r.value}`} record={r} found={recordFound(domain, r)} />
        ))}
      </ul>
    </div>
  );
}

function RecordRow({ record, found }: { record: DnsRecord; found: boolean | null }) {
  const t = useTranslations("App.email.sendingDomain.records");
  return (
    <li className="rounded-[16px] border border-line px-4 py-3">
      <div className="flex flex-wrap items-center gap-2 text-[13px]">
        <span className="rounded bg-panel px-1.5 py-0.5 font-mono">{record.type}</span>
        <span className="font-medium">{t(`purpose.${record.purpose}`)}</span>
        <span className="text-muted">{record.required ? t("required") : record.purpose === "dmarc" ? t("suggested") : t("recommended")}</span>
        {found === true && <span className="text-good">{t("found")}</span>}
        {found === false && <span className="text-bad">{t("notFound")}</span>}
      </div>
      <CopyLine label={t("name")} value={record.name} />
      <CopyLine label={t("value")} value={record.value} />
    </li>
  );
}

function CopyLine({ label, value }: { label: string; value: string }) {
  const t = useTranslations("App.email.sendingDomain.records");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="mt-2 flex items-center gap-2">
      <span className="w-14 shrink-0 text-[13px] text-muted">{label}</span>
      <code className="min-w-0 flex-1 font-mono text-[13px] break-all">{value}</code>
      <Button size="sm" variant="ghost" onClick={copy} aria-label={t("copyLabel", { what: label })}>
        {copied ? t("copied") : t("copy")}
      </Button>
    </div>
  );
}

function AddForm({ add }: { add: Add }) {
  const t = useTranslations("App.email.sendingDomain");
  const locale = useLocale();
  const { run, pending } = useAction(add);
  const [domain, setDomain] = useState("");
  const [local, setLocal] = useState("news");
  const [errors, setErrors] = useState<{ domain?: string; local_part?: string }>({});
  const preview = `${cleanLocalPart(local) ?? local.trim().toLowerCase()}@${cleanDomain(domain) ?? (domain.trim().toLowerCase() || t("domainExample"))}`;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const next = {
      domain: cleanDomain(domain) ? undefined : t("errors.domain"),
      local_part: cleanLocalPart(local) ? undefined : t("errors.localPart"),
    };
    setErrors(next);
    if (next.domain || next.local_part) return;
    const result = await run([locale, { domain, local_part: local }], t("added"), {
      domain_unavailable: t("errors.unavailable"),
      conflict: t("errors.hasDomain"),
      provider_not_configured: t("errors.noMail"),
    });
    if (!result.ok && result.fields)
      setErrors({
        domain: result.fields.domain ? t("errors.domain") : undefined,
        local_part: result.fields.local_part ? t("errors.localPart") : undefined,
      });
  };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
        <Field label={t("localPart")} hint={t("localPartHint")} error={errors.local_part}>
          {(ids) => <Input maxLength={LOCAL_PART_MAX} autoComplete="off" value={local} onChange={(e) => setLocal(e.target.value)} {...ids} />}
        </Field>
        <Field label={t("domain")} hint={t("domainHint")} error={errors.domain}>
          {(ids) => (
            <Input
              maxLength={DOMAIN_MAX}
              autoComplete="off"
              inputMode="url"
              placeholder={t("domainExample")}
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              {...ids}
            />
          )}
        </Field>
      </div>
      <p className="text-[14px] text-muted">{t("preview", { address: preview })}</p>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("add")}
        </Button>
      </div>
    </form>
  );
}

function ChangeForm({ domain, change }: { domain: SendingDomain; change: Change }) {
  const t = useTranslations("App.email.sendingDomain");
  const locale = useLocale();
  const { run, pending } = useAction(change);
  const [local, setLocal] = useState(domain.local_part);
  const [error, setError] = useState<string>();
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cleanLocalPart(local)) {
      setError(t("errors.localPart"));
      return;
    }
    setError(undefined);
    await run([locale, { local_part: local }], t("changed"));
  };
  return (
    <form onSubmit={submit} noValidate className="flex flex-wrap items-end gap-3">
      <div className="min-w-[12rem] flex-1">
        <Field label={t("localPart")} hint={t("changeHint", { domain: domain.domain })} error={error}>
          {(ids) => <Input maxLength={LOCAL_PART_MAX} autoComplete="off" value={local} onChange={(e) => setLocal(e.target.value)} {...ids} />}
        </Field>
      </div>
      <Button type="submit" pending={pending} disabled={cleanLocalPart(local) === domain.local_part}>
        {t("change")}
      </Button>
    </form>
  );
}

function RemoveButton({ domain, remove }: { domain: SendingDomain; remove: Remove }) {
  const t = useTranslations("App.email.sendingDomain");
  const locale = useLocale();
  const { run } = useAction(remove);
  return (
    <div>
      <ConfirmButton
        variant="danger-ghost"
        danger
        title={t("removeTitle", { domain: domain.domain })}
        description={t("removeBody")}
        confirmLabel={t("remove")}
        onConfirm={async () => (await run([locale], t("removed"))).ok}
      >
        {domain.status === "failed" ? t("removeToRetry") : t("remove")}
      </ConfirmButton>
    </div>
  );
}
